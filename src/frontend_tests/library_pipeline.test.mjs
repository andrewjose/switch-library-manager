import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";
import {
    PIPELINE_DEFAULTS, buildsText, defaultRunOptions, formatBytes, hasWork, peanutsBadgeHtml, peanutsExportText,
    peanutsFlagFor, peanutsTooltip, peanutsView, pipelineSettings, planSummary, resultsView, trashFolders, unpackableArchives, peanutsRowMatches,
    defaultSelection, toggleSelection, selectedActionKeys
} from "../frontend/library_pipeline.js";

const fixtures = JSON.parse(await readFile(new URL("./ui/pipeline_fixtures.json", import.meta.url), "utf8"));

test("pipeline defaults match the Go settings defaults", () => {
    assert.deepEqual({...PIPELINE_DEFAULTS}, fixtures.pipelineSettings);
    assert.deepEqual(pipelineSettings({}), fixtures.pipelineSettings);
    const saved = pipelineSettings({library_pipeline: {...fixtures.pipelineSettings, trim: false, keys_path: "/keys"}});
    assert.equal(saved.trim, false);
    assert.deepEqual(defaultRunOptions({library_pipeline: saved}),
        {unpack: true, merge: true, cleanup: true, trim: false, keys_path: "/keys", output_folder: ""});
});

test("Peanuts view badges only version mismatches and lists missing games separately", () => {
    const view = peanutsView(fixtures.peanuts);
    assert.equal(view.enabled, true);
    assert.equal(view.status, "Peanuts list: built-in snapshot, 0.1.11");
    assert.equal(view.mismatches.length, 1);
    assert.deepEqual(view.missing.map(flag => [flag.name, flag.supportedText]),
        [["Elm Expedition", "v0"], ["Fern Fables", "v196608 (1.3.0)"]]);
    // Case-insensitive lookup; games not on the list and missing games get no badge.
    assert.equal(peanutsFlagFor(view, "0100000000010000").name, "Amber Adventure");
    assert.equal(peanutsFlagFor(view, "0100000000030000"), undefined);
    assert.equal(peanutsFlagFor(view, "0100000000050000"), undefined);
    assert.equal(peanutsFlagFor(view, ""), undefined);

    const disabled = peanutsView(null);
    assert.equal(disabled.enabled, false);
    assert.equal(peanutsFlagFor(disabled, "0100000000010000"), undefined);
    assert.match(peanutsView({...fixtures.peanuts, source: "remote", note: "cache was stale"}).status,
        /downloaded, 0\.1\.11 \(cache was stale\)/);
});

test("badge tooltip says your version, the supported versions and what to do", () => {
    const flag = fixtures.peanuts.flags[0];
    assert.equal(peanutsTooltip(flag),
        "Peanuts Native: your version v65536; supported v131072 (1.0.2). Your version is older than every supported version: update this game.");
    const html = peanutsBadgeHtml(flag);
    assert.match(html, /class="badge peanuts-badge peanuts-older"/);
    assert.match(html, />Peanuts: update<\/span>$/);
    assert.match(peanutsBadgeHtml({...flag, direction: "newer"}), /Peanuts: too new/);
    assert.match(peanutsTooltip({...flag, direction: "different"}), /matches none of them/);
    assert.equal(peanutsBadgeHtml(undefined), "");
    assert.match(peanutsBadgeHtml({...flag, name: "<b>", supported: [{number: 1, display: '"x"'}]}), /&quot;x&quot;/);
    assert.equal(peanutsExportText(flag), "Peanuts: update (v65536; supported v131072 (1.0.2))");
    assert.equal(buildsText([]), "none listed");
});

test("plan summary counts runnable work and states the trash folder", () => {
    const report = fixtures.plan.report;
    assert.equal(hasWork(report), true);
    assert.equal(hasWork(fixtures.emptyPlan.report), false);
    assert.equal(hasWork(null), false);
    const summary = planSummary(report, "_to_delete");
    assert.match(summary, /^1 archive unpacked first/);
    assert.match(summary, /1 merge into XCI \(about 4\.0 GiB to write\)/);
    assert.match(summary, /0 trims/);
    assert.match(summary, /2 files moved to _to_delete/);
    assert.match(summary, /1 blocked action will not run/);
    const tight = {...report, space: [{dir: "/full", known: true, ok: false}]};
    assert.match(planSummary(tight), /Not enough free space in: \/full/);
});

