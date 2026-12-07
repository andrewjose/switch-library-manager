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
    peanuts_url: "https://raw.githubusercontent.com/igawa6/peanuts-native/main/peanuts/games.json"
});

export function pipelineSettings(settings) {
    return Object.assign({}, PIPELINE_DEFAULTS, settings && settings.library_pipeline);
}

// The per-run choices the tab starts with.
export function defaultRunOptions(settings) {
    const p = pipelineSettings(settings);
    return {unpack: p.unpack, merge: p.merge, cleanup: p.cleanup, trim: p.trim,
        keys_path: p.keys_path, output_folder: p.output_folder};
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

export const STATUS_CLASSES = Object.freeze({
    planned: "text-bg-primary", done: "text-bg-success", blocked: "text-bg-secondary",
    failed: "text-bg-danger", skipped: "text-bg-warning"
});

// Template data for the results view.
export function resultsView(report, trashFolder, selection) {
    if (!report) return null;
    const summary = report.summary || {};
    return {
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
        archives: report.archives || [],
        skipped: report.skipped || [],
        space: (report.space || []).map(check => Object.assign({}, check, {
            neededText: formatBytes(check.needed), freeText: check.known ? formatBytes(check.free) : "unknown"
        })),
        warnings: report.warnings || [],
        errors: report.errors || [],
        trashFolders: trashFolders(report),
        peanuts: report.peanuts ? {
            mismatches: report.peanuts.version_mismatches || 0,
            missing: report.peanuts.not_in_library || 0
        } : null
    };
}
