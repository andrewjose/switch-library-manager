# Switch Library Manager fork (library pipeline) - RESUME
_Last updated 2026-12-06 18:25 PT by Claude chat (reviewed builder)._

## STATE
- Version / status: Active, early. Branch `feature/library-pipeline`: pushed including the XCI builder (reviewed 2026-12-06 18:25). No release, no exe yet.
- Waiting on Andrew: (1) run `go test ./backend/xcibuild/...` on Windows (the three older packages already passed on Go 1.27.4); (2) later, a real-file check on COPIES (queue item 5). Optional: full `npm test`.
- In progress (exact step): none running. Last finished step: native NSP -> XCI builder `src/backend/xcibuild` written and tested with synthetic fixtures only (scratch module, Go 1.24). NOTHING was tested with real keys, real NSPs, an emulator or a console.
- Queue:
  1. Real-module compile of xcibuild: older packages passed `go test` on Go 1.27.4 Windows (Andrew, 18:09); xcibuild not yet run there. Full `npm test` still optional.
  2. Scan adapter: `db.LocalSwitchFilesDB` -> `pipeline.File` (keep `Skipped` diagnostics).
  3. Console mode: `--plan` (default dry run) / `--apply`; stages unpack -> rescan -> plan -> execute -> rescan; preflight all destinations first (`src/backend/process/AGENTS.md`).
  4. Settings section for the pipeline (+ docs/settings.md).
  5. Builder real-file check (code done): on COPIES of a real base+update+DLC set, build with `xcibuild.Builder{Keys: xcibuild.HexKeys{Source: keys}}`, then (a) open the XCI in the app's own scan (`switchfs.ReadXciMetadata`) and hactool/nstool, (b) boot it in an emulator (Ryujinx-style), (c) optionally a sigpatched console. Check title-key games especially. Decide the open questions in docs/library-pipeline.md (GameCardDistribution, file order, ROM size code).
  6. rar/7z unpack (pure-Go libs, needs `go get` + go.sum).
  7. GUI tab (Wails bindings, `wails generate module`).
  8. Desktop shortcut: add the built exe to `E:\Projects\_tools\Desktop Shortcuts\make-shortcuts.ps1` and re-run it (tooling standard). Nothing to add until an exe exists.
- Known failures / dead ends: see KNOWN ISSUES.

## HOW TO RESUME
1. Paths: `E:\Projects\Switch Library Manager\` = `/mnt/e/Projects/Switch Library Manager/` (notes only). Repo: https://github.com/andrewjose/switch-library-manager (fork of trembon/switch-library-manager). Branch `feature/library-pipeline`, remote `origin`. Design doc in the repo: `docs/library-pipeline.md`.
2. Setup (one time): install Go 1.27 (the module requires `go 1.27.0`) and Node 24; `git clone https://github.com/andrewjose/switch-library-manager`; `git checkout feature/library-pipeline`.
3. Build / test (UNTESTED on the real module; run these first):
   - `cd src` then `npm ci` then `npm test` (gofmt, go vet, go test ./..., crypto package, JS and UI tests).
   - Focused: `go test -race ./backend/xcitool/... ./backend/archiveunpack/... ./backend/pipeline/...` (on Linux with WebKitGTK 4.1 add `GOFLAGS=-tags=webkit2_41`).
   - These ran OK in a scratch module (Go 1.24, stdlib only, `go vet` + `go test -race -cover`): xcitool 82.6%, archiveunpack 78.3%, pipeline 93.7%, xcibuild 92.7%. All synthetic fixtures; no real keys or games.
   - Scratch-module recipe (cloud, no module downloads): `S=$(mktemp -d /tmp/slmcheck.XXXXXX); mkdir -p $S/backend/switchfs; cp -r src/backend/{xcitool,pipeline,xcibuild,archiveunpack} $S/backend/; cp -r src/backend/switchfs/_crypto $S/backend/switchfs/; printf 'module github.com/trembon/switch-library-manager\n\ngo 1.24\n' > $S/go.mod; cd $S; GOTOOLCHAIN=local go vet ./... && GOTOOLCHAIN=local go test -race -cover ./...`
4. Deliver / release: nothing yet. Releases come from the upstream-style GitHub workflow (`.github/workflows`); do not release before the builder works and was checked on COPIES of real files.
5. Builder: implemented in `src/backend/xcibuild` (see docs/library-pipeline.md "Builder" and docs/xci-builder-research.md). Original notes: HFS0 writer (root with `update`, `normal`, `secure`), 0x200 card header (`HEAD` at 0x100, ROM size code, ValidDataEndAddress at 0x118 in 0x200 pages, partition header hash at 0x140). Rights-ID NCAs: parse `.tik`, decrypt title key (needs `titlekek_XX`; current key loader only reads header_key and key_area_key_application_XX), re-encrypt the key area and clear the rights ID. NCA header is AES-XTS, key area AES-ECB. Verify against NSC_Builder/hacbuild source. Validate by round trip with `switchfs.ReadXciMetadata`, then an emulator on a copy.

## RULES AND DECISIONS
- Andrew 2026-12-06: build engine = native Go, offline, no external tools. "Unpack" = archives (.zip/.rar/.7z holding NSP/XCI) only. Removals MOVE to `_to_delete`, never hard delete; always show a dry-run plan first.
- Never test merge/cleanup/trim on the real library (`F:\Switch stuff`); temp dirs and synthetic files only. Trim refuses unless the removed tail is all 0xFF.
- Repo rules: `AGENTS.md` at repo root and in `src/`, `src/backend/`. Keep package boundaries; low-level packages stay stdlib-only; no hand-edits to generated files.
- Collection rules the cleanup follows (rom-collection-sort): NSPs already covered by an XCI at the same or higher update go to `_to_delete`; if the XCI's update is older the NSPs stay.
- Tracker rule: update `E:\Projects\_PROJECT-TRACKER.md` + online sheet before any handoff.

