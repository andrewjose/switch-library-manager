import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";
import {
    PIPELINE_DEFAULTS, buildsText, defaultRunOptions, formatBytes, hasWork, peanutsBadgeHtml, peanutsExportText,
    peanutsFlagFor, peanutsTooltip, peanutsView, pipelineSettings, planSummary, resultsView, trashFolders, unpackableArchives, peanutsRowMatches,
    defaultSelection, toggleSelection, selectedActionKeys, gamesView, ignoredItems, splitWarnings, sourceRole, gameNameFromFile,
    inboxConfigured, inboxRunOptions, extractSummary, extractCancelled
} from "../frontend/library_pipeline.js";

const fixtures = JSON.parse(await readFile(new URL("./ui/pipeline_fixtures.json", import.meta.url), "utf8"));

test("pipeline defaults match the Go settings defaults", () => {
    assert.deepEqual({...PIPELINE_DEFAULTS}, fixtures.pipelineSettings);
    assert.deepEqual(pipelineSettings({}), fixtures.pipelineSettings);
    const saved = pipelineSettings({library_pipeline: {...fixtures.pipelineSettings, trim: false, keys_path: "/keys"}});
    assert.equal(saved.trim, false);
    assert.deepEqual(defaultRunOptions({library_pipeline: saved}),
        {unpack: true, merge: true, cleanup: true, trim: false, keys_path: "/keys", output_folder: "",
            inbox_run: false, inbox_folder: "", library_folder: "", extract: false});
    const inbox = defaultRunOptions({library_pipeline: {inbox_folder: "/in", library_folder: "/lib"}});
    assert.equal(inbox.inbox_folder, "/in");
    assert.equal(inbox.library_folder, "/lib");
    assert.equal(inbox.inbox_run, false);
    // Older settings without the inbox keys fall back to empty folders.
    assert.equal(pipelineSettings({library_pipeline: {trim: false}}).inbox_folder, "");
});

test("inboxConfigured needs both folders, from settings or from run options", () => {
    assert.equal(inboxConfigured(undefined), false);
    assert.equal(inboxConfigured({}), false);
    assert.equal(inboxConfigured({library_pipeline: {inbox_folder: "/in"}}), false);
    assert.equal(inboxConfigured({library_pipeline: {library_folder: "/lib"}}), false);
    assert.equal(inboxConfigured({library_pipeline: {inbox_folder: "/in", library_folder: "/lib"}}), true);
    assert.equal(inboxConfigured({inbox_folder: "/in", library_folder: "  "}), false);
    assert.equal(inboxConfigured(fixtures.inboxFolders), true);
});

test("inbox run options keep the stage choices and add the folders", () => {
    const base = {unpack: true, merge: true, cleanup: true, trim: false, keys_path: "", output_folder: ""};
    assert.deepEqual(inboxRunOptions(base, {inbox_folder: " /in ", library_folder: "/lib"}),
        {...base, inbox_run: true, inbox_folder: "/in", library_folder: "/lib", extract: false});
    assert.equal(inboxRunOptions(base, fixtures.inboxFolders, true).extract, true);
    assert.equal(base.inbox_run, undefined);
});

