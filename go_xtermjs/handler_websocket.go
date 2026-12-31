package xtermjs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	log "github.com/sirupsen/logrus"
)

const DefaultConnectionErrorLimit = 10

type HandlerOpts struct {
	// AllowedHostnames is a list of strings which will be matched to the client
	// requesting for a connection upgrade to a websocket connection
	AllowedHostnames []string
	// Arguments is a list of strings to pass as arguments to the specified COmmand
	Arguments []string
	// Command is the path to the binary we should create a TTY for
	Command string
	// CommandFor, when set, picks the TTY's command from the request instead of
	// Command; its error is a 404 and no upgrade
	CommandFor func(*http.Request) ([]string, error)
	// ConnectionErrorLimit defines the number of consecutive errors that can happen
	// before a connection is considered unusable
	ConnectionErrorLimit int
	// CreateLogger when specified should return a logger that the handler will use.
	// The string argument being passed in will be a unique identifier for the
	// current connection. When not specified, logs will be sent to stdout
	CreateLogger func(string, *http.Request) Logger
	// KeepalivePingTimeout defines the maximum duration between which a ping and pong
	// cycle should be tolerated, beyond this the connection should be deemed dead
	KeepalivePingTimeout time.Duration
	MaxBufferSizeBytes   int
}

// Function to check if a user exists by using 'id' command
func userExists(username string) bool {
	cmd := exec.Command("id", username)
	err := cmd.Run()
	return err == nil // If err is nil, the user exists
}

