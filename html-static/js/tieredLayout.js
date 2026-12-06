/*
 * The lab graph's first layout (TopoViewer#43, #47): devices in rows by tier,
 * long links bowed around devices. Loaded before dev.js; node's test runner
 * requires it (tests/js/tieredLayout.test.js).
 */

// The default group every unlabeled node lands in (adaptorClab.go).
const TIERED_DEFAULT_PARENT = "topoviewer:1";
const TIERED_COL_GAP = 46;
const TIERED_ROW_GAP = 52;
const TIERED_ROW_MAX = 14;
const TIERED_MAX_ZOOM = 3.2;
// A group's dashed box: its padding around the devices, and the space
// between boxes (room for the label above each).
const TIERED_BOX_PAD = 16;
const TIERED_BOX_GAP = 44;
const TIERED_BOX_PREFIX = "tiered-group:";
// A box's padding around its devices, and the gap between its name, inside
// its top edge, and its first devices.
const TIERED_BOX_PADDING = 10;
const TIERED_LABEL_GAP = 4;

/** A device's two status markers follow it; they are not devices. */
function tieredMarkerOwner(cy, n) {
    const match = /^(.*)-status(?:Green|Red)$/.exec(n.id());
    return match && cy.getElementById(match[1]).nonempty() ? match[1] : null;
}

/** The lab's devices: leaves that are neither the default parent nor a marker. */
function tieredDevices(cy) {
    return cy.nodes().filter((n) => !n.isParent() && n.data("name") !== "topoviewer" && tieredMarkerOwner(cy, n) === null);
}

/**
 * The devices of each containerlab group (extraData.group), by group name;
 * devices with no group under "". Null unless at least two groups are named:
 * a lab with one group or none is drawn as one block.
 */
function tieredGroups(nodes) {
    const groups = new Map();
    nodes.forEach((n) => {
        const group = String(n.data("extraData")?.group || "").trim();
        if (!groups.has(group)) groups.set(group, []);
        groups.get(group).push(n.id());
    });
    const named = [...groups.keys()].filter((g) => g !== "");
    return named.length >= 2 ? groups : null;
}

/**
 * Positions for the first draw: one row per tier (extraData.layoutTier, set
 * from the node's kind and name), each row ordered to sit under its
 * neighbours in the rows next to it. A lab whose nodes all share one tier
 * and are linked is drawn as a ring. A lab whose devices name two or more
 * containerlab groups is drawn one block per group (tieredGroupBoxes boxes
 * them). Returns null when the lab file groups its own nodes
 * (topoViewer-group labels): that lab keeps the force layout.
 */
function tieredLayoutPositions(cy) {
    const leaves = cy.nodes().filter((n) => !n.isParent() && n.data("name") !== "topoviewer");
    const nodes = tieredDevices(cy);
    if (nodes.length === 0) return null;
    if (nodes.some((n) => (n.data("parent") || TIERED_DEFAULT_PARENT) !== TIERED_DEFAULT_PARENT)) return null;

    const ids = nodes.map((n) => n.id());
    const known = new Set(ids);
    const tierOf = {};
    nodes.forEach((n) => {
        const tier = Number(n.data("extraData")?.layoutTier);
        tierOf[n.id()] = Number.isFinite(tier) ? tier : 2;
    });
    const neighbours = {};
    ids.forEach((id) => { neighbours[id] = new Set(); });
    cy.edges().forEach((e) => {
        const a = e.data("source");
        const b = e.data("target");
        if (a !== b && known.has(a) && known.has(b)) {
            neighbours[a].add(b);
            neighbours[b].add(a);
        }
    });

    const groups = tieredGroups(nodes);
    const positions = groups ? tieredGroupedPositions(groups, tierOf, neighbours) : tieredBlock(ids, tierOf, neighbours);
    leaves.forEach((n) => {
        const owner = tieredMarkerOwner(cy, n);
        if (owner !== null) positions[n.id()] = { ...positions[owner] };
    });
    return positions;
}

