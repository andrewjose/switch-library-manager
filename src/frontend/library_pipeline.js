// Library pipeline tab and Peanuts Native flags: pure helpers shared by app.js
// and the unit tests. Reports come from the Go library package (see
// docs/library-pipeline.md for the JSON contract).

// Defaults of settings.library_pipeline, used when settings.json has no
// library_pipeline section yet.
export const PIPELINE_DEFAULTS = Object.freeze({
    keys_path: "",
    unpack: true,
    merge: true,
    cleanup: true,
    trim: true,
    trash_folder: "_to_delete",
    output_folder: "",
    output_name_template: "{BASE_NAME}",
    peanuts_check: true,
    peanuts_include_missing: true,
    peanuts_refresh: false,
    peanuts_url: "https://raw.githubusercontent.com/igawa6/peanuts-native/main/peanuts/games.json",
    inbox_folder: "",
    library_folder: ""
});

export function pipelineSettings(settings) {
    return Object.assign({}, PIPELINE_DEFAULTS, settings && settings.library_pipeline);
}

// The per-run choices the tab starts with.
export function defaultRunOptions(settings) {
    const p = pipelineSettings(settings);
    return {unpack: p.unpack, merge: p.merge, cleanup: p.cleanup, trim: p.trim,
        keys_path: p.keys_path, output_folder: p.output_folder,
        inbox_run: false, inbox_folder: p.inbox_folder, library_folder: p.library_folder, extract: false};
}

// Both folders of the inbox workflow are set. Takes the settings (with a
// library_pipeline section) or the per-run options / library_pipeline section.
export function inboxConfigured(source) {
    const folders = source && source.library_pipeline ? pipelineSettings(source) : (source || {});
    return Boolean(String(folders.inbox_folder || "").trim() && String(folders.library_folder || "").trim());
}

// The per-run options of an inbox run: the tab's stage choices plus the two
// folders. `extract` is only true for a run that extracts first (the Process
// flow extracts in its own step and plans with extract false).
export function inboxRunOptions(base, folders, extract = false) {
    return Object.assign({}, base, {
        inbox_run: true,
        inbox_folder: String(folders && folders.inbox_folder || "").trim(),
        library_folder: String(folders && folders.library_folder || "").trim(),
        extract: Boolean(extract)
    });
}

const SOURCE_LABELS = {snapshot: "built-in snapshot", cache: "cached copy", remote: "downloaded"};

export function versionText(number) {
    return "v" + Number(number || 0);
}

export function buildText(build) {
    return versionText(build.number) + (build.display ? " (" + build.display + ")" : "");
}

export function buildsText(builds) {
    return (builds || []).map(buildText).join(", ") || "none listed";
}

// The Library tab's view of a Peanuts report. Only version mismatches get a
// badge; games on the list with a supported version and games not on the
// list get none.
export function peanutsView(report) {
    if (!report) {
        return {enabled: false, status: "", mismatches: [], missing: [], byTitle: new Map(), supported: new Set()};
    }
    const flags = Array.isArray(report.flags) ? report.flags : [];
    const mismatches = flags.filter(flag => flag.kind === "version-mismatch");
    const missing = flags.filter(flag => flag.kind === "not-in-library")
        .map(flag => Object.assign({}, flag, {supportedText: buildsText(flag.supported)}));
    const byTitle = new Map(mismatches.map(flag => [String(flag.title_id || "").toUpperCase(), flag]));
    let status = "Peanuts list: " + (SOURCE_LABELS[report.source] || report.source || "unknown") +
        ", " + (report.app_version || "unknown version");
    if (report.note) status += " (" + report.note + ")";
    const supported = new Set((report.supported_in_library || []).map(id => String(id).toUpperCase()));
    return {enabled: true, status, mismatches, missing, byTitle, supported};
}

