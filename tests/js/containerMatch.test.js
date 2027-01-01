// node --test tests/js/containerMatch.test.js
// A container's status message updates only its own node (TopoViewer#67): r1 is
// not r10, and a node named like its lab is not every container of the lab.
// Runs dev.js's own functions, cut from the page script by name.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const js = path.join(__dirname, "../../html-static/js");
const cytoscape = require(path.join(js, "library/cytoscape.min.js"));
const source = fs.readFileSync(path.join(js, "dev.js"), "utf8");

const functions = ["isContainerOfNode", "setNodeContainerStatus", "setNodeDataWithContainerAttribute"];

function cut(name) {
    const match = new RegExp(`^    function ${name}\\([\\s\\S]*?^    }$`, "m").exec(source);
    assert.ok(match, `${name} is in dev.js`);
    return match[0];
}

// Elements shaped like adaptorClab.go's output: a parent, devices, two markers each.
function page(t, lab, names) {
    const elements = [{ data: { id: "topoviewer:1", name: "topoviewer" } }];
    names.forEach((id) => {
        elements.push({ data: { id, name: id, parent: "topoviewer:1", extraData: { longname: `clab-${lab}-${id}` } } });
        ["Green", "Red"].forEach((c) => elements.push({ data: { id: `${id}-status${c}`, name: `${id}-status${c}` } }));
    });
    const cy = cytoscape({ headless: true, styleEnabled: true, elements });
    t.after(() => cy.destroy());
    const panel = { textContent: "" };
    const context = vm.createContext({
        cy,
        nodeContainerStatusVisibility: true,
        globalSelectedNode: `clab-${lab}-${names[0]}`,
        document: { getElementById: () => panel },
        console: { info() {} },
    });
    vm.runInContext(functions.map(cut).join("\n"), context);
    return {
        cy,
        panel,
        message(id, ip, status, state) {
            context.setNodeContainerStatus(`clab-${lab}-${id}`, status);
            context.setNodeDataWithContainerAttribute(`clab-${lab}-${id}`, status, state, ip, "");
        },
    };
}

for (const [lab, first, second] of [["fmg-lab", "fmg", "h2"], ["demo", "r1", "r10"]]) {
    for (const order of [[first, second], [second, first]]) {
        test(`lab ${lab}: ${first} and ${second} keep their own address and state (${order[0]} reports first)`, (t) => {
            const { cy, panel, message } = page(t, lab, [first, second]);
            const reports = {
                [first]: ["10.189.1.2", "Up 5 minutes", "running"],
                [second]: ["10.189.1.6", "Exited (1) 2 minutes ago", "exited"],
            };
            order.forEach((id) => message(id, ...reports[id]));

            for (const id of [first, second]) {
                const [ip, status, state] = reports[id];
                assert.equal(cy.getElementById(id).data("extraData").mgmtIpv4Addresss, ip);
                const docker = cy.getElementById(id).data("containerDockerExtraAttribute");
                assert.equal(docker.status, status);
                assert.equal(docker.state, state);
            }
            assert.equal(panel.textContent, "10.189.1.2", "the open panel shows the selected node's address");
            assert.equal(cy.getElementById(`${first}-statusGreen`).visible(), true);
            assert.equal(cy.getElementById(`${first}-statusRed`).visible(), false);
            assert.equal(cy.getElementById(`${second}-statusGreen`).visible(), false);
            assert.equal(cy.getElementById(`${second}-statusRed`).visible(), true);
        });
    }
}