/**
 * One group per block, each block its tier rows, laid out in lines: a group
 * linked to two or more other groups (a WAN, a core) on the top line,
 * centred, the rest below side by side, each under the groups it links to.
 * A line wider than a long row wraps. Each block keeps TIERED_BOX_PAD clear
 * around it for its box.
 */
function tieredGroupedPositions(groups, tierOf, neighbours) {
    const groupOf = {};
    groups.forEach((ids, group) => ids.forEach((id) => { groupOf[id] = group; }));
    const byName = (a, b) => a.localeCompare(b, undefined, { numeric: true });
    const names = [...groups.keys()].sort(byName);

    const blocks = {};
    const linkedGroups = {};
    names.forEach((group) => {
        const ids = groups.get(group);
        const inside = {};
        linkedGroups[group] = new Set();
        ids.forEach((id) => {
            inside[id] = new Set([...neighbours[id]].filter((n) => groupOf[n] === group));
            neighbours[id].forEach((n) => { if (groupOf[n] !== group) linkedGroups[group].add(groupOf[n]); });
        });
        const local = tieredBlock(ids, tierOf, inside);
        const xs = ids.map((id) => local[id].x);
        const ys = ids.map((id) => local[id].y);
        const minX = Math.min(...xs);
        const minY = Math.min(...ys);
        blocks[group] = {
            local,
            minX,
            minY,
            width: Math.max(...xs) - minX + 2 * TIERED_BOX_PAD,
            height: Math.max(...ys) - minY + 2 * TIERED_BOX_PAD,
        };
    });

    let top = names.filter((g) => g !== "" && linkedGroups[g].size >= 2);
    if (top.length === names.length) top = [];
    const rest = names.filter((g) => !top.includes(g));

    const maxWidth = Math.max(TIERED_ROW_MAX * TIERED_COL_GAP, ...names.map((g) => blocks[g].width));
    const wrap = (line) => {
        const lines = [[]];
        let width = 0;
        line.forEach((g) => {
            const w = blocks[g].width;
            if (lines[lines.length - 1].length && width + TIERED_BOX_GAP + w > maxWidth) {
                lines.push([]);
                width = 0;
            }
            width += (lines[lines.length - 1].length ? TIERED_BOX_GAP : 0) + w;
            lines[lines.length - 1].push(g);
        });
        return lines;
    };

    const positions = {};
    let y = 0;
    const place = (line) => {
        const width = line.reduce((sum, g) => sum + blocks[g].width, 0) + TIERED_BOX_GAP * (line.length - 1);
        let x = -width / 2;
        line.forEach((g) => {
            const block = blocks[g];
            groups.get(g).forEach((id) => {
                positions[id] = {
                    x: x + TIERED_BOX_PAD + block.local[id].x - block.minX,
                    y: y + TIERED_BOX_PAD + block.local[id].y - block.minY,
                };
            });
            x += block.width + TIERED_BOX_GAP;
        });
        y += Math.max(...line.map((g) => blocks[g].height)) + TIERED_BOX_GAP;
    };
    wrap(top).filter((line) => line.length).forEach(place);
    // Below the top line, each group sits under the devices it links to.
    const under = (g) => {
        const xs = [];
        groups.get(g).forEach((id) => neighbours[id].forEach((n) => { if (positions[n]) xs.push(positions[n].x); }));
        return xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : 0;
    };
    const key = {};
    rest.forEach((g) => { key[g] = under(g); });
    const ordered = top.length ? [...rest].sort((a, b) => key[a] - key[b] || byName(a, b)) : rest;
    wrap(ordered).filter((line) => line.length).forEach(place);
    return positions;
}

/**
 * Positions of one block of devices from (0, 0): tier rows, or a ring when
 * they share one tier and are linked.
 */
