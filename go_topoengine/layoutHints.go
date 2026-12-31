package topoengine

import "strings"

// Layout tiers, top row first. A node with no role word in its name sits in
// the middle, endpoints sit at the bottom.
const (
	tierEdge     = 0
	tierCore     = 1
	tierMiddle   = 2
	tierAccess   = 3
	tierEndpoint = 4
)

// deviceClass is what a containerlab node is, read from its kind.
type deviceClass int

const (
	classRouter deviceClass = iota
	classSwitch
	classFirewall
	classLoadBalancer
	classManager
	classEndpoint
)

// KindFortiManager is DeviceKind's name for a FortiManager, which has no
// containerlab kind of its own.
const KindFortiManager = "fortinet_fortimanager"

// DeviceKind is the kind that picks a node's icon and login: its containerlab
// kind, except that the shared `generic_vm` is told apart by its image.
func DeviceKind(kind, image string) string {
	if kind == "generic_vm" && strings.Contains(strings.ToLower(image), "fortimanager") {
		return KindFortiManager
	}
	return kind
}

var classByKind = map[string]deviceClass{
	"arista_ceos":           classSwitch,
	"ceos":                  classSwitch,
	"aruba_aoscx":           classSwitch,
	"cisco_n9kv":            classSwitch,
	"dell_ftosv":            classSwitch,
	"dell_sonic":            classSwitch,
	"sonic-vs":              classSwitch,
	"sonic-vm":              classSwitch,
	"juniper_vjunosswitch":  classSwitch,
	"cumulus_cvx":           classSwitch,
	"bridge":                classSwitch,
	"ovs-bridge":            classSwitch,
	"paloalto_panos":        classFirewall,
	"fortinet_fortigate":    classFirewall,
	"juniper_vsrx":          classFirewall,
	"cisco_asav":            classFirewall,
	"cisco_ftdv":            classFirewall,
	"checkpoint_cloudguard": classFirewall,
	"f5_bigip-ve":           classLoadBalancer,
	KindFortiManager:        classManager,
	"linux":                 classEndpoint,
	"host":                  classEndpoint,
}

// routerImageWords mark a `linux` node that runs a routing stack (labs saved
// before the `frr` kind existed run FRR this way).
var routerImageWords = []string{"frr", "bird", "gobgp", "vyos", "quagga"}

var tierWords = []struct {
	tier  int
	words []string
}{
	{tierEdge, []string{"internet", "isp", "wan", "cloud", "border", "edge", "fw", "firewall", "pe"}},
	{tierCore, []string{"spine", "core", "super", "ce", "rr"}},
	{tierMiddle, []string{"leaf", "dist", "agg", "tor"}},
	{tierAccess, []string{"access", "acc"}},
}

func classOf(kind, nodeType, image string) deviceClass {
	kind = DeviceKind(strings.ToLower(kind), image)
	if kind == "cisco_iol" && strings.EqualFold(nodeType, "l2") {
		return classSwitch
	}
	class, ok := classByKind[kind]
	if !ok {
		return classRouter
	}
	if class == classEndpoint {
		image = strings.ToLower(image)
		for _, word := range routerImageWords {
			if strings.Contains(image, word) {
				return classRouter
			}
		}
	}
	return class
}

// nameTier is the tier a role word in the node's name asks for (`spine1`,
// `core-2`, `dc1-leaf3`), or -1 when the name has none.
func nameTier(name string) int {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r < 'a' || r > 'z'
	})
	for _, entry := range tierWords {
		for _, word := range words {
			for _, key := range entry.words {
				if word == key || (len(key) > 2 && strings.HasPrefix(word, key)) {
					return entry.tier
				}
			}
		}
	}
	return -1
}

// fabricRole is the icon a fabric word in the name asks for whatever the
// kind (an SR Linux `leaf1` is a leaf), or "" when the name has none.
func fabricRole(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r < 'a' || r > 'z'
	})
	for _, word := range words {
		switch {
		case strings.HasPrefix(word, "spine"), strings.HasPrefix(word, "super"):
			return "spine"
		case strings.HasPrefix(word, "leaf"), strings.HasPrefix(word, "tor"):
			return "leaf"
		}
	}
	return ""
}

// layoutHints picks the icon and the layout row of a node that carries no
// topoViewer labels. The row comes from a role word in its name, else from
// its kind; the icon from a fabric word in its name, else from its kind (a
// core-row switch gets the spine icon).
func layoutHints(kind, nodeType, image, name string) (role string, tier int) {
	class := classOf(kind, nodeType, image)
	if class == classEndpoint {
		return "server", tierEndpoint
	}
	tier = nameTier(name)
	if tier < 0 {
		// No role word: firewalls on top; routers, load balancers and managers above switches.
		switch class {
		case classFirewall:
			tier = tierEdge
		case classSwitch:
			tier = tierAccess
		default:
			tier = tierMiddle
		}
	}
	switch {
	case class == classFirewall, class == classLoadBalancer:
		role = "dcgw"
	case class == classManager:
		role = "controller"
	case fabricRole(name) != "":
		role = fabricRole(name)
	case class == classSwitch && tier <= tierCore:
		role = "spine"
	case class == classSwitch:
		role = "leaf"
	default:
		role = "router"
	}
	return role, tier
}