// Function to create a new user using 'useradd'
func createUser(username string) error {
	cmd := exec.Command("sudo", "useradd", "-m", "-s", "/bin/bash", username)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ensureUser and ttyCommand are variables so a test can run the handler without sudo or useradd.
var ensureUser = func(username string, clog Logger) error {
	if userExists(username) {
		clog.Infof("User '%s' already exists.", username)
		return nil
	}
	clog.Infof("User '%s' does not exist, creating...", username)
	if err := createUser(username); err != nil {
		return err
	}
	clog.Infof("User '%s' created successfully.", username)
	return nil
}

// ttyCommand runs the terminal command as the non-root lab user.
var ttyCommand = func(username string, argv ...string) *exec.Cmd {
	return exec.Command("sudo", append([]string{"-u", username}, argv...)...)
}

// terminalEnv is the viewer's environment with one TERM, the type the page's xterm.js emulates. An inherited value
// describes the viewer's own terminal, not the page: started through sudo with no TERM, it is "unknown" (#59).
func terminalEnv(inherited []string) []string {
	env := make([]string, 0, len(inherited)+1)
	for _, kv := range inherited {
		if !strings.HasPrefix(kv, "TERM=") {
			env = append(env, kv)
		}
	}
	return append(env, "TERM=xterm")
}

func GetHandler(opts HandlerOpts, routerId string, clabHostUsername string) func(http.ResponseWriter, *http.Request) {

	return func(w http.ResponseWriter, r *http.Request) {

		argv := []string{opts.Command}
		if opts.CommandFor != nil {
			picked, err := opts.CommandFor(r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			argv = picked
		}

		connectionErrorLimit := opts.ConnectionErrorLimit
		if connectionErrorLimit < 0 {
			connectionErrorLimit = DefaultConnectionErrorLimit
		}
		maxBufferSizeBytes := opts.MaxBufferSizeBytes
		keepalivePingTimeout := opts.KeepalivePingTimeout
		if keepalivePingTimeout <= time.Second {
			keepalivePingTimeout = 20 * time.Second
		}

		connectionUUID, err := uuid.NewUUID()
		if err != nil {
			message := "failed to get a connection uuid"
			log.Errorf("%s: %s", message, err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(message))
			return
		}
		var clog Logger = defaultLogger
		if opts.CreateLogger != nil {
			clog = opts.CreateLogger(connectionUUID.String(), r)
		}
		clog.Info("established connection identity")

		allowedHostnames := opts.AllowedHostnames
		upgrader := getConnectionUpgrader(allowedHostnames, maxBufferSizeBytes, clog)
		connection, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			clog.Warnf("failed to upgrade connection: %s", err)
			return
		}

		// Define the non-root user for running the terminal
		nonRootUser := clabHostUsername
		if err := ensureUser(nonRootUser, clog); err != nil {
			clog.Errorf("Failed to create user '%s': %s", nonRootUser, err)
			connection.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("Failed to create user '%s'", nonRootUser)))
			connection.Close()
			return
		}

		cmd := ttyCommand(nonRootUser, argv...)
		clog.Debugf("starting new tty using command '%s'...", argv[0])
		cmd.Env = terminalEnv(os.Environ())
		tty, err := pty.Start(cmd)
		if err != nil {
			message := fmt.Sprintf("failed to start tty: %s", err)
			clog.Warn(message)
			connection.WriteMessage(websocket.TextMessage, []byte(message))
			connection.Close()
			return
		}

		defer func() {
			clog.Info("gracefully stopping spawned tty...")
			if err := cmd.Process.Kill(); err != nil {
				clog.Warnf("failed to kill process: %s", err)
			}
			if _, err := cmd.Process.Wait(); err != nil {
				clog.Warnf("failed to wait for process to exit: %s", err)
			}
			if err := tty.Close(); err != nil {
				clog.Warnf("failed to close spawned tty gracefully: %s", err)
			}
			if err := connection.Close(); err != nil {
				clog.Warnf("failed to close websocket connection: %s", err)
			}
		}()

		// done closes once, whichever side ends first: the tty, the browser, or a missed pong.
		// (A WaitGroup here was decremented by two goroutines on one exit and panicked the
		// whole viewer: "sync: negative WaitGroup counter", containerlab-mcp#525.)
		done := make(chan struct{})
		var stopOnce sync.Once
		stop := func() { stopOnce.Do(func() { close(done) }) }

		// Keep-alive loop to ensure the connection does not hang up. The ping goes through
		// WriteControl, the one write gorilla/websocket allows beside another writer: a ping
		// sent with WriteMessage raced the tty goroutine's WriteMessage and panicked with
		// "concurrent write to websocket connection", killing the viewer and every open
		// terminal with no close frame (containerlab-mcp#525).
		var lastPong atomic.Int64
		lastPong.Store(time.Now().UnixNano())
		connection.SetPongHandler(func(msg string) error {
			lastPong.Store(time.Now().UnixNano())
			return nil
		})
		go func() {
			ticker := time.NewTicker(keepalivePingTimeout / 2)
			defer ticker.Stop()
			for {
				if err := connection.WriteControl(websocket.PingMessage, []byte("keepalive"), time.Now().Add(keepalivePingTimeout/2)); err != nil {
					clog.Warn("failed to write ping message")
					stop()
					return
				}
				select {
				case <-done:
					return
				case <-ticker.C:
				}
				if time.Since(time.Unix(0, lastPong.Load())) > keepalivePingTimeout {
					clog.Warn("failed to get response from ping, triggering disconnect now...")
					stop()
					return
				}
				clog.Debug("received response from ping successfully")
			}
		}()

		// tty >> xterm.js (the only goroutine that sends data messages)
		go func() {
			defer stop()
			errorCounter := 0
			for {
				// consider the connection closed/errored out so that the socket handler
				// can be terminated - this frees up memory so the service doesn't get
				// overloaded
				if errorCounter > connectionErrorLimit {
					return
				}
				buffer := make([]byte, maxBufferSizeBytes)
				readLength, err := tty.Read(buffer)
				if err != nil {
					clog.Warnf("failed to read from tty: %s", err)
					if err := connection.WriteMessage(websocket.TextMessage, []byte("bye!")); err != nil {
						clog.Warnf("failed to send termination message from tty to xterm.js: %s", err)
					}
					return
				}
				if err := connection.WriteMessage(websocket.BinaryMessage, buffer[:readLength]); err != nil {
					clog.Warnf("failed to send %v bytes from tty to xterm.js", readLength)
					errorCounter++
					continue
				}
				clog.Tracef("sent message of size %v bytes from tty to xterm.js", readLength)
				errorCounter = 0
			}
		}()

		// tty << xterm.js; a closed browser side ends the session and frees its tty
		go func() {
			defer stop()
			for {
				// data processing
				messageType, data, err := connection.ReadMessage()
				if err != nil {
					select {
					case <-done:
					default:
						clog.Warnf("failed to get next reader: %s", err)
					}
					return
				}
				dataLength := len(data)
				dataBuffer := bytes.Trim(data, "\x00")
				dataType, ok := WebsocketMessageType[messageType]
				if !ok {
					dataType = "uunknown"
				}
				clog.Infof("received %s (type: %v) message of size %v byte(s) from xterm.js with key sequence: %v", dataType, messageType, dataLength, dataBuffer)

				// handle resizing
				if messageType == websocket.BinaryMessage && len(dataBuffer) > 0 && dataBuffer[0] == 1 {
					ttySize := &TTYSize{}
					resizeMessage := bytes.Trim(dataBuffer[1:], " \n\r\t\x00\x01")
					if err := json.Unmarshal(resizeMessage, ttySize); err != nil {
						clog.Warnf("failed to unmarshal received resize message '%s': %s", string(resizeMessage), err)
						continue
					}
					clog.Infof("resizing tty to use %v rows and %v columns...", ttySize.Rows, ttySize.Cols)
					if err := pty.Setsize(tty, &pty.Winsize{
						Rows: ttySize.Rows,
						Cols: ttySize.Cols,
					}); err != nil {
						clog.Warnf("failed to resize tty, error: %s", err)
					}
					continue
				}

				// write to tty
				bytesWritten, err := tty.Write(dataBuffer)
				if err != nil {
					clog.Warn(fmt.Sprintf("failed to write %v bytes to tty: %s", len(dataBuffer), err))
					continue
				}
				clog.Tracef("%v bytes written to tty...", bytesWritten)
			}
		}()

		<-done
		log.Info("closing connection...")
	}
}
