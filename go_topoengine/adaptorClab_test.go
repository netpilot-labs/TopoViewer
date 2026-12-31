package topoengine

import (
	"encoding/json"
	"strings"
	"testing"
)

// Minimal but structurally valid containerlab topology-data export.
func validTopoJSON(name string, nodeNames ...string) string {
	var nodes []string
	for i, n := range nodeNames {
		nodes = append(nodes, `{
			"id": "`+n+`",
			"index": "`+string(rune('0'+i))+`",
			"shortname": "`+n+`",
			"longname": "clab-`+name+`-`+n+`",
			"fqdn": "`+n+`.`+name+`.io",
			"kind": "nokia_srlinux",
			"image": "ghcr.io/nokia/srlinux",
			"mgmt-ipv4-address": "10.0.0.`+string(rune('2'+i))+`",
			"mgmt-ipv4-prefix-length": 24,
			"labels": {}
		}`)
	}
	return `{
		"name": "` + name + `",
		"type": "clab",
		"nodes": [` + strings.Join(nodes, ",") + `],
		"links": []
	}`
}

func TestUnmarshalContainerLabTopoV2_Valid(t *testing.T) {
	cyTopo := CytoTopology{}
	out, err := cyTopo.UnmarshalContainerLabTopoV2(
		[]byte(validTopoJSON("citest", "r1", "r2")), "clab", nil)
	if err != nil {
		t.Fatalf("valid topology returned error: %v", err)
	}
	if cyTopo.ClabTopoDataV2.Name != "citest" {
		t.Fatalf("lab name = %q, want citest", cyTopo.ClabTopoDataV2.Name)
	}
	if len(cyTopo.ClabTopoDataV2.Nodes) != 2 {
		t.Fatalf("parsed %d nodes, want 2", len(cyTopo.ClabTopoDataV2.Nodes))
	}
	if !strings.Contains(string(out), "clab-citest-r1") {
		t.Fatalf("cytoscape payload missing node longname; got: %.200s", out)
	}
}

func TestUnmarshalContainerLabTopoV2_MalformedJSON(t *testing.T) {
	// Regression for netpilot-labs/TopoViewer#6: the unmarshal error used to be
	// swallowed, serving a zero-valued topology as if the parse succeeded.
	cyTopo := CytoTopology{}
	if _, err := cyTopo.UnmarshalContainerLabTopoV2([]byte(`{"name": `), "clab", nil); err == nil {
		t.Fatal("malformed JSON must return an error")
	}
}

func TestUnmarshalContainerLabTopoV2_TypeInvalid(t *testing.T) {
	// A type-invalid field partially populates the struct; the error must still
	// surface (TopoViewer#6 round 2).
	bad := strings.Replace(validTopoJSON("citest", "r1"),
		`"mgmt-ipv4-prefix-length": 24`, `"mgmt-ipv4-prefix-length": "bad"`, 1)
	cyTopo := CytoTopology{}
	if _, err := cyTopo.UnmarshalContainerLabTopoV2([]byte(bad), "clab", nil); err == nil {
		t.Fatal("type-invalid JSON must return an error")
	}
}

