// node --test tests/js/tieredLayout.test.js
// The lab graph's first layout on a headless cytoscape, fed elements shaped
// like adaptorClab.go's output (devices under "topoviewer:1", two status
// markers per device, layoutTier and group in extraData).
const test = require("node:test");
const assert = require("node:assert/strict");
const path = require("node:path");

const cytoscape = require(path.join(__dirname, "../../html-static/js/library/cytoscape.min.js"));
const layout = require(path.join(__dirname, "../../html-static/js/tieredLayout.js"));

const DEFAULT_PARENT = "topoviewer:1";

// A styled headless cytoscape keeps a timer running: destroy each at the end.
const made = [];
test.after(() => made.forEach((cy) => cy.destroy()));

function lab(devices, links, parentOf = () => DEFAULT_PARENT) {
    const elements = [];
    const parents = new Set();
    devices.forEach(([id, tier, group]) => {
        const parent = parentOf(id);
        parents.add(parent);
        elements.push({ data: { id, name: id, parent, lat: "52.5", lng: "13.4", extraData: { layoutTier: tier, group: group || "" } } });
        elements.push({ data: { id: `${id}-statusRed`, name: `${id}-statusRed` } });
        elements.push({ data: { id: `${id}-statusGreen`, name: `${id}-statusGreen` } });
    });
    parents.forEach((p) => elements.unshift({ data: { id: p, name: p.split(":")[0] } }));
    links.forEach(([a, b], i) => elements.push({ data: { id: `l${i}`, source: a, target: b } }));
    const cy = cytoscape({ headless: true, styleEnabled: true, elements });
    made.push(cy);
    return cy;
}

// Draw as dev.js does on first load.
function draw(cy) {
    const positions = layout.tieredLayoutPositions(cy);
    if (!positions) return null;
    layout.tieredGroupBoxes(cy);
    cy.layout({ name: "preset", positions: (n) => positions[n.id()], fit: false, animate: false }).run();
    layout.tieredCurveLongLinks(cy, positions);
    return positions;
}

// A straight link whose line runs over a device it does not end on.
function linksBehindDevices(cy, positions) {
    const devices = Object.keys(positions).filter((id) => !/-status(?:Green|Red)$/.test(id));
    const hidden = [];
    cy.edges().forEach((e) => {
        if (typeof e.scratch("tieredBow") === "number") return;
        const a = positions[e.data("source")];
        const b = positions[e.data("target")];
        const dx = b.x - a.x;
        const dy = b.y - a.y;
        const len = Math.hypot(dx, dy);
        devices.forEach((id) => {
            if (id === e.data("source") || id === e.data("target")) return;
            const p = positions[id];
            const along = ((p.x - a.x) * dx + (p.y - a.y) * dy) / (len * len);
            if (along <= 0 || along >= 1) return;
            if (Math.abs((p.x - a.x) * dy - (p.y - a.y) * dx) / len < 10) hidden.push(`${e.id()} behind ${id}`);
        });
    });
    return hidden;
}

// Two sites of 2 cores + 3 access + 2 hosts, two WAN routers; cores
// dual-homed to the WAN, access dual-homed to the cores.
function twoSites(groupOf = (g) => g) {
    const devices = [["p1", 1, groupOf("wan")], ["p2", 1, groupOf("wan")]];
    const links = [["p1", "p2"]];
    ["nyc", "sfo"].forEach((site) => {
        const c = [`${site}-core1`, `${site}-core2`];
        const a = [`${site}-acc1`, `${site}-acc2`, `${site}-acc3`];
        const h = [`${site}-h1`, `${site}-h2`];
        c.forEach((id) => devices.push([id, 1, groupOf(site)]));
        a.forEach((id) => devices.push([id, 2, groupOf(site)]));
        h.forEach((id) => devices.push([id, 3, groupOf(site)]));
        c.forEach((id) => { links.push([id, "p1"]); links.push([id, "p2"]); });
        links.push([c[0], c[1]]);
        a.forEach((id) => { links.push([id, c[0]]); links.push([id, c[1]]); });
        links.push([h[0], a[0]]);
        links.push([h[1], a[2]]);
    });
    return { devices, links };
}

const ys = (positions, ids) => ids.map((id) => positions[id].y);
const xs = (positions, ids) => ids.map((id) => positions[id].x);

test("no group: one row per tier across the lab, each row by name", () => {
    const { devices, links } = twoSites(() => "");
    const cy = lab(devices, links);
    const positions = draw(cy);
    const cores = ["nyc-core1", "nyc-core2", "p1", "p2", "sfo-core1", "sfo-core2"];
    assert.equal(new Set(ys(positions, cores)).size, 1, "every tier-1 device shares the top row");
    assert.ok(positions["nyc-acc1"].y > positions.p1.y);
    assert.equal(cy.nodes(".tiered-group").length, 0, "no box");
    assert.ok(cy.getElementById(DEFAULT_PARENT).nonempty(), "the default parent is left to dev.js");
});

test("one group: drawn exactly as with no group", () => {
    const none = twoSites(() => "");
    const one = twoSites(() => "site");
    const a = layout.tieredLayoutPositions(lab(none.devices, none.links));
    const b = layout.tieredLayoutPositions(lab(one.devices, one.links));
    assert.deepEqual(b, a);
    const cy = lab(one.devices, one.links);
    draw(cy);
    assert.equal(cy.nodes(".tiered-group").length, 0);
});