test("results view, trash folders and sizes", () => {
    const plan = resultsView(fixtures.plan.report, "_to_delete");
    assert.equal(plan.apply, false);
    assert.match(plan.headline, /^Plan \(dry run, nothing changed\): 1 merge, 1 trim, 1 move to _to_delete, 1 blocked$/);
    assert.deepEqual(plan.actions.map(action => [action.kind, action.statusClass]),
        [["merge", "text-bg-primary"], ["trash", "text-bg-primary"], ["trim", "text-bg-secondary"]]);
    assert.equal(plan.actions[2].note, "padding is not all 0xFF");
    assert.deepEqual(plan.trashFolders, ["/synthetic/library/_to_delete"]);
    assert.deepEqual(plan.peanuts, {mismatches: 1, missing: 2});
    const applied = resultsView(fixtures.apply.report, "_to_delete");
    assert.match(applied.headline, /^Applied: .*, 2 done, 0 failed$/);
    assert.equal(resultsView(null), null);
    assert.deepEqual(trashFolders({archives: [{trashed_to: "C:\\lib\\_to_delete\\a.zip"}]}), ["C:\\lib\\_to_delete"]);
    assert.deepEqual([0, 1023, 1024, 1536 * 1024, 4 * 1024 ** 3, 200 * 1024 ** 2].map(formatBytes),
        ["0 B", "1023 B", "1.0 KiB", "1.5 MiB", "4.0 GiB", "200 MiB"]);
});

test("pipeline templates render plan results with escaped paths", async () => {
    const index = await readFile(new URL("../frontend/index.html", import.meta.url), "utf8");
    const jsrender = await readFile(new URL("../frontend/lib/js/jsrender/jsrender.min.js", import.meta.url), "utf8");
    const context = {window: {}};
    vm.createContext(context);
    vm.runInContext(jsrender, context);
    const block = index.match(/<script id="pipelineResultsTemplate" type="text\/x-jsrender">([\s\S]*?)<\/script>/)?.[1];
    assert.ok(block, "results template exists");
    const template = context.window.jsrender.templates(block);
    const rendered = template.render({view: resultsView(fixtures.plan.report, "_to_delete")});
    assert.match(rendered, /Birch &amp; Bloom\.xci/);
    assert.match(rendered, /data-path="\/synthetic\/library\/_to_delete"/);
    assert.match(rendered, /Skipped files \(1\)/);
    assert.match(rendered, /padding is not all 0xFF/);
    assert.match(template.render({error: "<boom>"}), /&lt;boom&gt;/);

    const library = index.match(/<script id="libraryTemplate" type="text\/x-jsrender">([\s\S]*?)<\/script>/)?.[1];
    const libraryTemplate = context.window.jsrender.templates(library);
    const data = {folder: "/synthetic/library", library: [{}], num_issues: 0, keys: true};
    const withFlags = libraryTemplate.render({...data, peanuts: peanutsView(fixtures.peanuts), peanutsOnly: true});
    assert.match(withFlags, /Peanuts list: built-in snapshot, 0\.1\.11/);
    assert.match(withFlags, /id="library-peanuts-filter" checked/);
    assert.match(withFlags, /Peanuts mismatch \(1\)/);
    assert.match(withFlags, /Supported by Peanuts but not in library \(2\)/);
    assert.match(withFlags, /Fern Fables/);
    assert.doesNotMatch(withFlags, /Supported in Peanuts/);
    const supportedView = peanutsView({...fixtures.peanuts, supported_in_library: ["0100000000010000", "0100000000020000"]});
    const withSupported = libraryTemplate.render({...data, peanuts: supportedView, peanutsSupportedOnly: true});
    assert.match(withSupported, /id="library-peanuts-supported-filter" checked/);
    assert.match(withSupported, /Supported in Peanuts \(2\)/);
    const withFilters = libraryTemplate.render({...data, peanuts: peanutsView(null), genres: ["Action", "Puzzle"],
        catalogFilter: {genre: "Puzzle", from: "2020-01-01", to: ""}});
    assert.match(withFilters, /<option value="Puzzle" selected>Puzzle<\/option>/);
    assert.doesNotMatch(withFilters, /<option value="Action" selected/);
    assert.match(withFilters, /id="library-released-from"[^>]*value="2020-01-01"/);
    assert.match(withFilters, /id="library-columns-list"/);
    const without = libraryTemplate.render({...data, peanuts: peanutsView(null)});
    assert.doesNotMatch(without, /Peanuts/);
});

test("archives already in the library are not counted as work", () => {
    const report = {
        actions: [],
        archives: [
            { path: "/a/dup.zip", status: "skipped", reason: "already in the library" },
            { path: "/a/new.zip", status: "planned" }
        ]
    };
    assert.deepEqual(unpackableArchives(report).map(a => a.path), ["/a/new.zip"]);
    assert.equal(hasWork(report), true);
    assert.match(planSummary(report, "_to_delete"), /^1 archive unpacked first/);
    const onlySkipped = { actions: [], archives: [report.archives[0]] };
    assert.equal(hasWork(onlySkipped), false);
    assert.equal(unpackableArchives(null).length, 0);
});