func TestUnmarshalContainerLabTopoV2_DefaultRoleByKind(t *testing.T) {
	// netpilot-labs/TopoViewer#29: an unlabeled vJunos node gets its kind's icon;
	// a topoViewer-role label still wins, and a kind with no rule is a router.
	topo := `{"name": "roles", "type": "clab", "links": [], "nodes": [
		{"id": "r1", "kind": "juniper_vjunosrouter", "labels": {}},
		{"id": "s1", "kind": "juniper_vjunosswitch", "labels": {}},
		{"id": "s2", "kind": "juniper_vjunosswitch", "labels": {"topoViewer-role": "spine"}},
		{"id": "n1", "kind": "nokia_srlinux", "labels": {}}
	]}`
	cyTopo := CytoTopology{}
	out, err := cyTopo.UnmarshalContainerLabTopoV2([]byte(topo), "clab", nil)
	if err != nil {
		t.Fatalf("valid topology returned error: %v", err)
	}
	var elems []struct {
		Group string `json:"group"`
		Data  struct {
			ID   string `json:"id"`
			Role string `json:"topoViewerRole"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &elems); err != nil {
		t.Fatalf("cytoscape payload is not a JSON array: %v", err)
	}
	want := map[string]string{"r1": "router", "s1": "leaf", "s2": "spine", "n1": "router"}
	got := map[string]string{}
	for _, e := range elems {
		if e.Group == "nodes" {
			got[e.Data.ID] = e.Data.Role
		}
	}
	for id, role := range want {
		if got[id] != role {
			t.Errorf("node %s role = %q, want %q", id, got[id], role)
		}
	}
}

func TestLayoutHints(t *testing.T) {
	cases := []struct {
		kind, nodeType, image, name string
		role                        string
		tier                        int
	}{
		{"cisco_iol", "", "iol:17", "r1", "router", tierMiddle},
		{"cisco_iol", "L2", "iol-l2:17", "sw1", "leaf", tierAccess},
		{"cisco_iol", "l2", "iol-l2:17", "core-sw1", "spine", tierCore},
		{"arista_ceos", "", "ceos:4", "dc1-spine2", "spine", tierCore},
		{"arista_ceos", "", "ceos:4", "leaf3", "leaf", tierMiddle},
		{"nokia_srlinux", "", "srlinux", "leaf1", "leaf", tierMiddle},
		{"nokia_srlinux", "", "srlinux", "spine1", "spine", tierCore},
		{"frr", "", "quay.io/frrouting/frr:containerlab-10", "pe1", "router", tierEdge},
		{"cisco_xrd", "", "xrd", "p1", "router", tierMiddle},
		{"cisco_xrd", "", "xrd", "core1", "router", tierCore},
		{"paloalto_panos", "", "panos", "pa1", "dcgw", tierEdge},
		{"fortinet_fortigate", "", "fgt", "dc-fw-leaf", "dcgw", tierEdge},
		{"f5_bigip-ve", "", "bigip", "lb1", "dcgw", tierMiddle},
		{"f5_bigip-ve", "", "bigip", "leaf-lb", "dcgw", tierMiddle},
		{"f5_bigip-ve", "", "bigip", "edge-lb", "dcgw", tierEdge},
		{"generic_vm", "", "vrnetlab/fortinet_fortimanager:7.6.9", "fmg1", "controller", tierMiddle},
		{"generic_vm", "", "vrnetlab/fortinet_fortimanager:7.6.9", "core-fmg", "controller", tierCore},
		{"generic_vm", "", "vrnetlab/other_vm:1", "vm1", "router", tierMiddle},
		{"linux", "", "alpine:3", "host1", "server", tierEndpoint},
		{"linux", "", "alpine:3", "spine-probe", "server", tierEndpoint},
		{"linux", "", "frrouting/frr:v8.4.1", "edge1", "router", tierEdge},
		{"some_new_kind", "", "x", "access-7", "router", tierAccess},
	}
	for _, c := range cases {
		role, tier := layoutHints(c.kind, c.nodeType, c.image, c.name)
		if role != c.role || tier != c.tier {
			t.Errorf("layoutHints(%s, %q, %s, %s) = %s, %d; want %s, %d",
				c.kind, c.nodeType, c.image, c.name, role, tier, c.role, c.tier)
		}
	}
}

func TestUnmarshalContainerLabTopoV2_LayoutTier(t *testing.T) {
	topo := `{"name": "tiers", "type": "clab", "links": [], "nodes": [
		{"id": "spine1", "kind": "arista_ceos", "labels": {}},
		{"id": "host1", "kind": "linux", "image": "alpine:3", "labels": {}}
	]}`
	cyTopo := CytoTopology{}
	out, err := cyTopo.UnmarshalContainerLabTopoV2([]byte(topo), "clab", nil)
	if err != nil {
		t.Fatalf("valid topology returned error: %v", err)
	}
	var elems []struct {
		Group string `json:"group"`
		Data  struct {
			ID        string `json:"id"`
			ExtraData struct {
				LayoutTier *int `json:"layoutTier"`
			} `json:"extraData"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &elems); err != nil {
		t.Fatalf("cytoscape payload is not a JSON array: %v", err)
	}
	want := map[string]int{"spine1": tierCore, "host1": tierEndpoint}
	seen := 0
	for _, e := range elems {
		tier, ok := want[e.Data.ID]
		if e.Group != "nodes" || !ok {
			continue
		}
		seen++
		if e.Data.ExtraData.LayoutTier == nil || *e.Data.ExtraData.LayoutTier != tier {
			t.Errorf("node %s layoutTier = %v, want %d", e.Data.ID, e.Data.ExtraData.LayoutTier, tier)
		}
	}
	if seen != len(want) {
		t.Fatalf("saw %d of %d nodes", seen, len(want))
	}
}