// Row filter for the Library tab: each switch narrows the list further.
export function peanutsRowMatches(view, data, mismatchOnly, supportedOnly) {
    const id = String(data && data.titleId || "").toUpperCase();
    if (mismatchOnly && !(view && view.byTitle && view.byTitle.has(id))) return false;
    if (supportedOnly && !(view && view.supported && view.supported.has(id))) return false;
    return true;
}

export function peanutsFlagFor(view, titleId) {
    if (!view || !view.byTitle || !titleId) return undefined;
    return view.byTitle.get(String(titleId).toUpperCase());
}

const DIRECTION_TEXT = {
    older: "Your version is older than every supported version: update this game.",
    newer: "Your version is newer than every supported version: Peanuts Native may not support it yet.",
    different: "Your version is between supported versions and matches none of them."
};

const DIRECTION_LABEL = {older: "update", newer: "too new", different: "version"};

export function peanutsTooltip(flag) {
    return "Peanuts Native: your version " + versionText(flag.have) +
        "; supported " + buildsText(flag.supported) + ". " +
        (DIRECTION_TEXT[flag.direction] || "Your version is not supported.");
}

export function peanutsBadgeLabel(flag) {
    return "Peanuts: " + (DIRECTION_LABEL[flag.direction] || "mismatch");
}

export function escapeText(value) {
    return String(value ?? "").replace(/[&<>"']/g, character => ({
        "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"
    })[character]);
}

export function peanutsBadgeHtml(flag) {
    if (!flag) return "";
    const direction = DIRECTION_LABEL[flag.direction] ? flag.direction : "different";
    return '<span class="badge peanuts-badge peanuts-' + direction + '" title="' + escapeText(peanutsTooltip(flag)) +
        '" aria-label="' + escapeText(peanutsTooltip(flag)) + '">' + escapeText(peanutsBadgeLabel(flag)) + "</span>";
}

// Text for CSV/Excel exports of the library table.
export function peanutsExportText(flag) {
    return flag ? peanutsBadgeLabel(flag) + " (" + versionText(flag.have) + "; supported " + buildsText(flag.supported) + ")" : "";
}

export function formatBytes(bytes) {
    const value = Number(bytes) || 0;
    if (value < 1024) return value + " B";
    const units = ["KiB", "MiB", "GiB", "TiB"];
    let size = value / 1024;
    let unit = 0;
    while (size >= 1024 && unit < units.length - 1) {
        size /= 1024;
        unit++;
    }
    return size.toFixed(size >= 100 ? 0 : 1) + " " + units[unit];
}

// Actions an apply would run: planned (not blocked, not left out), and ticked
// when a selection (a Set of action keys) is given.
export function runnableActions(report, selection) {
    return (report && report.actions || []).filter(action =>
        action.status !== "blocked" && action.status !== "skipped" && (!selection || selection.has(action.key)));
}

// Every planned action, ticked.
export function defaultSelection(report) {
    return new Set((report && report.actions || []).filter(action => action.status === "planned").map(action => action.key));
}

// Ticks or unticks one action. A merge and the moves that wait for it go
// together: unticking a merge unticks them, ticking one of them ticks its merge
// again (a move only makes sense after its merge), and ticking a merge ticks
// them. Returns a new Set.
export function toggleSelection(report, selection, key, checked) {
    const next = new Set(selection || []);
    const actions = report && report.actions || [];
    const target = actions.find(action => action.key === key);
    if (!target) return next;
    const waiting = actions.filter(action => action.after === target.id && action.status === "planned");
    if (checked) {
        next.add(key);
        const parent = target.after ? actions.find(action => action.id === target.after) : null;
        if (parent && parent.status === "planned") next.add(parent.key);
        if (target.kind === "merge") waiting.forEach(action => next.add(action.key));
    } else {
        next.delete(key);
        waiting.forEach(action => next.delete(action.key));
    }
    return next;
}

export function selectedActionKeys(report, selection) {
    return runnableActions(report, selection).map(action => action.key);
}

export function plural(count, one, many) {
    return count + " " + (count === 1 ? one : many);
}