test("Peanuts library filters combine", () => {
    const view = peanutsView({
        source: "snapshot", app_version: "1",
        supported_in_library: ["0100000000010000", "0100000000020000"],
        flags: [{kind: "version-mismatch", title_id: "0100000000020000", supported: [], have: 0}]
    });
    const row = id => ({titleId: id});
    assert.equal(peanutsRowMatches(view, row("0100000000030000"), false, false), true);
    assert.equal(peanutsRowMatches(view, row("0100000000030000"), false, true), false);
    assert.equal(peanutsRowMatches(view, row("0100000000010000"), false, true), true);
    assert.equal(peanutsRowMatches(view, row("0100000000010000"), true, false), false);
    assert.equal(peanutsRowMatches(view, row("0100000000020000"), true, true), true);
    assert.equal(peanutsRowMatches(view, row("0100000000020000".toLowerCase()), false, true), true);
    assert.equal(peanutsRowMatches(peanutsView(null), row("x"), false, true), false);
    assert.equal(peanutsView(null).supported.size, 0);
});

function selectionReport() {
    const action = (id, key, kind, status, after = 0, extra = {}) => ({id, key, kind, status, after, sources: ["/a/" + key], bytes: 0, ...extra});
    return {mode: "plan", archives: [], space: [], summary: {bytes_to_write: 999, bytes_trimmed: 5},
        actions: [
            action(1, "merge-A", "merge", "planned", 0, {bytes: 1000}),
            action(2, "trash-A1", "trash", "planned", 1),
            action(3, "trash-A2", "trash", "planned", 1),
            action(4, "merge-B", "merge", "planned", 0, {bytes: 500}),
            action(5, "trash-B", "trash", "planned", 4),
            action(6, "trash-C", "trash", "planned"),
            action(7, "merge-D", "merge", "blocked")
        ]};
}

test("selection defaults to every planned action", () => {
    const report = selectionReport();
    assert.deepEqual([...defaultSelection(report)].sort(), ["merge-A", "merge-B", "trash-A1", "trash-A2", "trash-B", "trash-C"]);
    assert.deepEqual(selectedActionKeys(report, defaultSelection(report)).length, 6);
    assert.deepEqual(selectedActionKeys(report, new Set()), []);
});

test("a merge and the moves that wait for it are ticked together", () => {
    const report = selectionReport();
    let selection = toggleSelection(report, defaultSelection(report), "merge-A", false);
    assert.deepEqual([...selection].sort(), ["merge-B", "trash-B", "trash-C"]);
    // ticking a move brings its merge back, but not the other move
    selection = toggleSelection(report, selection, "trash-A1", true);
    assert.deepEqual([...selection].sort(), ["merge-A", "merge-B", "trash-A1", "trash-B", "trash-C"]);
    // a move can be unticked on its own
    selection = toggleSelection(report, selection, "trash-A1", false);
    assert.equal(selection.has("merge-A"), true);
    assert.equal(selection.has("trash-A1"), false);
    // ticking a merge ticks its moves
    selection = toggleSelection(report, new Set(), "merge-B", true);
    assert.deepEqual([...selection].sort(), ["merge-B", "trash-B"]);
    assert.equal(toggleSelection(report, new Set(["x"]), "no-such-key", true).has("x"), true);
});

test("the confirmation summary and hasWork follow the ticks", () => {
    const report = selectionReport();
    const all = defaultSelection(report);
    assert.match(planSummary(report, "_to_delete", all), /2 merges into XCI \(about 1\.5 KiB to write\)/);
    assert.doesNotMatch(planSummary(report, "_to_delete", all), /left out/);
    const some = toggleSelection(report, all, "merge-A", false);
    const text = planSummary(report, "_to_delete", some);
    assert.match(text, /1 merge into XCI \(about 500 B to write\)/);
    assert.match(text, /3 actions left out \(not ticked\)/);
    assert.match(text, /1 blocked action will not run/);
    assert.equal(hasWork(report, new Set()), false);
    assert.equal(hasWork(report, some), true);
    assert.equal(hasWork(report), true);
});

test("results view marks tickable rows", () => {
    const report = selectionReport();
    const view = resultsView(report, "_to_delete", toggleSelection(report, defaultSelection(report), "trash-C", false));
    assert.equal(view.selectable, true);
    assert.equal(view.plannedCount, 6);
    assert.equal(view.selectedCount, 5);
    const byId = Object.fromEntries(view.actions.map(a => [a.id, a]));
    assert.equal(byId[6].canSelect && byId[6].selected, false);
    assert.equal(byId[1].canSelect && byId[1].selected, true);
    assert.equal(byId[7].canSelect, false);
    assert.equal(resultsView({...report, mode: "apply"}, "_to_delete").selectable, false);
});
