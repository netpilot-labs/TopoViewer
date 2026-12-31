package cloudshellwrapper

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker answers the Docker API calls that read a lab's containers, with the containers *list holds.
func fakeDocker(t *testing.T, list *[]map[string]any) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.43")
		w.Header().Set("Content-Type", "application/json")
		var body any
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, "/_ping"):
			return
		case strings.HasSuffix(p, "/version"):
			body = map[string]any{"Version": "24.0.0", "ApiVersion": "1.43"}
		case strings.HasSuffix(p, "/networks"):
			body = []map[string]any{{"Name": "clab"}}
		case strings.HasSuffix(p, "/containers/json"):
			if !strings.Contains(r.URL.Query().Get("filters"), "containerlab=mgmt") {
				t.Errorf("containers listed without the lab's label: %s", r.URL.RawQuery)
			}
			body = *list
		case strings.HasSuffix(p, "/json"):
			body = map[string]any{"State": map[string]any{"Pid": 1}}
		default:
			t.Errorf("unexpected Docker call %s", r.URL)
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+srv.Listener.Addr().String())
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("CLAB_RUNTIME", "")
}

func labContainer(node, ipv4, ipv6 string) map[string]any {
	return map[string]any{
		"Id": "0123456789abcdef-" + node, "Names": []string{"/clab-mgmt-" + node},
		"Labels": map[string]string{"containerlab": "mgmt", "clab-node-name": node},
		"NetworkSettings": map[string]any{"Networks": map[string]any{"clab": map[string]any{
			"IPAddress": ipv4, "IPPrefixLen": 24, "GlobalIPv6Address": ipv6, "GlobalIPv6PrefixLen": 64,
		}}},
	}
}

// setupYamlLab serves a lab from its YAML file, as the VMs do; r3's address is pinned in the file.
func setupYamlLab(t *testing.T) {
	t.Helper()
	tmpl, err := os.ReadFile(filepath.Join("..", "html-template", "clab", "clab-cytoscape-export.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	setupReloadTest(t, "mgmt") // now in a scratch cwd
	if err := os.MkdirAll(filepath.Join("html-template", "clab"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTopo(t, filepath.Join("html-template", "clab", "clab-cytoscape-export.tmpl"), string(tmpl))
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	yaml := filepath.Join(cwd, "mgmt.clab.yml")
	writeTopo(t, yaml, `name: mgmt
topology:
  nodes:
    r1: {kind: linux, image: alpine}
    r2: {kind: linux, image: alpine}
    r3: {kind: linux, image: alpine, mgmt-ipv4: 172.20.20.33}
`)
	if err := confClab["topology-file-yaml"].SetValue(yaml); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = confClab["topology-file-yaml"].SetValue(".") })
}

// servedAddresses reloads and returns "<ipv4> <ipv6>" per node, from the payload of /get-environments.
func servedAddresses(t *testing.T) map[string]string {
	t.Helper()
	if err := reloadTopoFile(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	var elements []struct {
		Data struct {
			ExtraData struct {
				Shortname string `json:"shortname"`
				IPv4      string `json:"mgmtIpv4Addresss"`
				IPv6      string `json:"mgmtIpv6Address"`
			} `json:"extraData"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(servedPayload(t)), &elements); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range elements {
		if d := e.Data.ExtraData; d.Shortname != "" {
			got[d.Shortname] = d.IPv4 + " " + d.IPv6
		}
	}
	return got
}

func wantAddresses(t *testing.T, r1, r2, r3 string) {
	t.Helper()
	got := servedAddresses(t)
	for node, want := range map[string]string{"r1": r1, "r2": r2, "r3": r3} {
		if addr, ok := got[node]; !ok || addr != want {
			t.Errorf("%s: served %q (present: %v), want %q", node, addr, ok, want)
		}
	}
}

// The viewer exported from the topology file only, so every node's management address was blank (#60).
func TestReloadTopoFile_MgmtAddressesOfTheRunningLab(t *testing.T) {
	setupYamlLab(t)
	var running []map[string]any
	fakeDocker(t, &running)

	wantAddresses(t, " ", " ", "172.20.20.33 ") // not deployed

	running = []map[string]any{labContainer("r1", "172.20.20.2", "3fff:172:20:20::2"), labContainer("r2", "", "")}
	wantAddresses(t, "172.20.20.2 3fff:172:20:20::2", " ", "172.20.20.33 ")

	running[1] = labContainer("r2", "172.20.20.3", "3fff:172:20:20::3") // arrives later
	wantAddresses(t, "172.20.20.2 3fff:172:20:20::2", "172.20.20.3 3fff:172:20:20::3", "172.20.20.33 ")
}

func TestReloadTopoFile_RendersWithoutAContainerRuntime(t *testing.T) {
	setupYamlLab(t)
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	wantAddresses(t, " ", " ", "172.20.20.33 ")
}
