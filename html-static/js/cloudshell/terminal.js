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

	// ?Shell=vm opens the VM's own shell (FE VM shell button).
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
	// A device console names its node and the server opens that node's CLI
	// (go_cloudshellwrapper/console.go); only the VM shell is the host's own.
	// The page's params are separated by "?", so a value never holds one.
	var url = protocol + location.host +
		(vmShell ? "/xterm.js" : "/console?node=" + encodeURIComponent(routerNameForTitle));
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