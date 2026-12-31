package cloudshellwrapper

import (
	"errors"
	"net/http"
	"strings"

	topoengine "github.com/asadarafat/topoViewer/go_topoengine"
)

// The device console: a terminal on ONE node of the served lab. The server picks the command from its own topology;
// the browser names a node and nothing else. The process is the session, so it ends with the device's CLI and never
// falls back to the host's shell (that is pathXTermJS, a separate path a gate in front of the viewer can refuse).

// How a kind's console is opened.
const (
	consoleSSH   = "ssh"   // ssh to the management address, with the kind's password when it is known
	consoleFRR   = "frr"   // ssh once the daemons are up, else vtysh in the container
	consoleVtysh = "vtysh" // docker exec, vtysh
	consoleBash  = "bash"  // docker exec, bash
)

type consoleLogin struct{ mode, user, password string }

// consoleLogins holds the default credentials per topoengine.DeviceKind: the containerlab kind
// (https://containerlab.dev/manual/kinds/), or the device a generic_vm image holds.
var consoleLogins = map[string]consoleLogin{
	"frr":                  {consoleFRR, "admin", "admin"},
	"frrouting":            {consoleFRR, "admin", "admin"},
	"linux":                {consoleBash, "", ""},
	"cisco_iol":            {consoleSSH, "admin", "admin"},
	"arista_ceos":          {consoleSSH, "admin", "admin"},
	"juniper_crpd":         {consoleSSH, "root", "clab123"},
	"paloalto_panos":       {consoleSSH, "admin", "Admin@123"},
	"nokia_srlinux":        {consoleSSH, "admin", "NokiaSrl1!"},
	"vyosnetworks_vyos":    {consoleSSH, "admin", "admin"},
	"fortinet_fortigate":   {consoleSSH, "admin", "Fortinet!1234"}, // FortiOS 7.6.5+ password policy
	"cisco_xrd":            {consoleSSH, "clab", "clab@123"},
	"cisco_n9kv":           {consoleSSH, "admin", "admin"},
	"aruba_aoscx":          {consoleSSH, "admin", "admin"},
	"dell_ftosv":           {consoleSSH, "admin", "admin"},
	"f5_bigip-ve":          {consoleSSH, "admin", "Labl@b!234"}, // the vrnetlab launcher replaces the kind's default; admin's shell is tmsh
	"mikrotik_chr":         {consoleSSH, "admin", "admin"},
	"mikrotik_ros":         {consoleSSH, "admin", "admin"}, // labs deployed before mikrotik_chr (containerlab-mcp#374)
	"juniper_vjunosrouter": {consoleSSH, "admin", "admin@123"},
	"juniper_vjunosswitch": {consoleSSH, "admin", "admin@123"},
	"sonic-vs":             {consoleSSH, "admin", "YourPaSsWoRd"}, // created by the NetPilot init script (containerlab-mcp#219)

	topoengine.KindFortiManager: {consoleSSH, "admin", "Fortinet!1234"}, // the vrnetlab launcher sets it, as on FortiGate
}

// consoleScript runs with its arguments as data ($1 container, $2 address, $3 mode, $4 user, $5 password) and hands
// the terminal to the device's CLI with exec: when that ends, so does the session.
//
//   - A container that is not running gets a plain message (containerlab-mcp#553). Only a definite answer counts: a
//     stopped state or no such container.
//   - ssh names the NetPilot lab client config when the host has it (containerlab-mcp
//     services/device_cli/lab_ssh_config: cloud path, then on-prem): the legacy algorithms an old lab image needs,
//     scoped to lab management addresses (containerlab-mcp#424). EscapeChar=none: no `~` commands on this host.
//   - frr: in the first second after a deploy sshd may not listen yet, and a vtysh never connects to a daemon that
//     starts after it. So wait, up to 10 tries, until `show watchfrr` reports daemons Up and none Down. An image
//     without sshd falls back to docker exec.
const consoleScript = `name=$1 host=$2 mode=$3 user=$4 password=$5
st=$(docker inspect -f '{{.State.Status}}' "$name" 2>&1)
case "$st" in
  exited|created|dead|paused|removing|*[Nn]o\ such\ *)
    printf '\n%s is not running. Ask the agent in the chat to redeploy this lab, then open the terminal again.\n\n' "$name"
    exit 0;;
esac
[ "$mode" = bash ] && exec docker exec -it "$name" bash
[ "$mode" = vtysh ] && exec docker exec -it "$name" vtysh
set -- -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no -o EscapeChar=none
for f in /opt/fastmcp/containerlab-mcp/services/device_cli/lab_ssh_config /opt/netpilot-mcp/server/services/device_cli/lab_ssh_config; do
  [ -r "$f" ] && { set -- -F "$f" "$@"; break; }
done
if [ "$mode" = frr ]; then
  ok=0
  for i in 1 2 3 4 5 6 7 8 9 10; do
    sshpass -p "$password" ssh "$@" -o ConnectTimeout=3 -n "$user@$host" 'show watchfrr' 2>/dev/null |
      awk '/ Up$/{u=1} / Down$/{d=1} END{exit !(u && !d)}' && { ok=1; break; }
    sleep 1
  done
  [ "$ok" = 1 ] || exec docker exec -it "$name" vtysh
fi
[ -n "$password" ] && exec sshpass -p "$password" ssh "$@" "$user@$host"
exec ssh "$@" "$user@$host"
`

var errNoSuchNode = errors.New("no such node in this lab")

// consoleArgv is the command of the console on the node called longname, or errNoSuchNode for a name the served
// topology does not hold (a container of another lab included).
func consoleArgv(topo *topoengine.CytoTopology, longname string) ([]string, error) {
	for _, node := range topo.ClabTopoDataV2.Nodes {
		if longname == "" || node.Longname != longname {
			continue
		}
		login, known := consoleLogins[topoengine.DeviceKind(node.Kind, node.Image)]
		if !known {
			login = consoleLogin{consoleSSH, "admin", ""}
		}
		if node.Kind == "linux" && strings.Contains(strings.ToLower(node.Image), "frr") {
			login.mode = consoleVtysh // labs deployed before the frr kind
		}
		// The management address first: the name needs an /etc/hosts entry that may be missing.
		host := node.MgmtIpv4Address
		if host == "" {
			host = node.Longname
		}
		return []string{"bash", "-c", consoleScript, "console", node.Longname, host, login.mode, login.user, login.password}, nil
	}
	return nil, errNoSuchNode
}

// consoleRequestArgv reads ?node=<container name> against the current topology.
func consoleRequestArgv(r *http.Request) ([]string, error) {
	topoStateMu.RLock()
	snapshot := cyTopo
	topoStateMu.RUnlock()
	return consoleArgv(&snapshot, r.URL.Query().Get("node"))
}