function tieredBlock(ids, tierOf, neighbours) {
    const tiers = [...new Set(ids.map((id) => tierOf[id]))].sort((a, b) => a - b);
    const byName = (a, b) => a.localeCompare(b, undefined, { numeric: true });
    let rows = tiers.map((tier) => ids.filter((id) => tierOf[id] === tier).sort(byName));
    const linked = ids.some((id) => neighbours[id].size > 0);

    // One row of linked nodes reads better as a ring.
    if (rows.length === 1 && linked && ids.length > 2) {
        const radius = Math.max(40, (ids.length * TIERED_COL_GAP) / (2 * Math.PI));
        const positions = {};
        tieredRingOrder([...ids].sort(byName), neighbours).forEach((id, i, all) => {
            const angle = (2 * Math.PI * i) / all.length - Math.PI / 2;
            positions[id] = { x: radius * Math.cos(angle), y: radius * Math.sin(angle) };
        });
        return positions;
    }

    // Order each row by the mean place of its neighbours in the row before,
    // down then up, a few times.
    const place = {};
    const index = () => rows.forEach((row) => row.forEach((id, i) => { place[id] = i / Math.max(1, row.length - 1); }));
    const sortBy = (row, other) => {
        const inOther = new Set(other);
        const key = {};
        row.forEach((id) => {
            const near = [...neighbours[id]].filter((n) => inOther.has(n));
            key[id] = near.length ? near.reduce((sum, n) => sum + place[n], 0) / near.length : place[id];
        });
        return [...row].sort((a, b) => key[a] - key[b]);
    };
    index();
    for (let pass = 0; pass < 4; pass++) {
        for (let i = 1; i < rows.length; i++) { rows[i] = sortBy(rows[i], rows[i - 1]); index(); }
        for (let i = rows.length - 2; i >= 0; i--) { rows[i] = sortBy(rows[i], rows[i + 1]); index(); }
    }

    // A long row wraps into staggered lines so the picture stays readable.
    const positions = {};
    let y = 0;
    rows.forEach((row) => {
        const lines = Math.ceil(row.length / TIERED_ROW_MAX);
        const perLine = Math.ceil(row.length / lines);
        for (let line = 0; line < lines; line++) {
            const members = row.slice(line * perLine, (line + 1) * perLine);
            const shift = lines > 1 && line % 2 === 1 ? TIERED_COL_GAP / 2 : 0;
            members.forEach((id, i) => {
                positions[id] = { x: (i - (members.length - 1) / 2) * TIERED_COL_GAP + shift, y };
            });
            y += line < lines - 1 ? TIERED_ROW_GAP * 0.7 : TIERED_ROW_GAP;
        }
    });
    return positions;
}

/**
 * A straight link that would run behind a device it does not end on (a link
 * along a row, or one that skips a row) is bowed around it, further the more
 * devices it passes, so it never reads as a link to that device.
 */
function tieredCurveLongLinks(cy, positions) {
    const devices = Object.keys(positions).filter((id) => !/-status(?:Green|Red)$/.test(id));
    const CLEAR = 10; // closer than this to a device centre is behind its icon
    const parallel = {};
    cy.edges().forEach((edge) => {
        const from = edge.data("source");
        const to = edge.data("target");
        const a = positions[from];
        const b = positions[to];
        if (!a || !b) return;
        const dx = b.x - a.x;
        const dy = b.y - a.y;
        const length = Math.hypot(dx, dy);
        if (length === 0) return;
        const passed = devices.filter((id) => {
            if (id === from || id === to) return false;
            const p = positions[id];
            const along = ((p.x - a.x) * dx + (p.y - a.y) * dy) / (length * length);
            if (along <= 0 || along >= 1) return false;
            return Math.abs((p.x - a.x) * dy - (p.y - a.y) * dx) / length < CLEAR;
        }).length;
        if (passed === 0) return;
        // Parallel links between the same two devices fan out, as they do
        // when drawn straight.
        const pair = [from, to].sort().join("\u0000");
        const nth = parallel[pair] = (parallel[pair] ?? -1) + 1;
        // A positive distance bows to the right of source → target: a link
        // along a row always bows over it, whichever end is its source.
        const over = dy === 0 ? (dx > 0 ? -1 : 1) : (from < to ? 1 : -1);
        edge.scratch("tieredBow", over * (14 + 7 * passed + 9 * nth));
    });
    tieredApplyStyles(cy);
}

