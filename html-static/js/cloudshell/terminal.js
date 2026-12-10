(function() {
	// Function to get query parameters
	// Note: This app uses ? as separator between params (not standard &)
	var urlParam = function(name, w) {
		w = w || window;
		var rx = new RegExp('[\&|\?]' + name + '=([^\&\#\?]+)'),
			val = w.location.search.match(rx);
		return !val ? '' : val[1];
	};

	// Retrieve the RouterID and RouterName query parameters
	var routerId = urlParam('RouterID');
	var routerNameForTitle = urlParam('RouterName');

	console.log("routerId:", routerId);
	console.log("routerNameForTitle:", routerNameForTitle);

	// ?Shell=vm opens the VM's own shell: no device command is typed
	// (FE VM shell button).
	var vmShell = urlParam('Shell') === 'vm';

	document.title = vmShell ? 'VM shell' : `TopoViewer::${routerNameForTitle || routerId}`;


	// Initialize the terminal with the desired options
	var terminal = new Terminal({
		screenKeys: true,
		useStyle: true,
		cursorBlink: true,
		fullscreenWin: true,
		maximizeWin: true,
		screenReaderMode: true,
		cols: 128,
	});

	// Open the terminal in the specified HTML element
	terminal.open(document.getElementById("terminal"));

	// Tell the embedding application that the user is actively working in
	// this console. The console page runs either directly iframed or as a
	// popup opened from the topology view (window.open in dev.js) — in the
	// popup case the message goes to the opener page, which relays it to its
	// own parent when embedded. Throttled to at most one message per 30
	// seconds; a standalone console (no parent, no opener) sends nothing.
	// targetOrigin "*" is acceptable: the message carries no data, and the
	// embedding application is expected to validate event.origin on its side.
	var ACTIVITY_THROTTLE_MS = 30000;
	var lastActivitySentAt = 0;
	var notifyActivity = function() {
		var target = null;
		if (window.parent !== window) {
			target = window.parent;
		} else if (window.opener) {
			target = window.opener;
		}
		if (!target) {
			return;
		}
		var now = Date.now();
		if (now - lastActivitySentAt < ACTIVITY_THROTTLE_MS) {
			return;
		}
		lastActivitySentAt = now;
		target.postMessage({ type: "netpilot:console-activity" }, "*");
	};

	// onData fires on user input only (keystrokes/paste) — never on server
	// output — so an idle open terminal emits nothing.
	terminal.onData(notifyActivity);

	// Determine the WebSocket protocol based on the page's protocol
	var protocol = (location.protocol === "https:") ? "wss://" : "ws://";
	var url = protocol + location.host + "/xterm.js";
	var ws = new WebSocket(url);

	console.log(ws);

	// Load necessary addons
	var attachAddon = new AttachAddon.AttachAddon(ws);
	var fitAddon = new FitAddon.FitAddon();
	var webLinksAddon = new WebLinksAddon.WebLinksAddon();
	var unicode11Addon = new Unicode11Addon.Unicode11Addon();
	var serializeAddon = new SerializeAddon.SerializeAddon();

	terminal.loadAddon(fitAddon);
	terminal.loadAddon(webLinksAddon);
	terminal.loadAddon(unicode11Addon);
	terminal.loadAddon(serializeAddon);

	// Define WebSocket event handlers
	ws.onclose = function(event) {
		console.log(event);
		terminal.write('\r\n\nconnection has been terminated from the server-side (hit refresh to restart)\n');
	};

	ws.onopen = function() {
		terminal.loadAddon(attachAddon);
		terminal._initialized = true;
		terminal.focus();
		setTimeout(function() {
			fitAddon.fit();
		});

		// Get parameters from URL (URL uses ? as separator, so we need to clean up)
		var routerNameRaw = urlParam('RouterName');
		var routerName = routerNameRaw.split("?")[0];  // Remove trailing ?Kind=... if present
		var nodeKind = urlParam('Kind') || 'default';
		var nodeImage = decodeURIComponent(urlParam('Image') || '');

		// SSH to the mgmt IP (RouterID) when we have one — the container-name
		// route depends on a /etc/hosts entry that may be missing — and fall
		// back to the name otherwise. docker-exec kinds always need the name.
		var routerIp = urlParam('RouterID').split("?")[0];
		if (routerIp === 'undefined' || routerIp === 'null') routerIp = '';
		var sshHost = routerIp || routerName;

		// Every ssh below names the NetPilot lab SSH client config when the host
		// has it (containerlab-mcp services/device_cli/lab_ssh_config: cloud path
		// first, then the on-prem one): the legacy algorithms an old lab image
		// needs (IOS 15.x: ssh-rsa host key, SHA-1 key exchange), scoped there by
		// `Host` to lab management addresses. The host's own /etc/ssh/ssh_config
		// relaxes nothing (containerlab-mcp#424). On a host without the file
		// (an older server package) the command is plain `ssh`, as before.
		var labSsh = "ssh $(for f in /opt/fastmcp/containerlab-mcp/services/device_cli/lab_ssh_config /opt/netpilot-mcp/server/services/device_cli/lab_ssh_config; do [ -r $f ] && echo -F $f && break; done)";

		// Build command based on node kind
		// Reference: https://containerlab.dev/manual/kinds/
		var terminalCommand;
		if (nodeKind === 'frr' || nodeKind === 'frrouting') {
			// FRRouting on containerlab's frr kind (v0.83+): admin/admin over SSH
			// lands in vtysh (the kind's image runs sshd; live-login verified on
			// bench 2026-11-19, FRR 10.7.1). Two things happen in the first second
			// after a deploy (measured there: 6 of 7 logins got every daemon Down,
			// 1 of 7 was refused): sshd is not listening yet, and a vtysh
			// connects only to the daemons running when it starts and never to a
			// later one. So wait, up to 10 tries, until a one-shot `show watchfrr`
			// reports daemons Up and none Down, then open the session. An image
			// without sshd (plain FRR under the kind) falls back to docker exec.
			var frrSsh = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o ConnectTimeout=3 -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no";
			terminalCommand = "ok=0; for i in 1 2 3 4 5 6 7 8 9 10; do " + frrSsh + " -n admin@" + sshHost +
				" 'show watchfrr' 2>/dev/null | awk '/ Up$/{u=1} / Down$/{d=1} END{exit !(u && !d)}' && { ok=1; break; }; sleep 1; done; " +
				"if [ $ok = 1 ]; then " + frrSsh + " admin@" + sshHost + "; else docker exec -it " + routerName + " vtysh; fi";
		} else if (nodeKind === 'linux' && nodeImage.toLowerCase().includes('frr')) {
			// FRRouting on kind linux (labs deployed before the frr kind): docker
			// exec with vtysh for direct FRR CLI access
			terminalCommand = "docker exec -it " + routerName + " vtysh";
		} else if (nodeKind === 'linux') {
			// Linux containers: use docker exec for direct access
			terminalCommand = "docker exec -it " + routerName + " bash";
		} else if (nodeKind === 'cisco_iol') {
			// Cisco IOL: admin/admin
			terminalCommand = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'arista_ceos') {
			// Arista cEOS: admin/admin
			terminalCommand = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'juniper_crpd') {
			// Juniper cRPD: root/clab123
			terminalCommand = "sshpass -p 'clab123' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no root@" + sshHost;
		} else if (nodeKind === 'paloalto_panos') {
			// Palo Alto PAN: admin/Admin@123
			terminalCommand = "sshpass -p 'Admin@123' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'nokia_srlinux') {
			// Nokia SR Linux: admin/NokiaSrl1!
			terminalCommand = "sshpass -p 'NokiaSrl1!' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'vyosnetworks_vyos') {
			// VyOS: admin/admin
			terminalCommand = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'fortinet_fortigate') {
			// Fortinet FortiGate: admin/Fortinet!1234 (FortiOS 7.6.5+ policy-compliant)
			terminalCommand = "sshpass -p 'Fortinet!1234' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'cisco_xrd') {
			// Cisco XRd: clab/clab@123 (containerlab-injected)
			terminalCommand = "sshpass -p 'clab@123' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no clab@" + sshHost;
		} else if (nodeKind === 'cisco_n9kv') {
			// Cisco Nexus 9000v: admin/admin (containerlab-injected, vrnetlab-created)
			terminalCommand = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'aruba_aoscx') {
			// Aruba AOS-CX: admin/admin (containerlab-injected, vrnetlab-created)
			terminalCommand = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'dell_ftosv') {
			// Dell SmartFabric OS10: admin/admin (containerlab-injected, vrnetlab-created;
			// live-login verified on bench 2026-08-22)
			terminalCommand = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'mikrotik_chr' || nodeKind === 'mikrotik_ros') {
			// MikroTik RouterOS CHR: admin/admin (containerlab-injected, set by the
			// launcher at boot). mikrotik_chr is containerlab's own CHR kind
			// (v0.82+, containerlab-mcp#374); mikrotik_ros covers labs deployed
			// before it under the NetPilot launcher (live-login verified on bench
			// 2026-10-10, containerlab-mcp#288)
			terminalCommand = "sshpass -p 'admin' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'juniper_vjunosrouter' || nodeKind === 'juniper_vjunosswitch') {
			// Juniper vJunos-router / vJunos-switch: admin/admin@123 (containerlab's
			// default credentials for both kinds, nodes/vr_vjunosswitch, passed to the
			// vrnetlab launcher as --username/--password)
			terminalCommand = "sshpass -p 'admin@123' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else if (nodeKind === 'sonic-vs') {
			// SONiC community VS: admin/YourPaSsWoRd (created by the NetPilot init
			// script — containerlab registers no credentials for the kind;
			// live-login verified on bench 2026-09-29, containerlab-mcp#219)
			terminalCommand = "sshpass -p 'YourPaSsWoRd' " + labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		} else {
			// Other network devices: use SSH with admin user (default fallback, no auto-password)
			terminalCommand = labSsh + " -o LogLevel=ERROR -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no admin@" + sshHost;
		}
		// A node whose container is not running (its lab was not redeployed after
		// a VM restart, or the node stopped) gets a plain message, never a silent
		// return to the VM's shell (containerlab-mcp#553). Only a definite answer
		// counts: a stopped state or no such container. Anything else (docker
		// unreachable for this shell) runs the command as before, and the ssh
		// above prints its own connection error (LogLevel=ERROR, not -q).
		terminalCommand = "st=$(docker inspect -f '{{.State.Status}}' " + routerName + " 2>&1); case \"$st\" in " +
			"exited|created|dead|paused|removing|*[Nn]o\\ such\\ *) printf '\\n%s is not running. Ask the agent in the chat " +
			"to redeploy this lab, then open the terminal again.\\n\\n' '" + routerName + "';; " +
			"*) " + terminalCommand + ";; esac";
		if (!vmShell) {
			console.log("Terminal command: " + terminalCommand + " (kind: " + nodeKind + ", image: " + nodeImage + ")");
			ws.send(terminalCommand + "\n");
		}



		terminal.onResize(function(event) {
			var rows = event.rows;
			var cols = event.cols;
			var size = JSON.stringify({
				cols: cols,
				rows: rows + 1
			});
			var send = new TextEncoder().encode("\x01" + size);
			console.log('resizing to', size);


			ws.send(send);
			fitAddon.fit(); // this code indeedd
		});

		terminal.onTitleChange(function(event) {
			console.log(event);
		});

		// Fit the terminal to the window size when the window is resized
		window.onresize = function() {
			fitAddon.fit();
		};
	};
})();