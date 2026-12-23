# Library pipeline (work in progress)

Goal: point the app at a folder and have it unpack archives, merge each game's NSPs (base, latest update, DLC) into one XCI, clean up duplicates, and trim XCIs.

Everything runs locally; no external tools and no network are needed for these steps.

## Stages
1. **Unpack**: `.zip`, `.rar` and `.7z` archives are scanned for `.nsp/.nsz/.xci/.xcz` (pure Go: `bodgit/sevenzip`, `nwaples/rardecode/v2`; no external tools, works offline). Entries are flattened to their file name (no path traversal), links are ignored, nothing is overwritten, each file is written as `.part` then renamed after the size (and the format's CRC) checks out. Password-protected archives (`archiveunpack.ErrEncrypted`) and `.7z.001` sets (`ErrMultiVolume`) are refused with a clear error. Multi-volume RAR sets (`name.part1.rar` + `name.part2.rar`..., or `name.rar` + `name.r00`...) are read as one archive when every volume is in the same folder (the reader may open sibling files by plain name only); a missing volume gives `ErrMultiVolume` ("a volume is missing or misnamed") and nothing is written. Sanity limits: `MaxEntrySize` (256 GiB per file), `MaxEntries` (200000). See "Archive fixtures" below.
2. **Plan** (`pipeline.Make`): pure function over scanned files. Never touches the disk, so it doubles as the dry run.
3. **Execute** (`pipeline.Execute`): runs the plan in order. Files that cleanup removes are **moved** to a trash folder (`_to_delete`), with a unique name if one already exists. Source NSPs of a merge are only trashed after that merge succeeds.

## Planning rules
- Games are grouped by base title ID (update `...800` and DLC grouping match `db`/`process`).
- An NSP is *covered* when an XCI holds every title it contains at an equal or higher version. If the XCI's update is older than the NSP's, the NSP is **kept**.
- Of exact duplicates, the lexicographically first path is kept. Older updates are trashed once a newer one exists.
- A merge needs a base NSP; groups without one are reported, not guessed. Per title ID the highest version is used.
- If the game is already an XCI (the first XCI by path holding its base), NSPs it does not cover (a DLC the XCI lacks, or an update newer than the XCI's) are **added to it**: one merge per XCI with sources `[existing XCI, newest NSP per title ID...]` writes a **new** XCI, then the old XCI and the added NSPs are trashed (both `After` that merge). The old XCI is not trimmed in that run (it is going to the trash). NSPs the XCI already covers are trashed by cleanup as before (or left alone with cleanup off); they are never merge sources. Examples: XCI(base+update) + DLC NSP -> merge `[game.xci, dlc.nsp]` -> `game (2).xci`, then trash `game.xci` and `dlc.nsp`; XCI(base+v1) + v2 update NSP -> merge `[game.xci, v2.nsp]`, the builder leaves the v1 update out (see Builder). A multi-game XCI gets one merge with the additions of all its games. An `.xcz` is not extended (its NSPs are kept, reason says to decompress it).
- Merge outputs never reuse a name: an output that equals a scanned file or another planned output (case-insensitive) gets a ` (2)`, ` (3)`, ... suffix (an existing ` (N)` suffix is replaced, so repeated runs give `game (2).xci`, `game (3).xci`, not `game (2) (2).xci`). With the default `{BASE_NAME}` template an extended XCI is therefore `<old name> (2).xci`; rename it by hand afterwards if wanted. Preflight still blocks an output that exists on disk but was not scanned.
- Files spanning several games, with no readable metadata, or with an invalid title ID are skipped with a reason.
- Untrimmed XCIs get a trim action.

## Trimming
`xcitool.Inspect` reads the card header (`HEAD` at 0x100, optional 0x1000 key-area prefix) and root HFS0. The trimmed size is the larger of `ValidDataEndAddress` (offset 0x118, 0x200-byte pages) and the real end of the partitions, rounded up to 0x200. Trim only runs if every byte removed is `0xFF`.

## Builder (NSP -> XCI), `backend/xcibuild`
`xcibuild.Builder{Keys: ...}` implements `pipeline.Builder`. Keys come from any `KeyProvider`: `xcibuild.LoadKeys("prod.keys")`, or `xcibuild.HexKeys{Source: keys}` around the app's existing `settings.SwitchKeys()` store. Needed: `header_key`, and for title-key NCAs `titlekek_XX` and `key_area_key_application_XX` for the NCA's master key revision.

What it does (`Prepare` plans everything in memory from headers only, `WriteTo` streams):
- Sources are NSPs or plain `.xci` files (`.xcz` and `.nsz` are refused by extension: decompress first). An XCI is read with `xcitool.Inspect` (card header, optional 0x1000 key-area prefix, trimmed or untrimmed) and its root HFS0 -> `secure` partition; its NCAs are passed through byte for byte (offsets point into the XCI; `.tik` files there are used like an NSP's). This is how the planner extends an existing XCI with a DLC or a newer update.
- Superseded versions: every `.cnmt.nca` is decrypted (section 0, AES-CTR with `key_area_key_<application|ocean|system>_<rev>` and key-area slot 2, after any title-key conversion; same rules as the app's own `switchfs` reader) and its CNMT parsed (title ID, version, content NCA IDs). When two versions of the same title ID are supplied, the older content meta NCA and the NCAs only it references are left out (listed in `Image.Skipped` as `superseded: title ... vX replaced by vY`); base and DLC NCAs stay. If any content meta cannot be read (missing key, unexpected layout), nothing is dropped, both versions stay, and `Image.Warnings` says why (`Builder.Warn` receives them; `slm-xci` prints them).
- Reads every source NSP's PFS0 (or XCI secure partition). Keeps only `.nca` files; skips `.tik`, `.cert`, `.cnmt.xml`, icons and other files (listed in `Image.Skipped`). `.ncz` (NSZ) is refused: decompress first. Identical NCAs that appear in two sources are written once (also when one is the converted copy of the other's title-key NCA, e.g. an XCI we built plus its original NSP: compared on the decrypted header without the fields conversion changes); same name with different content is an error. At least one `.cnmt.nca` is required.
- NCAs without a rights ID are copied byte for byte. NCAs with a rights ID get standard crypto: the common ticket's title key is decrypted with `titlekek_<rev>`, re-encrypted with `key_area_key_application_<rev>` into key-area slot 2, the key-area index is set to 0 and the rights ID cleared. Only header sectors 0-1 (bytes 0x000-0x400) are rewritten; the content key does not change, so section data is copied unchanged. Personalized tickets are refused.
- Option `GameCardDistribution` (off by default) also sets DistributionType=GameCard in every NCA (then every NCA header changes).
- Writes: card header at 0x0, zeros, cert area 0x7000-0xF000 as 0xFF, root HFS0 at 0xF000 with `update` (empty), `normal` (empty), `secure` (all NCAs, in source order: base, update, DLC). HFS0 headers padded to 0x200, files 0x200-aligned, hashed region 0x200 per NCA and the full sub-header per partition, root header hash in the card header. The file is already trimmed (no 0xFF tail); `xcitool.Inspect` accepts it.
- Refuses to overwrite `output`, removes its own partial output on failure, and re-checks each source NCA's header hash while writing (a source that changed after planning is an error).

Limits / not verified (see `docs/xci-builder-research.md`):
- Card-header RSA signature is zeros and `CardHeaderEncryptedData` (0x190) is zeros (needs the private XCI header key); PackageId 0, KekIndex 0, InitialDataHash is the hash of an all-zero InitialData. ROM size code is the smallest nominal card size (1/2/4/8/16/32 GiB) that holds the image.
- Converted NCAs no longer match their fixed-key RSA header signature, their content ID (file name = hash prefix), or the hash recorded in the CNMT. Consoles need signature patches; installers that verify NCA hashes will flag converted NCAs.
- Everything is tested only with synthetic random keys and fake NCAs/NSPs/XCIs (the XCI-source tests build an XCI with the builder, then extend it, also with a 0x1000 prefix and 0xFF padding). Real files, real keys, emulators and console loading are untested. In particular the content-meta reading (counter = LE u64 at FS header 0x140, PFS0 offset from the hash info) follows `switchfs` and hactool but was not run on a real update NCA.

## Scan adapter and runner, `backend/library`
`library.Run(ctx, Options, Deps) (*Report, error)` drives the whole pipeline for both the console and (later) the GUI:

1. **Unpack** (if `Options.Unpack`): finds archives (first volumes only) in the scan folders, skipping trash folders. Plan mode only lists them (their contents are not in that plan; a warning says so). Apply mode unpacks each into its own folder; with cleanup on, a fully unpacked archive is moved to the trash folder; for a multi-volume RAR set every volume moves together (the extra volumes are listed in `trashed_volumes` and in the run's undo file). Before extracting, each archive's file list (names and sizes, headers only; `archiveunpack.List`) is compared with the NSP/XCI files already under the scan folders (`indexSwitchFiles`, trash folders excluded). If every Switch file in the archive already exists under the same name and size, the archive is **skipped** (status `skipped`, a `reason` in the report, in plan mode too), left where it is and not trashed. Archives that cannot be listed (encrypted, multi-volume, unreadable) are handled by the normal unpack path. This is a cheap name+size check, not a content check: a renamed copy, or a game that only exists inside another XCI, is not recognised and the archive is unpacked as usual (cleanup then deals with the extracted duplicates).
2. **Scan**: `Deps.Scanner` (the app uses `library.DBScanner`, a fresh `db.LocalSwitchDBManager` scan that ignores the cached snapshot) gives a `ScanInput`; `library.Adapt` turns it into `[]pipeline.File`:
   - every base/update/DLC record becomes a content of its physical file, so multi-content XCIs/NSPs come out as one file with several contents;
   - every recognised file gets its own full contents from `db.LocalSwitchFilesDB.FileContents` (set by each fresh scan, never persisted), including files the scan only kept in `Skipped` as duplicates or older copies. The scan's `TitlesMap` keeps one file per title/version, so without this an untagged `update.nsp` that duplicates the update inside an XCI lost its contents and the plan merged `base.nsp` into a second XCI (Andrew's Graze Counter run, 2026-12-06);
   - only when a file has no recorded contents (a cached snapshot) do duplicates/older copies fall back to the `[titleid][vNNN]` tags in the file name (listed in `FromFileName`); without tags they are reported ("contents were not recorded ... rescan") and left alone;
   - all other scan diagnostics (unsupported, unrecognised, malformed) are kept as `skipped` entries with the scan's reason; split files (`.00`) are skipped; archives and `.part` files are left to their own stages;
   - files inside trash folders are ignored (counted as `excluded_in_trash`);
   - `.xci` files are inspected with `xcitool.Inspect` for trim savings; an unreadable header is a warning, the file is still used.
   It also builds the Peanuts game list: per base title ID, `Version` = highest base/update version found in NSPs or XCIs, `HasBase`, name from the scan/catalog/overrides.
3. **Plan**: `pipeline.Make`. Merged XCIs go beside the base NSP or into `output_folder`, named by `output_name_template`.
4. **Preflight** (both modes; nothing is changed, except that apply mode probes each output folder with a temporary file it removes again). An action is `blocked` (and never runs) when: no keys/builder; an NSZ or XCZ source; a source no longer exists; the output or `<output>.part` already exists; two merges would write the same file; the output folder is missing or not a folder (or not writable, apply mode); the estimated size (sum of the sources; an existing-XCI source counts without its trimmable padding when the trim stage inspected it) plus 64 MiB does not fit the free space of the output volume; the trash folder is a file or is on another drive than the file to move. Actions that depend on a blocked action are blocked too.
5. **Execute** (apply mode only): actions run one at a time through `pipeline.Execute`; a failed merge skips its source moves. Every removal is a move into the trash folder (default `_to_delete` inside the scan folder holding the file); nothing is deleted. Cancelling the context skips the remaining actions.
6. **Rescan** (apply mode): the report's file counts, skipped list and Peanuts flags reflect the disk after the run.

The `Report` (see `backend/library/report.go`) is JSON with stable snake_case fields: `mode`, `started_at`, `finished_at`, `folders`, `options`, `archives`, `actions` (`id`, `kind`, `sources`, `output`, `after`, `reason`, `status` = planned/blocked/done/failed/skipped, `blocked_reason`, `error`, `trash_dir`, `moved`, `bytes`), `skipped` (`path`, `reason`, `code`, `stage`), `space`, `peanuts` (`source`, `app_version`, `flags`, `version_mismatches`, `not_in_library`, `note`), `summary`, `warnings`, `errors`.

## Console
The pipeline runs instead of the normal console flow when `--plan`, `--apply` or `--peanuts-flags` is given (with `-m console`). It needs no network (the catalog download is skipped) unless `peanuts_refresh` is on.

```text
slm -m console --plan                      dry run with the settings' stages (default)
slm -m console --apply                     run it; removed files go to _to_delete
slm -m console --plan --merge=false --trim=false
slm -m console --apply --keys "F:\keys\prod.keys" --output-name "{TITLE_NAME} [{TITLE_ID}][v{VERSION}]"
slm -m console --peanuts-flags             scan + Peanuts Native check only
slm -m console --plan --report-json report.json   (or - for stdout)
```

Other flags: `--unpack`, `--cleanup`, `--output-folder`, `--trash-folder`, `--peanuts-refresh`, plus the existing `-f` (library folder) and `-r`. Settings: `library_pipeline` in [settings.md](settings.md).

## GUI
The **Library pipeline** tab (shortcut Ctrl/Cmd+8) runs the same `library.Run` through these Wails bindings on `backend/app.App` (`backend/app/pipeline.go`):

| Binding | Does |
|---|---|
| `PlanLibraryPipeline(options LibraryPipelineRunOptions) (LibraryPipelineResult, error)` | Dry run: scan, plan, preflight. Nothing on disk changes. |
| `ApplyLibraryPipeline(options LibraryPipelineRunOptions) (LibraryPipelineResult, error)` | Runs the plan, then rescans. Removals are moves to the trash folder. |
| `CancelLibraryPipeline() bool` | Stops the running plan/apply before its next action (a merge already writing finishes). `false` when nothing runs. |
| `ConfirmLibraryPipeline(summary string) (bool, error)` | Native Apply/Cancel dialog (default Cancel) showing the plan summary and the move-only rule. |
| `GetPeanutsFlags() (*library.PeanutsReport, error)` | Peanuts cross-check of the current library scan, without running the pipeline; `null` when `peanuts_check` is off. |

`LibraryPipelineRunOptions` is `{unpack, merge, cleanup, trim, keys_path, output_folder}`: the tab's per-run choices, pre-filled from `library_pipeline`. `LibraryPipelineResult` is `{report, library}`: the report above and the library view rebuilt from the run's own scan. Only one run can go at a time (a second call fails with "a library pipeline run is already in progress"); a run holds the GUI state lock, sends `updateProgress` events (stage label + message) and replaces `App.state.localDB` with `DBScanner.Last`, because that scan replaced the stored snapshot. Keys: like the console, when the usual discovery found no `header_key` and a keys path is set (tab field, else `library_pipeline.keys_path`), those keys are loaded with `settings.InitSwitchKeysFromPath` and made active, so untagged NSP/XCI files can be read; missing keys and blocked merges are explained in the report's first warnings. The Peanuts list is loaded once per session per refresh/URL setting (a fallback load is retried next time).

Flow in the tab: **Plan (dry run)** shows the results: headline counts, errors, warnings, a **Show** button per trash folder (`ShowInFolder`), the actions table (id, kind, sources, output or trash folder, status badge, reason and blocked reason or error), free space per output folder, archives and a collapsible skipped-files list. **Apply…** always plans first, then asks for confirmation with that plan's summary (merges and bytes to write, trims, files moved to the trash folder, blocked actions, space problems); an empty plan just says there is nothing to apply. While a run goes, the progress panel shows a **Cancel library pipeline** button.

Library tab: after every scan (startup, rescan, pipeline run, settings save) the frontend calls `GetPeanutsFlags`. It shows a status line `Peanuts list: <built-in snapshot|cached copy|downloaded>, <app_version>`, a **Peanuts mismatch (N)** filter switch, a badge beside the title of each game with a `version-mismatch` flag (`Peanuts: update` for older, `too new`, `version` for in-between; the tooltip gives your version and the supported versions), and a collapsible **Supported by Peanuts but not in library** list. Games not on the list and games with a supported version get no badge. A **Supported in Peanuts (N)** switch shows only the library games that are on the list (any version; `supported_in_library` in the Peanuts report) and combines with the mismatch switch. With `peanuts_refresh` off (default) this needs no network.

Tests: `backend/app/pipeline_test.go` (run guard and cancel, options, keys fallback, Peanuts list cache, and plan/apply/flags on a real local DB with synthetic name-tagged NSPs), `backend/app/pipeline_fixture_test.go` (checks `frontend_tests/ui/pipeline_fixtures.json`; regenerate with `SLM_UPDATE_UI_FIXTURES=1 go test ./backend/app -run '^TestPipelineFrontendFixtureContracts$'`), `frontend_tests/library_pipeline.test.mjs` (helpers and templates) and `frontend_tests/ui/pipeline.spec.mjs` (headless UI, light/dark at 1280 and 800 px).

## Peanuts Native cross-check
`peanuts.LoadList(ctx, refresh, FetchOptions)` gives the list: with refresh off (default) the snapshot built into the binary; with refresh on, `peanuts.FetchList` downloads `peanuts_url` (15 s timeout, 8 MiB cap, validated), caches it as `peanuts-games.json` in the data folder, and on any failure falls back to that cache, then to the snapshot (the reason is in `peanuts.note`). Flags: `version-mismatch` (library version not among the supported builds; direction older/newer/different) and `not-in-library` (supported game with nothing in the library; on by default).

## Not done yet
Real-file verification of the builder, rar/7z checks on real archives, and a native (Windows) run of the GUI tab; the GUI was only tested headless with a simulated Go bridge. See `RESUME.md`.

## Archive fixtures
`backend/archiveunpack/testdata/*.7z` were made with py7zr (`pip install py7zr`): `basic.7z` (Game/base.nsp, sub/upd.XCI, readme.txt, x/y/z.NSZ empty), `enc.7z` (content password `pw`), `encheader.7z` (header encrypted too). There is no offline RAR writer, so the tests build stored (uncompressed) RAR 2.9 and RAR 5 archives byte by byte (`rar4`/`rar5` in `rar_test.go`). Compressed RAR (LZ/PPMd) decoding is the library's own and is not covered by our tests; try a real `.rar` on a copy.

## Library tab filters and columns
Above the Library table: a **Genre** dropdown (distinct catalog genres of the library), **Released from / to** date pickers (inclusive; games with no catalog release date never pass a date bound) and **Clear genre and date**. They combine with the Peanuts switches (`frontend/library_filters.js`, unit tested in `frontend_tests/library_filters.test.mjs`). The **Columns** button opens a panel to show/hide columns (Genres, Release date, Publisher, Languages, ... are hidden by default) and move them left/right; the same layout is saved per table as with column dragging and the header right-click menu. **Reset columns** restores the defaults.

## Choosing what to run (per-action selection)
Plan lists every action; Apply can run only some of them.
- **GUI:** after Plan, each runnable action has a checkbox (all ticked), plus **Tick all** / **Untick all**. A merge and the moves that wait for it go together: unticking a merge unticks its moves, ticking a move ticks its merge, ticking a merge ticks its moves; a move can be unticked on its own (the merge then keeps the sources in place). **Apply** plans again, keeps only the actions that are still in the new plan *and* were ticked (an action that was not in the earlier plan stays unticked), asks for confirmation with a summary of just those actions ("N actions left out"), and runs them. Archives are not selectable: they are unpacked first when "Unpack archives" is on.
- **Console:** `--only "<text>"` (with `--plan` or `--apply`) keeps the actions whose sources or output mention the text (a game name, folder, or a 16-digit title ID, which also matches its update and DLC IDs), together with the merge they wait for and the moves that wait for a selected merge. Other actions are reported as `skipped` with the reason "not selected" in a plan too, so the dry run shows exactly what a selected apply would do. Example: `slm -m console --plan --only "Kirby and the Forgotten Land"`.
- **Report/JSON:** every action has a stable `key` (`kind|output|sources...`); `LibraryPipelineRunOptions.selected_actions` (null = all, `[]` = none) and `library.Options.Selected` / `Options.Only` carry the choice. Deselected actions are not preflight-checked and do not count toward the free-space check.

## Run logs and undo

Every apply run (console `--apply` or the GUI Apply button) writes a log set to
`pipeline-logs/` inside the application's data folder (the folder that holds
`settings.json`), even when the run fails before it has a report:

- `apply-<date>-<time>.log`: the full text report and any run error.
- `apply-<date>-<time>.json`: the same report as `--report-json`.
- `apply-<date>-<time>.undo.tsv`: one `trashed path<TAB>original path` line per
  file moved to the trash folder, so anything can be put back.

Plans change nothing and are not logged. The console prints `Run log saved:
<path>`; the GUI adds the path to the run's warnings.



## Command-line helper (scripts/slm.ps1)

`scripts\slm.ps1 plan|extract|apply <folder> [-Only "Game"] [-Keys path]` (or run it with no arguments, or use the "SLM Library CLI" desktop shortcut from make-shortcuts.ps1). `plan` and `apply` first list any .zip/.rar/.7z archives and ask whether to extract them before planning (extract = `--apply --only <text nothing matches>`: the unpack stage runs, archives go to `_to_delete`, every merge/trash/trim action is skipped as not selected). Output is saved under `src\build\bin\console-output`. Close the GUI first (database lock). Syntax check: `[void][System.Management.Automation.Language.Parser]::ParseFile("<path>\slm.ps1",[ref]$null,[ref]$e)`.

## Archives that are already in the library

An archive whose Switch files are already in the library (same name and size) is not unpacked. With cleanup on, the plan says "will be moved to the trash folder" and the apply moves it (all volumes of a set) to `_to_delete`, like an unpacked archive, so it cannot come back as new work after its NSPs are merged away. Nothing is remembered between runs: an archive that returns is judged against the library as it is then, so a lost XCI can be rebuilt from it.

## Files that are not archives, and XCIs with cut padding

- **Not archives:** a 0-byte "archive" and one whose listing fails with a wrong-signature error (for example macOS `._name.zip` stubs) are skipped in the plan with the reason, not planned for unpacking. Other listing errors (encrypted, multi-volume, damaged) still go to the unpack stage as before.
- **XCIs with cut padding:** some dump tools cut a few bytes (512 to 1,536 seen) off the end, so the declared secure-partition size runs past the file. If every file inside the XCI still lies within the file, the XCI is accepted (it counts as already trimmed). If any inner file is cut, it is still reported as truncated and refused as a merge source.

## Plan screen (cards, ignored items)

The Library pipeline tab shows a plan as one card per game instead of one table row per action. This is a layout change only; the plan data (report JSON) is unchanged. The code is in `src/frontend/library_pipeline.js` (`gamesView`, `ignoredItems`, `splitWarnings`, `resultsView`), the template `pipelineResultsTemplate` in `src/frontend/index.html`, and the `.pipeline-card*` styles in `app.css`.

- **Pills:** ready, needs attention, to clear, ignored.
- **Card per game:** a merge plus the trash moves that wait for it (`after`), or a trim. Status stripe and badge (Ready / Trim / Needs attention / Done / Failed), a plain sentence from the file roles (base game, update, DLC, existing XCI; role comes from the title id: ...000 base, ...800 update, otherwise DLC), what will be created, what goes to the trash folder, and the file paths under "Technical details". Unticking a merge still unticks its trash moves (`toggleSelection`).
- **Needs attention:** skipped files with code `plan` (for example "base game NSP missing") become a card for that game, listed first, with no tick box. Failed or blocked actions show their reason on the card.
- **Cleanup:** trash actions that do not wait for a merge (files an XCI already covers) are listed separately; collapsed when there are 8 or more.
- **Ignored by default** (behind "Show ignored items"): skipped files that are not planner decisions (unsupported types, `._` files that fail to read, other scan codes), archives with no Switch files inside (and empty or unreadable ones), and the Peanuts "supported games not in your library" count. Only Peanuts version mismatches are still mentioned.
- **Warnings:** the "N archives will be unpacked first" notice is a plain note; other warnings stay in the warning box.
- Tests: `frontend_tests/library_pipeline.test.mjs` (card, cleanup, noise tests) and `frontend_tests/ui/pipeline.spec.mjs` (Playwright; needs Node 24, not run in the sandbox).

## Inbox mode (drop everything in one folder)

Goal: put dumps, updates, DLC and archives in one inbox folder and end up with an updated XCI library. Settings `library_pipeline.inbox_folder` and `library_pipeline.library_folder` (see settings.md); console `--inbox [dir]`, `--library-folder <dir>`, `--extract`.

1. **Extract phase** (`library.Extract`): each archive (.zip/.rar/.7z, first volume of a set) in the inbox has its Switch files extracted beside the archive; the archive is kept. Each archive is extracted into a hidden `.slm-extract-*` folder first and its files are moved into place only when the whole archive succeeded (otherwise everything is rolled back). Idempotent: an archive whose files already exist with the same name and size is skipped. A same-name file of a different size makes that archive fail; nothing is overwritten. Free space is checked per archive (file sizes + 64 MiB). Cancel works between archives.
2. **Plan/apply** (`Options.Inbox`): scans [library folder, inbox]. Updates/DLC for a game that already has an XCI in the library extend that XCI (new `(2)` XCI in the library folder, old XCI and NSPs to the trash folder). Merged XCIs go to the library folder unless `--output-folder` is given. Extracted archives are "covered" and moved to the trash folder on apply (all volumes of a multi-volume RAR together).
3. Plan mode moves and deletes nothing. The extract phase is the only step that writes in a plan run, and it only adds files. Console: `--inbox --extract` (extract, then plan), `--inbox --apply` (extract, merge, trash sources and archives).
4. **Plan-time blocks:** a merge whose NSP source is truncated (PFS0 header ends past the file size) or that needs a key generation newer than `prod.keys` covers is shown as blocked with the reason, instead of failing at apply (`library/nspcheck.go`, `xcibuild/required.go`).
5. App bindings: `ExtractInbox(ExtractInboxOptions)`; `LibraryPipelineRunOptions` has `inbox_run`, `inbox_folder`, `library_folder`, `extract`. Design details: `patches/core-notes.md`.

## Inbox helper (scripts/inbox.ps1) and GUI

`scripts\inbox.ps1 [-Keys path]` (or the "SLM Inbox to XCI" desktop shortcut from make-shortcuts.ps1) uses the Inbox folder and Library XCI folder saved in Settings > Library pipeline: plans the inbox, asks whether to extract archives (kept) and plan again, then asks before applying. Output goes to `src\build\bin\console-output`. Close the GUI first. In the GUI the same flow is the "Inbox" section of the Library pipeline tab: Extract archives, Plan inbox (dry run), Process inbox… (extract, plan, confirm, apply). Note: the confirm text may call archives that were extracted and are only being moved to the trash "unpacked first"; wording still to tidy.