## PROGRESS LOG
- 2026-12-06 18:30: `go test ./backend/xcibuild/...` ok on Go 1.27.4 Windows (Andrew, 32 s). Added `src/cmd/slm-xci` (manual real-file check: `-plan` / `-out`). Test copies: `E:\Projects\Switch Library Manager\testdata\graze-counter\{base,update}.nsp` (Graze Counter GM base + 1.0.2 update, copies; originals untouched in F:\Switch stuff\NSP\todo). Keys are read in place from `F:\Switch stuff\Tools & Utilities\bin\prod.keys` (never copied into the repo or testdata).
- 2026-12-06 18:25: reviewed the builder agent's work: re-ran gofmt/vet/`go test -race -cover` in the scratch module, all pass (xcibuild 92.7%); fixed commit trailers; pushed.
- 2026-12-06 18:09: Andrew cloned the branch to E:\Projects\Switch Library Manager\repo and ran `go test ./backend/xcitool/... ./backend/archiveunpack/... ./backend/pipeline/...` with Go 1.27.4 (Windows): all ok. Git, Go, Node installed via winget.
- 2026-12-06 (builder session): tests done: synthetic round trip (xcitool.Inspect/ReadHfs0, all HFS0 + card hashes, byte-identical copies, converted NCAs decrypt via key area), title-key inverse, malformed/truncated input, no overwrite, pipeline.Execute integration; xcibuild 92.7% coverage (commit 3e304dd). Docs updated.
- 2026-12-06 (builder session): xcibuild code written: HFS0 writer, card header, NCA title-key conversion, Builder (commit 952bc4b).
- 2026-12-06 (builder session): research done, docs/xci-builder-research.md (hacbuild MIT + hactool ISC as references, NSC_Builder/NUT rejected as GPL-derived; implementation from SwitchBrew spec).
- 2026-12-06 18:08: online sheet row added (Projects row 54, revision 257); E:\Projects access granted by Andrew; device shell checked: no Go, Go hosts blocked.
- 2026-12-06 18:05: local tracker row + Change log line added (backup: _PROJECT-TRACKER.backup-2026-12-06-slm.md); RESUME.md and AGENTS.md written to E:\Projects\Switch Library Manager\.
- 2026-12-06 17:57: branch pushed (cfc7d99): xcitool, archiveunpack, pipeline (plan + execute), docs/library-pipeline.md.
- 2026-12-06 17:45: decisions from Andrew (native Go; archives; move to `_to_delete`).

## KNOWN ISSUES / DEAD ENDS
- Cloud workspace cannot reach go.dev or proxy.golang.org (403/no DNS); the Windows PC's `device_bash` is a Linux VM with no Go and the same blocked hosts. A real build needs Go 1.27 on Windows/WSL or CI. Do not retry from the cloud.
- Commit cfc7d99 was authored with a placeholder identity (`Andrew Jose <noreply@users.noreply.github.com>`). Re-author before any PR/publish if the real identity matters (`git rebase -r --root --exec 'git commit --amend --reset-author --no-edit'` after setting user.name/email, then force-push the branch).
- `.rar`/`.7z` return `ErrUnsupportedFormat` until a reader library is added.
- XCI builder: UNVERIFIED on real data. Risks: (1) converted (title-key) NCAs fail their fixed-key header RSA signature and no longer match their content ID / CNMT hash -> needs sigpatches on console, hash-verifying installers will complain; (2) card header RSA signature and encrypted gamecard info (0x190) are zeros; (3) key-area slot 2 assumption for AES-CTR/CTR-EX comes from hactool + spec, not tested on a real update NCA (BKTR); (4) ROM size code uses nominal card sizes; (5) update/normal partitions are empty. Required next: build from COPIES of real NSPs and load in the app scan, hactool/nstool, an emulator, then optionally a console.
- Builder session commits used the attribution line from the session system note (Claude Opus 5.5), not the Sonnet line the task text gave; amend if it matters.
- The planner keeps the lexicographically first path among exact duplicates; a smarter keep rule (prefer the file already in the organised folder) is not done.

## CLAUDE-ONLY ITEMS
- Online sheet (https://claude.ai/artifact/XgRuxDoLEkJsAfeDExdBr4) row for this project; Claude project doc `claude/project-tracker.md`. If a session could not reach them, it leaves a `FOR CLAUDE / ANDREW:` block here.

FOR CLAUDE / ANDREW: nothing to apply. The builder session's tracker text was applied by the Claude chat at 18:25 PT (local tracker, online sheet row 54). The Claude project doc `claude/project-tracker.md` was not reachable; mirror the row there if it is kept.

- 2026-12-06 18:45: Peanuts cross-check, step 1 done: `src/backend/peanuts` (stdlib only; embedded snapshot of igawa6/peanuts-native peanuts/games.json, 153 games, app 0.1.11; Parse/Snapshot/Lookup/Compare; flags VersionMismatch (older/newer/different) and NotInLibrary; 98.4% coverage in scratch module). Andrew confirmed igawa6 repo is the right source and wants not-in-library flags too. Matching uses numeric version (same as [v65536]). Next: scan adapter must give Game{TitleID base, Version = highest across base/update/XCI}; then UI badge + filter, console --plan output, optional refresh setting (SourceURL), `go test ./backend/peanuts/...` on Windows.