// Archives an apply would unpack (skipped ones are already in the library).
export function unpackableArchives(report) {
    return (report && report.archives || []).filter(archive => archive.status !== "skipped");
}

// The plan summary shown in the confirmation dialog. With a selection (a Set
// of action keys) it describes only the ticked actions.
export function planSummary(report, trashFolder, selection) {
    const actions = runnableActions(report, selection);
    const count = kind => actions.filter(action => action.kind === kind).length;
    const moved = actions.filter(action => action.kind === "trash")
        .reduce((total, action) => total + (action.sources || []).length, 0);
    const sum = kind => actions.filter(action => action.kind === kind).reduce((total, action) => total + (action.bytes || 0), 0);
    const bytesToWrite = selection ? sum("merge") : report?.summary?.bytes_to_write;
    const bytesTrimmed = selection ? sum("trim") : report?.summary?.bytes_trimmed;
    const archives = unpackableArchives(report).length;
    const all = report && report.actions || [];
    const blocked = all.filter(action => action.status === "blocked").length;
    const leftOut = selection ? all.filter(action => action.status === "planned" && !selection.has(action.key)).length : 0;
    const lines = [
        plural(count("merge"), "merge", "merges") + " into XCI (about " + formatBytes(bytesToWrite) + " to write)",
        plural(count("trim"), "trim", "trims") + " (" + formatBytes(bytesTrimmed) + " freed)",
        plural(moved, "file", "files") + " moved to " + (trashFolder || "_to_delete")
    ];
    if (archives) lines.unshift(plural(archives, "archive", "archives") + " unpacked first (their contents are planned during the run)");
    if (leftOut) lines.push(plural(leftOut, "action", "actions") + " left out (not ticked)");
    if (blocked) lines.push(plural(blocked, "blocked action", "blocked actions") + " will not run");
    const space = (report && report.space || []).filter(check => check.known && !check.ok);
    if (space.length) lines.push("Not enough free space in: " + space.map(check => check.dir).join(", "));
    return lines.join("\n");
}

// Whether an apply would do anything.
export function hasWork(report, selection) {
    return runnableActions(report, selection).length > 0 || unpackableArchives(report).length > 0;
}

// Unique trash folders the report moves files to.
export function trashFolders(report) {
    const dirs = new Set();
    for (const action of report && report.actions || []) {
        if (action.kind === "trash" && action.trash_dir) dirs.add(action.trash_dir);
    }
    for (const archive of report && report.archives || []) {
        if (archive.trashed_to) dirs.add(archive.trashed_to.replace(/[\\/][^\\/]*$/, ""));
    }
    return [...dirs];
}

// ---- Plan screen: one card per game ---------------------------------------

const TITLE_ID_RE = /\[?\b([0-9A-Fa-f]{16})\b\]?/;

function baseName(path) {
    return String(path || "").split(/[\\/]/).pop();
}