/**
 * One dashed box per group, labelled with its name, around the devices
 * tieredLayoutPositions placed by group; a device with no group leaves the
 * default parent too. Does nothing for a lab drawn as one block.
 */
function tieredGroupBoxes(cy) {
    const nodes = tieredDevices(cy);
    const groups = tieredGroups(nodes);
    if (!groups) return;
    groups.forEach((ids, group) => {
        let parent = null;
        if (group !== "") {
            parent = TIERED_BOX_PREFIX + group;
            // The GeoMap layout reads every node's lat and lng: a box takes
            // its first device's.
            const first = cy.getElementById(ids[0]);
            cy.add({
                group: "nodes",
                data: { id: parent, name: group, lat: first.data("lat"), lng: first.data("lng") },
                classes: "tiered-group",
                selectable: false,
            });
        }
        ids.forEach((id) => cy.getElementById(id).move({ parent }));
    });
    const emptied = cy.getElementById(TIERED_DEFAULT_PARENT);
    if (emptied.nonempty() && emptied.children().empty()) emptied.remove();
    tieredApplyStyles(cy);
}

/**
 * Draw the bows and the group boxes; loadCytoStyle clears inline styles, so
 * it calls this too.
 */
function tieredApplyStyles(cy) {
    cy.edges().forEach((edge) => {
        const bow = edge.scratch("tieredBow");
        if (typeof bow !== "number") return;
        edge.style({
            "curve-style": "unbundled-bezier",
            "control-point-distances": bow,
            "control-point-weights": 0.5,
        });
    });
    cy.nodes(".tiered-group").style({
        "shape": "round-rectangle",
        "background-opacity": 0,
        "border-width": 1,
        "border-style": "dashed",
        "border-color": "#8F96AC",
        "padding": `${TIERED_BOX_PADDING}px`,
        "label": "data(name)",
        "text-valign": "top",
        "text-halign": "left",
        "text-margin-x": 0,
        "text-margin-y": -2,
        "font-size": "9px",
        "text-background-color": "#000000",
        "text-background-opacity": 1,
        "z-index": 1,
        // A box is often one device wide, so the links from the group above
        // cross its top edge wherever the name sits, with their interface
        // labels just above it. The name sits inside the box under its top
        // edge, in room added above the devices, and the box draws above
        // links and devices (its body is clear) so nothing covers the name;
        // it takes no events, so what is inside it stays clickable.
        "z-compound-depth": "top",
        "events": "no",
    });
    // A left-aligned compound label above the box ends at its top-left
    // corner: it moves right by its width and down by its height. The box
    // grows upwards by what the name needs beyond its padding, so the name
    // sits just over the first devices, below the interface labels of the
    // links that enter there.
    cy.nodes(".tiered-group").forEach((box) => {
        const label = box.boundingBox({ includeNodes: false, includeEdges: false, includeLabels: true, includeOverlays: false });
        if (label.w === 0) return;
        const devices = box.children().boundingBox({ includeLabels: true, includeEdges: false, includeOverlays: false });
        box.style({
            "text-margin-x": label.w + 2,
            "text-margin-y": label.h + 2,
            "min-height": devices.h + Math.max(0, label.h + 2 + TIERED_LABEL_GAP - TIERED_BOX_PADDING),
            "min-height-bias-top": 1,
            "min-height-bias-bottom": 0,
        });
    });
}

/** Walk the links so ring neighbours are linked nodes where they can be. */
function tieredRingOrder(ids, neighbours) {
    const order = [];
    const seen = new Set();
    ids.forEach((start) => {
        let current = start;
        while (current !== undefined && !seen.has(current)) {
            seen.add(current);
            order.push(current);
            current = [...neighbours[current]].find((n) => !seen.has(n));
        }
    });
    return order;
}

if (typeof module !== "undefined" && module.exports) {
    module.exports = { tieredLayoutPositions, tieredCurveLongLinks, tieredGroupBoxes, tieredApplyStyles, TIERED_MAX_ZOOM };
}