test("topoViewer-group labels keep the force layout", () => {
    const { devices, links } = twoSites();
    const cy = lab(devices, links, (id) => (id.startsWith("p") ? "wan:1" : DEFAULT_PARENT));
    assert.equal(layout.tieredLayoutPositions(cy), null);
});

test("groups: one box per group, tiers inside, the WAN on top centred", () => {
    const { devices, links } = twoSites();
    const cy = lab(devices, links);
    const positions = draw(cy);
    const site = (s) => devices.filter((d) => d[2] === s).map((d) => d[0]);

    // tiers inside each site: cores above access above hosts
    ["nyc", "sfo"].forEach((s) => {
        const core = Math.max(...ys(positions, site(s).filter((id) => id.includes("core"))));
        const acc = ys(positions, site(s).filter((id) => id.includes("acc")));
        const host = Math.min(...ys(positions, site(s).filter((id) => /-h\d/.test(id))));
        assert.equal(new Set(acc).size, 1, `${s} access share a row`);
        assert.ok(core < acc[0] && acc[0] < host, `${s}: cores, access, hosts top down`);
    });
    // sites side by side, nyc left of sfo, rows level
    assert.ok(Math.max(...xs(positions, site("nyc"))) < Math.min(...xs(positions, site("sfo"))));
    assert.equal(positions["nyc-core1"].y, positions["sfo-core1"].y);
    // the WAN above both, centred over them
    assert.ok(Math.max(...ys(positions, ["p1", "p2"])) < Math.min(...ys(positions, [...site("nyc"), ...site("sfo")])));
    const sites = xs(positions, [...site("nyc"), ...site("sfo")]);
    const mid = (Math.min(...sites) + Math.max(...sites)) / 2;
    assert.ok(Math.abs((positions.p1.x + positions.p2.x) / 2 - mid) < 1, "WAN centred");

    // one dashed box per group holding its devices, boxes apart
    const boxes = cy.nodes(".tiered-group");
    assert.deepEqual(boxes.map((b) => b.data("name")).sort(), ["nyc", "sfo", "wan"]);
    boxes.forEach((b) => {
        assert.deepEqual(b.children().map((n) => n.id()).sort(), site(b.data("name")).sort());
    });
    const bb = Object.fromEntries(boxes.map((b) => [b.data("name"), b.boundingBox({ includeLabels: false })]));
    const apart = (p, q) => p.x2 < q.x1 || q.x2 < p.x1 || p.y2 < q.y1 || q.y2 < p.y1;
    assert.ok(apart(bb.nyc, bb.sfo) && apart(bb.wan, bb.nyc) && apart(bb.wan, bb.sfo), "boxes do not overlap");
    assert.ok(cy.getElementById(DEFAULT_PARENT).empty(), "the emptied default parent is gone");
    // the GeoMap layout reads lat and lng off every node, boxes included
    boxes.forEach((b) => assert.deepEqual([b.data("lat"), b.data("lng")], ["52.5", "13.4"]));

    // markers follow their device
    assert.deepEqual(positions["nyc-acc2-statusRed"], positions["nyc-acc2"]);
    // no link runs behind a device, across boxes too
    assert.deepEqual(linksBehindDevices(cy, positions), []);
});

test("groups: the box style survives a style reload", () => {
    const { devices, links } = twoSites();
    const cy = lab(devices, links);
    draw(cy);
    cy.nodes().removeStyle();
    layout.tieredApplyStyles(cy);
    const box = cy.nodes(".tiered-group").first();
    assert.equal(box.style("border-style"), "dashed");
});

test("groups: a box's name draws above the links crossing it, the box passes events through (#49)", () => {
    const { devices, links } = twoSites();
    const cy = lab(devices, links);
    draw(cy);
    cy.nodes(".tiered-group").forEach((box) => {
        assert.equal(box.style("z-compound-depth"), "top");
        assert.equal(box.style("events"), "no");
        assert.equal(Number(box.style("text-background-opacity")), 1);
    });
});

test("groups: a device with no group sits outside every box", () => {
    const { devices, links } = twoSites();
    devices.push(["mgmt", 3, ""]);
    links.push(["mgmt", "nyc-core1"]);
    const cy = lab(devices, links);
    const positions = draw(cy);
    assert.ok(cy.getElementById("mgmt").parent().empty());
    const m = positions.mgmt;
    cy.nodes(".tiered-group").forEach((b) => {
        const bb = b.boundingBox({ includeLabels: false });
        assert.ok(!(m.x > bb.x1 && m.x < bb.x2 && m.y > bb.y1 && m.y < bb.y2), `mgmt outside ${b.data("name")}`);
    });
    assert.deepEqual(linksBehindDevices(cy, positions), []);
});

test("groups: with no group linking the others, the boxes sit in one row", () => {
    const devices = [["a1", 1, "a"], ["a2", 2, "a"], ["b1", 1, "b"], ["b2", 2, "b"]];
    const links = [["a1", "a2"], ["b1", "b2"], ["a1", "b1"]];
    const positions = draw(lab(devices, links));
    assert.equal(positions.a1.y, positions.b1.y);
    assert.ok(positions.a1.x < positions.b1.x);
});
