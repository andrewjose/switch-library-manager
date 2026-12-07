# RESUME: library pipeline (unpack, merge, clean up, trim)

Handoff notes so any agent session (Claude, Claude Code, opencode) can continue this work.
Branch: `feature/library-pipeline` on `andrewjose/switch-library-manager`. Design: `docs/library-pipeline.md`.

## Decisions (from Andrew, 2026-12-06)
- Build engine: **native Go**, no external tools, fully offline.
- "Unpack" means **archives** (.zip/.rar/.7z containing NSP/XCI). Not NSZ decompress, not split joining.
- Removals **move to `_to_delete`**, never hard-delete; always show a dry-run plan first.

## State
| Piece | Package | Status |
|---|---|---|
| XCI inspect + trim | `src/backend/xcitool` | Done, synthetic-fixture tests pass |
| Archive unpack | `src/backend/archiveunpack` | **.zip only.** .rar/.7z return `ErrUnsupportedFormat` |
| Planner (dry run) | `src/backend/pipeline/plan.go` | Done, tests pass |
| Executor | `src/backend/pipeline/execute.go` | Done. Merge needs a `Builder` (not written) |
| **NSP to XCI builder** | not started | The hard part, see below |
| Scan adapter (db to `pipeline.File`) | not started | Needs the real module to compile |
| Console flags / GUI tab / settings | not started | |
| Tracker / desktop shortcut | not done | See the FOR CLAUDE / ANDREW block |

## Verification so far (important)
Go 1.27 and the module proxy are blocked in the cloud workspace, so the repo itself was **never compiled or tested here**.
The three new packages use only the standard library (plus each other), so they were tested in a scratch module
with Go 1.24 (`go vet`, `go test -race -cover`): xcitool 82.6%, archiveunpack 78.3%, pipeline 93.7%.
**All tests use synthetic fixtures.** No real keys, games, or encrypted files were used.

First thing to do on a machine that can build:
```
cd src
npm ci && npm test        # includes gofmt, go vet, go test ./...
go test -race ./backend/xcitool/... ./backend/archiveunpack/... ./backend/pipeline/...
```
`AGENTS.md` wants 90% aggregate coverage only for db/fileio/process/settings/switchfs, so the new packages are not in that gate (add them if desired).

## Next steps (in order)
1. Build and run the existing tests on a machine with Go 1.27. Fix anything the scratch module could not catch.
2. **Scan adapter**: convert `db.LocalSwitchFilesDB` entries into `pipeline.File` (contents per physical file; XCI `TrimSavings` via `xcitool.Inspect`). Preserve `Skipped` diagnostics (AGENTS.md invariant).
3. **Console mode**: `-m console` flags `--plan` (dry run, default), `--apply`; stages: unpack, rescan, plan, execute, rescan. Preflight all destinations before any move (process/AGENTS.md rule).
4. **Settings**: new `pipeline` section (enabled stages, trash folder name, trim on/off); bump docs/settings.md.
5. **NSP to XCI builder** (`src/backend/xcibuild`, implement `pipeline.Builder`):
   - HFS0 writer (root with `update`, `normal`, `secure` partitions; hashes for each file/partition header).
   - XCI card header (0x200 bytes, `HEAD` at 0x100), ROM size code chosen from content size, `ValidDataEndAddress`, partition header hash at 0x140. Header signature cannot be a genuine Nintendo one.
   - For NCAs with a rights ID: parse the `.tik`, decrypt the title key (needs `titlekek_XX` from prod.keys; the current key loader reads only header_key and key_area_key_application_XX), re-encrypt the key area and clear the rights ID (standard crypto) so no ticket is needed in the XCI. NCA header is AES-XTS; key area is AES-ECB.
   - Drop `.tik`/`.cert`; keep `.cnmt.nca`, content NCAs and (as required) `.cnmt.xml`/legal/etc. as NSC_Builder does. **Verify against NSC_Builder/hacbuild source before trusting.**
   - Validate by round trip: build, then parse with `switchfs.ReadXciMetadata` and compare title IDs/versions. Real hardware or emulator (Ryujinx/yuzu forks) check on a **copy**.
6. rar/7z unpack: add pure-Go readers (e.g. `github.com/nwaples/rardecode`, `github.com/bodgit/sevenzip`) via `go get`; this needs network and a `go.sum` update.
7. GUI tab (Wails bindings in `backend/app`, `frontend/app.js`); update bindings with `wails generate module`.
8. Desktop shortcut for the built exe and an offline note in README (everything is already local; only titles/versions refresh uses the network).

## Safety rules for this feature
Never test merge/cleanup/trim against the real library. Use temp dirs and synthetic files. Trim refuses unless the removed tail is all 0xFF (override only with explicit `Force`).

## FOR CLAUDE / ANDREW (apply when the tracker is reachable)
Add a row to `E:\Projects\_PROJECT-TRACKER.md` and the online sheet, plus a dated Change log line:
- Project: Switch Library Manager fork (library pipeline), repo `andrewjose/switch-library-manager`, branch `feature/library-pipeline`
- Status: in progress; xcitool/archiveunpack/pipeline written and tested on synthetic data; XCI builder not started
- Next step: build on a Go 1.27 machine, then scan adapter and console flags
- Waiting on: Andrew to connect `E:\Projects` (access was denied in the 2026-12-06 session) or run the build locally
