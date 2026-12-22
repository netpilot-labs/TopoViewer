// node --test tests/js/pageAssets.test.js
// An air-gapped install must ask no outside site (TopoViewer#53): every script
// and style sheet of the lab pages is a file this repo ships.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const root = path.join(__dirname, "../..");
const pages = [
    "html-template/clab/index.html.tmpl",
    "html-template/clab/dev.html.tmpl",
    "html-static/js/cloudshell/index.html",
];

for (const page of pages) {
    test(`${page} loads only files from html-static`, () => {
        const html = fs.readFileSync(path.join(root, page), "utf8");
        const urls = [...html.matchAll(/<(?:script|link|img|iframe)\b[^>]*?\s(?:src|href)\s*=\s*["']([^"']+)["']/gi)].map((m) => m[1]);
        assert.ok(urls.length > 5, "the page's assets were found");
        for (const url of urls) {
            assert.doesNotMatch(url, /^([a-z][a-z0-9+.-]*:|\/\/)/i, `${url} is on another host`);
            const file = path.join(root, "html-static", url.split("?")[0]);
            assert.ok(fs.existsSync(file), `${url} is missing from html-static`);
        }
    });
}