test("extract summary: headline, rows and counts", () => {
    assert.equal(extractSummary(null), null);
    assert.equal(extractSummary(undefined), null);
    const done = extractSummary(fixtures.extract);
    assert.equal(done.headline,
        "Extract archives (archives kept, only files added): 3 archives, 1 extracted, 1 skipped, 1 failed, 0 blocked - 1 file, 1.0 MiB");
    assert.deepEqual(done.counts, {archives: 3, planned: 0, done: 1, skipped: 1, failed: 1, blocked: 0, files: 1, bytes: 1048576});
    assert.deepEqual(done.rows.map(row => [row.name, row.status, row.note]), [
        ["Cobalt Quest.zip", "done", "1 file added to /synthetic/inbox"],
        ["Old Pack.zip", "skipped", "already extracted or already in the library"],
        ["Broken <1>.rar", "failed", "archive is encrypted"]
    ]);
    assert.equal(done.needsAttention, true);
    const dry = extractSummary(fixtures.extractDry);
    assert.match(dry.headline, /^Extract archives \(dry run, nothing written\): 1 archive, 1 to extract, 0 skipped/);
    assert.equal(dry.rows[0].note, "1 file would be added to /synthetic/inbox");
    assert.equal(dry.needsAttention, false);
    const kept = extractSummary({archives: [{path: "C:\\in\\a.zip", status: "done", extracted: [], kept: ["x.nsp"]}], summary: {}});
    assert.equal(kept.rows[0].name, "a.zip");
    assert.match(kept.rows[0].note, /1 file already there/);
    const tight = extractSummary({archives: [], summary: {}, space: [{dir: "/full", known: true, ok: false}], errors: ["boom"]});
    assert.equal(tight.lowSpaceText, "/full");
    assert.equal(tight.needsAttention, true);
    assert.equal(extractCancelled(fixtures.extract), false);
    assert.equal(extractCancelled({archives: [{status: "skipped", reason: "cancelled"}]}), true);
    assert.equal(extractCancelled(null), false);
});