// "Hogwarts Legacy [0100...][v0][Base].xci" -> "Hogwarts Legacy"
export function gameNameFromFile(path) {
    const name = baseName(path).replace(/\.(nsp|nsz|xci|xcz)$/i, "").replace(/\s*\(\d+\)\s*$/, "");
    const cut = name.search(/\s*[\[(]/);
    return (cut > 0 ? name.slice(0, cut) : name).trim() || name;
}

export function titleIdFromFile(path) {
    const match = TITLE_ID_RE.exec(baseName(path));
    return match ? match[1].toUpperCase() : "";
}

// Base, update, DLC or an existing XCI, from the file name and title id.
export function sourceRole(path) {
    const name = baseName(path);
    if (/\.(xci|xcz)$/i.test(name)) return "xci";
    const id = titleIdFromFile(name);
    if (id.endsWith("800")) return "update";
    if (id && !id.endsWith("000")) return "dlc";
    return "base";
}

function roleSentence(action) {
    const roles = (action.sources || []).map(sourceRole);
    const count = role => roles.filter(item => item === role).length;
    const parts = [];
    if (count("base")) parts.push("base game");
    if (count("update")) parts.push(plural(count("update"), "update", "updates"));
    if (count("dlc")) parts.push(plural(count("dlc"), "DLC", "DLC"));
    if (count("xci")) {
        const extra = [];
        if (count("update")) extra.push(plural(count("update"), "update", "updates"));
        if (count("dlc")) extra.push(plural(count("dlc"), "DLC", "DLC"));
        return "Add " + (extra.join(" + ") || "the new files") + " to your existing XCI. It is written as a new XCI and the old one goes to the trash folder.";
    }
    return "Build a new XCI from " + parts.join(" + ").replace(/^base game/, "the base game") + ".";
}

const CARD_STATUS = Object.freeze({
    planned: {tone: "ready", label: "Ready"},
    done: {tone: "ready", label: "Done"},
    blocked: {tone: "bad", label: "Needs attention"},
    failed: {tone: "bad", label: "Failed"},
    skipped: {tone: "skip", label: "Skipped"}
});

function fileItem(path) {
    return {name: baseName(path), path};
}

// Skipped files with these codes are not games and never need your attention.
export function isIgnorableSkip(skipped) {
    return skipped.code !== "plan";
}

export function isIgnorableArchive(archive) {
    return archive.status === "skipped" && /no NSP\/XCI\/NSZ\/XCZ files inside|empty file|not a readable archive/i.test(archive.reason || "");
}

// "Blocked" games the planner could not build: base game missing, and so on.
function skippedGameCards(report) {
    const groups = new Map();
    for (const skipped of report.skipped || []) {
        if (skipped.code !== "plan") continue;
        const match = /cannot build an XCI for ([0-9a-f]{16})/i.exec(skipped.reason || "");
        const id = match ? match[1].toUpperCase() : titleIdFromFile(skipped.path);
        const group = groups.get(id) || {id, files: [], reason: skipped.reason};
        group.files.push(skipped);
        groups.set(id, group);
    }
    return [...groups.values()].map(group => {
        const roles = group.files.map(file => sourceRole(file.path));
        const found = [];
        if (roles.includes("update")) found.push(plural(roles.filter(role => role === "update").length, "update", "updates"));
        if (roles.includes("dlc")) found.push(plural(roles.filter(role => role === "dlc").length, "DLC", "DLC"));
        const missingBase = /base game NSP missing/i.test(group.reason || "");
        return {
            key: "skipped-" + group.id, id: 0, kind: "attention", tone: "bad", label: "Needs attention",
            title: gameNameFromFile(group.files[0].path), titleId: group.id,
            sentence: missingBase
                ? "Can't build yet: " + found.join(" and ") + " found, but no base game."
                : "Can't build this game yet.",
            message: group.reason + (missingBase ? ". If the base game is still inside an archive, extract archives first, then plan again. Nothing for this game is touched until then." : ""),
            created: [], trashed: [], details: group.files.map(file => file.path),
            canSelect: false, selected: false, size: ""
        };
    });
}

// Cards for merges (with the trash moves that wait for them) and trims, plus a
// separate list for the plain cleanup moves (files an XCI already covers).
export function gamesView(report, trashFolder, selection) {
    const actions = report && report.actions || [];
    const apply = report && report.mode === "apply";
    const byAfter = id => actions.filter(action => action.after === id);
    const used = new Set();
    const cards = [];
    for (const action of actions) {
        if (action.kind !== "merge" && action.kind !== "trim") continue;
        used.add(action.id);
        const state = CARD_STATUS[action.status] || {tone: "skip", label: action.status};
        const waiting = byAfter(action.id);
        waiting.forEach(item => used.add(item.id));
        const trashed = waiting.filter(item => item.kind === "trash").flatMap(item => item.sources || []);
        const source = (action.sources || [])[0] || action.output;
        const trim = action.kind === "trim";
        const changed = trim ? (action.sources || []) : (action.output ? [action.output] : []);
        cards.push({
            key: action.key, id: action.id, kind: action.kind, tone: state.tone, label: trim && state.label === "Ready" ? "Trim" : state.label,
            title: gameNameFromFile(source), titleId: titleIdFromFile(source),
            sentence: trim ? "Trim unused padding from the XCI and save " + formatBytes(action.bytes) + "." : roleSentence(action),
            message: [action.blocked_reason, action.error].filter(Boolean).join("; "),
            created: changed.map(path => Object.assign(fileItem(path), {size: trim ? "saves " + formatBytes(action.bytes) : (action.bytes ? "about " + formatBytes(action.bytes) : "")})),
            trashed: trashed.map(fileItem),
            details: [].concat((action.sources || []).map(path => "from " + path), action.output ? ["to   " + action.output] : []),
            canSelect: !apply && action.status === "planned",
            selected: !selection || selection.has(action.key),
            size: action.bytes ? formatBytes(action.bytes) : "",
            trashFolder: trashFolder || "_to_delete"
        });
    }
    const cleanup = actions.filter(action => action.kind === "trash" && !used.has(action.id)).flatMap(action =>
        (action.sources || []).map(path => ({
            key: action.key, name: baseName(path), path, reason: action.reason, status: action.status,
            canSelect: !apply && action.status === "planned", selected: !selection || selection.has(action.key)
        })));
    // Cards that need attention come first, then ready ones in plan order.
    const order = {bad: 0, skip: 2};
    const attention = skippedGameCards(report || {});
    cards.sort((a, b) => (order[a.tone] ?? 1) - (order[b.tone] ?? 1));
    return {cards: attention.concat(cards), cleanup};
}

// What the plan screen leaves out by default (not games, nothing to decide).
export function ignoredItems(report) {
    const skipped = (report && report.skipped || []).filter(isIgnorableSkip);
    const archives = (report && report.archives || []).filter(isIgnorableArchive);
    return {skipped, archives, count: skipped.length + archives.length};
}

// Warnings the user can act on; the "unpacked first" notice is a plain note.
export function splitWarnings(report) {
    const warnings = report && report.warnings || [];
    const notes = warnings.filter(text => /will be unpacked first/i.test(text));
    return {notes, problems: warnings.filter(text => !notes.includes(text))};
}

const EXTRACT_STATUS_LABELS = {planned: "would extract", done: "extracted", skipped: "skipped", failed: "failed", blocked: "blocked"};

// The extract phase's report as text for the results area. Null without a report.
export function extractSummary(report) {
    if (!report) return null;
    const summary = report.summary || {};
    const dry = Boolean(report.dry_run);
    const counts = {
        archives: summary.archives || 0, planned: summary.planned || 0, done: summary.done || 0,
        skipped: summary.skipped || 0, failed: summary.failed || 0, blocked: summary.blocked || 0,
        files: summary.files || 0, bytes: summary.bytes || 0
    };
    const parts = [plural(counts.archives, "archive", "archives"),
        dry ? counts.planned + " to extract" : counts.done + " extracted",
        counts.skipped + " skipped", counts.failed + " failed", counts.blocked + " blocked"];
    const headline = (dry ? "Extract archives (dry run, nothing written): " : "Extract archives (archives kept, only files added): ") +
        parts.join(", ") + " - " + plural(counts.files, "file", "files") + ", " + formatBytes(counts.bytes);
    const rows = (report.archives || []).map(archive => {
        const written = (archive.extracted || []).length;
        let note = archive.error || archive.reason || "";
        if (!note && archive.status === "done") note = plural(written, "file", "files") + " added" + (archive.dest ? " to " + archive.dest : "");
        if (!note && archive.status === "planned") note = plural((archive.files || []).length, "file", "files") + " would be added" + (archive.dest ? " to " + archive.dest : "");
        if ((archive.kept || []).length) note += (note ? "; " : "") + plural(archive.kept.length, "file", "files") + " already there";
        return {name: baseName(archive.path), path: archive.path, status: archive.status,
            statusLabel: EXTRACT_STATUS_LABELS[archive.status] || archive.status, note};
    });
    const space = (report.space || []).filter(check => check.known && !check.ok);
    return {
        headline, rows, counts, dryRun: dry,
        errors: report.errors || [], warnings: report.warnings || [],
        lowSpaceText: space.map(check => check.dir).join(", "),
        needsAttention: counts.failed + counts.blocked + (report.errors || []).length > 0
    };
}

// The extract phase stopped early because the person cancelled the run.
export function extractCancelled(report) {
    return (report && report.archives || []).some(archive => archive.status === "skipped" && /cancel/i.test(archive.reason || ""));
}

export const STATUS_CLASSES = Object.freeze({
    planned: "text-bg-primary", done: "text-bg-success", blocked: "text-bg-secondary",
    failed: "text-bg-danger", skipped: "text-bg-warning"
});

// Template data for the results view.
// extractReport is the report of a separate ExtractInbox call, shown when the
// run report carries none of its own.
export function resultsView(report, trashFolder, selection, extractReport) {
    if (!report) return null;
    const summary = report.summary || {};
    const view = {
        mode: report.mode,
        apply: report.mode === "apply",
        summary,
        headline: (report.mode === "apply" ? "Applied: " : "Plan (dry run, nothing changed): ") + [
            plural(summary.merges || 0, "merge", "merges"),
            plural(summary.trims || 0, "trim", "trims"),
            plural(summary.trashes || 0, "move to " + (trashFolder || "_to_delete"), "moves to " + (trashFolder || "_to_delete")),
            plural(summary.blocked || 0, "blocked", "blocked")
        ].join(", ") + (report.mode === "apply" ? ", " + (summary.done || 0) + " done, " + (summary.failed || 0) + " failed" : ""),
        selectable: report.mode !== "apply",
        selectedCount: (report.actions || []).filter(action => action.status === "planned" && (!selection || selection.has(action.key))).length,
        plannedCount: (report.actions || []).filter(action => action.status === "planned").length,
        actions: (report.actions || []).map(action => Object.assign({}, action, {
            canSelect: report.mode !== "apply" && action.status === "planned",
            selected: !selection || selection.has(action.key),
            statusClass: STATUS_CLASSES[action.status] || "text-bg-light",
            note: [action.blocked_reason, action.error].filter(Boolean).join("; "),
            size: action.bytes ? formatBytes(action.bytes) : ""
        })),
        archives: (report.archives || []).filter(archive => archive.status !== "skipped"),
        skipped: report.skipped || [],
        space: (report.space || []).map(check => Object.assign({}, check, {
            neededText: formatBytes(check.needed), freeText: check.known ? formatBytes(check.free) : "unknown"
        })),
        warnings: report.warnings || [],
        errors: report.errors || [],
        games: gamesView(report, trashFolder, selection),
        ignored: ignoredItems(report),
        warningSplit: splitWarnings(report),
        problemCount: 0,
        extract: extractSummary(report.extract || extractReport || null),
        trashFolders: trashFolders(report),
        peanuts: report.peanuts ? {
            mismatches: report.peanuts.version_mismatches || 0,
            missing: report.peanuts.not_in_library || 0
        } : null
    };
    // Things that need a decision: games that cannot be built, failed actions,
    // errors, warnings you can act on, not enough free space, Peanuts mismatches.
    const lowSpace = view.space.filter(check => check.known && !check.ok).length;
    view.problemCount = view.games.cards.filter(card => card.tone === "bad").length + view.errors.length +
        view.warningSplit.problems.length + lowSpace + (view.peanuts ? view.peanuts.mismatches : 0);
    view.readyCount = view.games.cards.filter(card => card.tone === "ready").length;
    view.cleanupCount = view.games.cleanup.length;
    return view;
}
