package cloudshellwrapper

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	topoengine "github.com/asadarafat/topoViewer/go_topoengine"
)

func consoleTopo(t *testing.T, nodes ...map[string]string) *topoengine.CytoTopology {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{"name": "bgp", "nodes": nodes})
	if err != nil {
		t.Fatal(err)
	}
	topo := &topoengine.CytoTopology{}
	if err := json.Unmarshal(body, &topo.ClabTopoDataV2); err != nil {
		t.Fatal(err)
	}
	return topo
}

func node(name, kind, image, ip string) map[string]string {
	return map[string]string{"longname": name, "kind": kind, "image": image, "mgmt-ipv4-address": ip}
}

func TestConsoleArgvPicksTheKindsCommand(t *testing.T) {
	topo := consoleTopo(t,
		node("clab-bgp-srl", "nokia_srlinux", "srlinux", "172.20.20.2"),
		node("clab-bgp-late", "arista_ceos", "ceos", ""),
		node("clab-bgp-h1", "linux", "network-multitool", "172.20.20.4"),
		node("clab-bgp-old", "linux", "frrouting/FRR:8", "172.20.20.5"),
		node("clab-bgp-new", "frr", "quay.io/frrouting/frr", "172.20.20.6"),
		node("clab-bgp-lb", "f5_bigip-ve", "vrnetlab/f5_bigip-ve", "172.20.20.8"),
		node("clab-bgp-fmg", "generic_vm", "vrnetlab/fortinet_fortimanager:7.6.9", "172.20.20.9"),
		node("clab-bgp-vm", "generic_vm", "vrnetlab/other_vm:1", "172.20.20.10"),
		node("clab-bgp-x", "some_new_kind", "x", "172.20.20.7"),
	)
	for name, want := range map[string]string{
		"clab-bgp-srl":  "172.20.20.2 ssh admin NokiaSrl1!",
		"clab-bgp-late": "clab-bgp-late ssh admin admin",
		"clab-bgp-h1":   "172.20.20.4 bash  ",
		"clab-bgp-old":  "172.20.20.5 vtysh  ",
		"clab-bgp-new":  "172.20.20.6 frr admin admin",
		"clab-bgp-lb":   "172.20.20.8 ssh admin Labl@b!234",
		"clab-bgp-fmg":  "172.20.20.9 ssh admin Fortinet!1234",
		"clab-bgp-vm":   "172.20.20.10 ssh admin ",
		"clab-bgp-x":    "172.20.20.7 ssh admin ",
	} {
		argv, err := consoleArgv(topo, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if argv[2] != consoleScript || argv[4] != name || strings.Join(argv[5:], " ") != want {
			t.Errorf("%s: got %q", name, argv[4:])
		}
	}
}

// The name comes from the browser: only a node of the served lab opens, so another lab's container, a flag or a
// shell fragment is no console at all (NetPilot-2-Backend#2438).
func TestConsoleRefusesAnythingButThisLabsNodes(t *testing.T) {
	topo := consoleTopo(t, node("clab-bgp-r1", "linux", "x", ""), node("", "linux", "x", ""))
	for _, name := range []string{"", "r1", "clab-other-r1", "clab-bgp-r1; bash", "$(id)", "--privileged", "clab-bgp-r1 "} {
		if argv, err := consoleArgv(topo, name); !errors.Is(err, errNoSuchNode) {
			t.Errorf("%q opened %q", name, argv)
		}
	}
}

func TestConsoleRequestReadsTheLiveTopology(t *testing.T) {
	topoStateMu.Lock()
	old := cyTopo
	cyTopo = *consoleTopo(t, node("clab-bgp-r1", "linux", "x", ""))
	topoStateMu.Unlock()
	t.Cleanup(func() { topoStateMu.Lock(); cyTopo = old; topoStateMu.Unlock() })
	if _, err := consoleRequestArgv(httptest.NewRequest("GET", "/console?node=clab-bgp-r1", nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := consoleRequestArgv(httptest.NewRequest("GET", "/console?node=clab-b-r1", nil)); err == nil {
		t.Fatal("another lab's node opened")
	}
}

// runConsole runs the real script with stub docker, ssh and sshpass on PATH. Each stub prints how it was called.
func runConsole(t *testing.T, state, watchfrr string, args ...string) string {
	t.Helper()
	bin := t.TempDir()
	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/bash\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("docker", `[ "$1" = inspect ] && { echo "`+state+`"; exit 0; }; echo "RAN docker $*"`)
	stub("ssh", `case "$*" in *watchfrr*) printf '`+watchfrr+`';; *) echo "RAN ssh $*";; esac`)
	stub("sshpass", `echo "PASS $2" >&2; shift 2; exec "$@"`)
	stub("sleep", "exit 0")
	cmd := exec.Command("bash", append([]string{"-c", consoleScript, "console"}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	// What a visitor types after the device's CLI ended must reach no shell.
	cmd.Stdin = strings.NewReader("echo HOST-SHELL\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.Contains(string(out), "HOST-SHELL") && !strings.Contains(string(out), "echo HOST-SHELL") {
		t.Fatalf("typed input ran on the host: %s", out)
	}
	return string(out)
}

func TestConsoleScript(t *testing.T) {
	up, down := ` zebra  Up\n bgpd  Up\n`, ` zebra  Up\n bgpd  Down\n`
	for _, tc := range []struct {
		name, state, frr string
		args             []string
		want, never      string
	}{
		{"ssh", "running", "", []string{"n", "10.0.0.2", "ssh", "admin", "pw"}, "-o EscapeChar=none admin", "docker"},
		{"ssh without a password", "running", "", []string{"n", "10.0.0.2", "ssh", "admin", ""}, "RAN ssh", "PASS"},
		{"bash", "running", "", []string{"n", "x", "bash", "", ""}, "RAN docker exec -it n bash", "ssh"},
		{"vtysh", "running", "", []string{"n", "x", "vtysh", "", ""}, "RAN docker exec -it n vtysh", "ssh"},
		{"frr ready", "running", up, []string{"n", "10.0.0.6", "frr", "admin", "admin"}, "RAN ssh", "docker exec"},
		{"frr never ready", "running", down, []string{"n", "10.0.0.6", "frr", "admin", "admin"}, "RAN docker exec -it n vtysh", "RAN ssh"},
		{"stopped", "exited", "", []string{"n", "x", "bash", "", ""}, "n is not running", "RAN"},
		{"gone", "Error: No such object: n", "", []string{"n", "x", "ssh", "admin", "pw"}, "n is not running", "RAN"},
		{"docker unreachable", "permission denied", "", []string{"n", "x", "ssh", "admin", "pw"}, "RAN ssh", "not running"},
		{"arguments are data", "running", "", []string{"$(touch /tmp/pwn2438)", "x", "bash", "", ""}, "exec -it $(touch", "ssh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := runConsole(t, tc.state, tc.frr, tc.args...)
			if !strings.Contains(out, tc.want) || strings.Contains(out, tc.never) {
				t.Errorf("got %q", out)
			}
		})
	}
}