test("results view carries the extract report (own or separate), null when absent", () => {
    assert.equal(resultsView(fixtures.plan.report, "_to_delete").extract, null);
    const own = resultsView({...fixtures.plan.report, extract: fixtures.extractDry}, "_to_delete");
    assert.equal(own.extract.counts.planned, 1);
    const separate = resultsView(fixtures.plan.report, "_to_delete", null, fixtures.extract);
    assert.equal(separate.extract.counts.done, 1);
    // The report's own extract wins over a stale separate one.
    assert.equal(resultsView({...fixtures.plan.report, extract: fixtures.extractDry}, "_to_delete", null, fixtures.extract).extract.counts.done, 0);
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
    assert.match(rendered, /Show ignored items \(1\)/);
    assert.match(rendered, /padding is not all 0xFF/);
    assert.match(rendered, /class="pipeline-card pipeline-card-ready/);
    assert.match(template.render({error: "<boom>"}), /&lt;boom&gt;/);
    assert.doesNotMatch(rendered, /pipeline-extract/);
    // Extract report: collapsed details above the Games cards, paths escaped.
    const view = resultsView(fixtures.plan.report, "_to_delete", null, fixtures.extract);
    const withExtract = template.render({view, extract: view.extract});
    assert.match(withExtract, /<section class="organization-section pipeline-extract"/);
    assert.match(withExtract, /Extract archives \(archives kept, only files added\): 3 archives, 1 extracted/);
    assert.match(withExtract, /Broken &lt;1&gt;\.rar/);
    assert.match(withExtract, /archive is encrypted/);
    assert.match(withExtract, /<details open>/, "failed archives open the details");
    assert.ok(withExtract.indexOf("pipeline-extract") < withExtract.indexOf("pipeline-results"), "extract comes before the plan");
    const quiet = resultsView(null, "_to_delete", null, fixtures.extractDry);
    assert.equal(quiet, null);
    const dryOnly = template.render({extract: extractSummary(fixtures.extractDry)});
    assert.match(dryOnly, /<details >/);
    assert.match(dryOnly, /1 file would be added/);
    assert.doesNotMatch(dryOnly, /pipeline-results"/);
    assert.match(template.render({extract: extractSummary({archives: [], summary: {}})}), /No archives found in the inbox\./);

    const pipelineBlock = index.match(/<script id="pipelineTemplate" type="text\/x-jsrender">([\s\S]*?)<\/script>/)?.[1];
    const pipelineTemplate = context.window.jsrender.templates(pipelineBlock);
    const tab = {folder: "/synthetic/library", folders: ["/synthetic/library"], options: defaultRunOptions({}), trash_folder: "_to_delete"};
    const set = pipelineTemplate.render({...tab, inbox: {configured: true, ...fixtures.inboxFolders}});
    for (const label of ["Extract archives</button>", "Plan inbox \\(dry run\\)</button>", "Process inbox…</button>", "Inbox folder</label>", "Library XCI folder</label>"]) {
        assert.match(set, new RegExp(label));
    }
    assert.match(set, /id="pipeline-inbox-folder" value="\/synthetic\/inbox"/);
    assert.match(set, /id="pipeline-inbox-library" value="\/synthetic\/xci"/);
    assert.ok(set.indexOf('id="pipeline-inbox"') < set.indexOf('id="pipeline-form"'), "Inbox section sits above the existing form");
    assert.match(set, /Plan \(dry run\)<\/button>/, "folder-mode controls stay");
    const unset = pipelineTemplate.render({...tab, inbox: {configured: false, inbox_folder: "", library_folder: ""}});
    assert.match(unset, /class="alert alert-warning pipeline-inbox-alert"/);
    assert.match(unset, /href="#settings"[^>]*>Open Settings</);
    assert.doesNotMatch(unset, /pipeline-inbox-process/);
    assert.match(unset, /id="pipeline-form"/);

    const settingsBlock = index.match(/<script id="settingsTemplate" type="text\/x-jsrender">([\s\S]*?)<\/script>/)?.[1];
    assert.match(settingsBlock, /name="pipeline_inbox_folder"[^>]*value="\{\{attr:library_pipeline\.inbox_folder\}\}"/);
    assert.match(settingsBlock, /name="pipeline_library_folder"[^>]*value="\{\{attr:library_pipeline\.library_folder\}\}"/);
    assert.match(settingsBlock, /data-settings-folder-target="pipeline_inbox_folder"/);
    assert.match(settingsBlock, /never deleted/);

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

const REAL = "F:\\Switch stuff\\";
const realReport = {
    mode: "plan",
    actions: [
        {id: 1, key: "m1", kind: "merge", status: "planned", bytes: 12 * 1024 ** 3, reason: "merge: merge base, latest update and DLC into one XCI",
            sources: [REAL + "Thief [010011B029276000][v0][US][Base].nsp", REAL + "Thief [010011B029276800][v131072][US][Up v1.0.2].nsp"],
            output: REAL + "Thief [010011B029276000][v0][US][Base].xci"},
        {id: 2, key: "t2", kind: "trash", status: "planned", after: 1, trash_dir: REAL + "_to_delete",
            sources: [REAL + "Thief [010011B029276000][v0][US][Base].nsp", REAL + "Thief [010011B029276800][v131072][US][Up v1.0.2].nsp"]},
        {id: 3, key: "m3", kind: "merge", status: "planned", bytes: 5 * 1024 ** 3, reason: "add the update/DLC NSPs to the existing XCI",
            sources: [REAL + "Octopath [01005270232F2000][v0][US].xci", REAL + "Octopath [01005270232F2800][v327680].nsp", REAL + "Octopath [DLC Deluxe][01005270232F3002][v0].nsp"],
            output: REAL + "Octopath [01005270232F2000][v0][US] (2).xci"},
        {id: 4, key: "tr4", kind: "trim", status: "planned", bytes: 922236416, sources: [REAL + "Tomodachi Life [010051F0207B2000][v1.0.0][US][Base].xci"]},
        {id: 5, key: "c5", kind: "trash", status: "planned", reason: "already included in an XCI at the same or a newer version",
            sources: [REAL + "A Short Hike [01004890117B2000][v0][Base].nsp"]}
    ],
    archives: [
        {path: REAL + "saves.zip", status: "skipped", reason: "no NSP/XCI/NSZ/XCZ files inside (nothing to unpack)"},
        {path: REAL + "Hogwarts.rar", status: "planned"}
    ],
    skipped: [
        {path: REAL + "mod.cfg", code: "unsupported", reason: "file type is not supported"},
        {path: REAL + "._junk.nsp", code: "malformed", reason: "failed to read split files"},
        {path: REAL + "Hogwarts Legacy [0100F7E00C70E800][327680][US][Update v1.0.5].nsp", code: "plan", reason: "plan: base game NSP missing; cannot build an XCI for 0100f7e00c70e000"},
        {path: REAL + "Hogwarts Legacy [DLC Hat][0100F7E00C70F002][v65536].nsp", code: "plan", reason: "plan: base game NSP missing; cannot build an XCI for 0100f7e00c70e000"}
    ],
    warnings: ["1 archive(s) will be unpacked first by --apply; their contents are not in this plan"],
    errors: [], space: [], summary: {merges: 2, trims: 1, trashes: 2}
};

test("plan cards: one card per game with a plain sentence, trash list and details", () => {
    const view = resultsView(realReport, "_to_delete");
    const cards = view.games.cards;
    assert.deepEqual(cards.map(card => card.title), ["Hogwarts Legacy", "Thief", "Octopath", "Tomodachi Life"]);
    const hogwarts = cards[0];
    assert.equal(hogwarts.tone, "bad");
    assert.match(hogwarts.sentence, /1 update and 1 DLC found, but no base game/);
    assert.match(hogwarts.message, /extract archives first/);
    assert.equal(hogwarts.canSelect, false);
    const thief = cards[1];
    assert.equal(thief.tone, "ready");
    assert.equal(thief.sentence, "Build a new XCI from the base game + 1 update.");
    assert.equal(thief.titleId, "010011B029276000");
    assert.equal(thief.trashed.length, 2);
    assert.equal(thief.created[0].size, "about 12.0 GiB");
    assert.match(cards[2].sentence, /^Add 1 update \+ 1 DLC to your existing XCI/);
    assert.match(cards[3].sentence, /^Trim unused padding .* save 879\.5 MiB|save 880/);
    assert.equal(cards[3].label, "Trim");
    assert.ok(thief.details.some(line => line.startsWith("to   ")));
});

test("plan cards: covered files are cleanup, not games; the trash moves of a merge stay on its card", () => {
    const view = resultsView(realReport, "_to_delete");
    assert.deepEqual(view.games.cleanup.map(item => item.name), ["A Short Hike [01004890117B2000][v0][Base].nsp"]);
    assert.equal(view.readyCount, 3);
    assert.equal(view.cleanupCount, 1);
    // Unticking the Thief merge also unticks its trash move (existing coupling).
    const selection = toggleSelection(realReport, defaultSelection(realReport), "m1", false);
    assert.equal(selection.has("t2"), false);
    const unticked = gamesView(realReport, "_to_delete", selection);
    assert.equal(unticked.cards.find(card => card.title === "Thief").selected, false);
});

test("noise stays out of the way: not-game skips, no-Switch-file archives and the unpack notice", () => {
    const view = resultsView(realReport, "_to_delete");
    const ignored = ignoredItems(realReport);
    assert.equal(ignored.count, 3); // 2 non-game skipped files + 1 archive with no Switch files
    assert.deepEqual(ignored.skipped.map(item => item.code), ["unsupported", "malformed"]);
    assert.equal(ignored.archives.length, 1);
    const warnings = splitWarnings(realReport);
    assert.equal(warnings.problems.length, 0);
    assert.equal(warnings.notes.length, 1);
    assert.equal(view.problemCount, 1); // only Hogwarts needs attention
    assert.equal(view.warningSplit.problems.length, 0);
});

test("file name helpers read the game name and what a file is", () => {
    assert.equal(gameNameFromFile(REAL + "FANTASY LIFE i The Girl [0100755017EE0000] [v786432] (1G+1U).xci"), "FANTASY LIFE i The Girl");
    assert.equal(gameNameFromFile("/x/Octopath [0100] (2).xci"), "Octopath");
    assert.equal(sourceRole("a [0100AAAAAAAAA000].nsp"), "base");
    assert.equal(sourceRole("a [0100AAAAAAAAA800].nsp"), "update");
    assert.equal(sourceRole("a [0100AAAAAAAAB001].nsp"), "dlc");
    assert.equal(sourceRole("a.xci"), "xci");
});
