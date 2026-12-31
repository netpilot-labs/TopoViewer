package xtermjs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type quietLogger struct{ logger }

func (quietLogger) Trace(...interface{})          {}
func (quietLogger) Tracef(string, ...interface{}) {}
func (quietLogger) Debug(...interface{})          {}
func (quietLogger) Debugf(string, ...interface{}) {}
func (quietLogger) Info(...interface{})           {}
func (quietLogger) Infof(string, ...interface{})  {}

// serve runs the real handler on a test server with a fast keepalive and a tty running script.
func serve(t *testing.T, script string) (string, chan struct{}) {
	t.Helper()
	oldUser, oldCmd := ensureUser, ttyCommand
	ensureUser = func(string, Logger) error { return nil }
	ttyCommand = func(string, ...string) *exec.Cmd { return exec.Command("/bin/sh", "-c", script) }
	t.Cleanup(func() { ensureUser, ttyCommand = oldUser, oldCmd })

	returned := make(chan struct{}, 1)
	h := GetHandler(HandlerOpts{
		AllowedHostnames:     []string{"127.0.0.1"},
		ConnectionErrorLimit: 10,
		// 1.1 s: a ping every 0.55 s, while the tty floods the socket with data writes.
		KeepalivePingTimeout: 1100 * time.Millisecond,
		MaxBufferSizeBytes:   512,
		CreateLogger:         func(string, *http.Request) Logger { return quietLogger{} },
	}, "TEST", "clab")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(w, r)
		returned <- struct{}{}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http"), returned
}

// A keepalive ping sent while the tty streams output must not be a second concurrent writer: gorilla panics on
// one ("concurrent write to websocket connection"), which killed the whole viewer and dropped every open terminal
// with no close frame (containerlab-mcp#525).
func TestKeepalivePingDuringOutputKeepsTheSession(t *testing.T) {
	url, _ := serve(t, "yes 'interface GigabitEthernet0/0 is up, line protocol is up'")
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer ws.Close()
	end := time.Now().Add(4 * time.Second) // about 7 pings over a saturated stream
	frames := 0
	for time.Now().Before(end) {
		ws.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, _, err := ws.ReadMessage(); err != nil { // the client's ping handler answers each ping with a pong
			t.Fatalf("session dropped after %d frames: %v", frames, err)
		}
		frames++
	}
}

// A browser that goes away ends the session and frees its tty, instead of the handler waiting forever.
func TestClosedClientEndsTheSession(t *testing.T) {
	url, returned := serve(t, "sleep 60")
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	ws.Close()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler still holds the tty 5 s after the client closed")
	}
}

// A session that ends by a missed pong stops exactly once (the old WaitGroup counted it twice and panicked).
func TestMissedPongEndsTheSessionOnce(t *testing.T) {
	url, returned := serve(t, "sleep 60")
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer ws.Close()
	ws.SetPingHandler(func(string) error { return nil }) // never pong
	go func() {
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}()
	select {
	case <-returned:
	case <-time.After(6 * time.Second):
		t.Fatal("a client that never pongs kept the session open")
	}
	time.Sleep(500 * time.Millisecond) // a second stop() would panic here
}

// CommandFor decides the terminal's command from the request, and its refusal means no upgrade at all.
func TestCommandForPicksOrRefuses(t *testing.T) {
	oldUser, oldCmd := ensureUser, ttyCommand
	ensureUser = func(string, Logger) error { return nil }
	ran := make(chan []string, 1)
	ttyCommand = func(_ string, argv ...string) *exec.Cmd {
		ran <- argv
		return exec.Command("/bin/sh", "-c", "sleep 5")
	}
	t.Cleanup(func() { ensureUser, ttyCommand = oldUser, oldCmd })
	srv := httptest.NewServer(http.HandlerFunc(GetHandler(HandlerOpts{
		AllowedHostnames:   []string{"127.0.0.1"},
		Command:            "/bin/bash",
		MaxBufferSizeBytes: 512,
		CreateLogger:       func(string, *http.Request) Logger { return quietLogger{} },
		CommandFor: func(r *http.Request) ([]string, error) {
			if r.URL.Query().Get("node") != "r1" {
				return nil, errors.New("no such node")
			}
			return []string{"open", "r1"}, nil
		},
	}, "TEST", "clab")))
	t.Cleanup(srv.Close)
	url := "ws" + strings.TrimPrefix(srv.URL, "http")

	if _, resp, err := websocket.DefaultDialer.Dial(url+"?node=r2", nil); err == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("an unknown node upgraded: %v", resp)
	}
	ws, _, err := websocket.DefaultDialer.Dial(url+"?node=r1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if argv := <-ran; strings.Join(argv, " ") != "open r1" {
		t.Fatalf("ran %q", argv)
	}
}

// The terminal page is xterm.js, so the tty is an xterm whatever the viewer inherited: started through sudo with no
// TERM it inherits "unknown", and devices then fall back to dumb terminal settings (#59).
func TestTerminalTypeIsAlwaysXterm(t *testing.T) {
	for _, inherited := range []string{"unknown", "dumb", "", "unset"} {
		t.Run("inherited "+inherited, func(t *testing.T) {
			t.Setenv("TERM", inherited)
			if inherited == "unset" {
				os.Unsetenv("TERM") // t.Setenv restores it
			}
			var cmd *exec.Cmd
			url, returned := serve(t, "")
			ttyCommand = func(string, ...string) *exec.Cmd {
				cmd = exec.Command("/bin/sh", "-c", "exit 0")
				return cmd
			}
			ws, _, err := websocket.DefaultDialer.Dial(url, nil)
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			defer ws.Close()
			select {
			case <-returned:
			case <-time.After(5 * time.Second):
				t.Fatal("the session did not end with its command")
			}
			var got []string
			for _, kv := range cmd.Env {
				if strings.HasPrefix(kv, "TERM=") {
					got = append(got, kv)
				}
			}
			if len(got) != 1 || got[0] != "TERM=xterm" {
				t.Fatalf("terminal environment has %q, want exactly TERM=xterm", got)
			}
		})
	}
}
