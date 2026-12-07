# Library pipeline (work in progress)

Goal: point the app at a folder and have it unpack archives, merge each game's NSPs (base, latest update, DLC) into one XCI, clean up duplicates, and trim XCIs.

Everything runs locally; no external tools and no network are needed for these steps.

## Stages
1. **Unpack**: `.zip` archives are scanned for `.nsp/.nsz/.xci/.xcz`. Entries are flattened to their file name (no path traversal), nothing is overwritten, each file is written as `.part` then renamed. `.rar` and `.7z` are recognised but not yet readable.
2. **Plan** (`pipeline.Make`): pure function over scanned files. Never touches the disk, so it doubles as the dry run.
3. **Execute** (`pipeline.Execute`): runs the plan in order. Files that cleanup removes are **moved** to a trash folder (`_to_delete`), with a unique name if one already exists. Source NSPs of a merge are only trashed after that merge succeeds.

## Planning rules
- Games are grouped by base title ID (update `...800` and DLC grouping match `db`/`process`).
- An NSP is *covered* when an XCI holds every title it contains at an equal or higher version. If the XCI's update is older than the NSP's, the NSP is **kept**.
- Of exact duplicates, the lexicographically first path is kept. Older updates are trashed once a newer one exists.
- A merge needs a base NSP; groups without one are reported, not guessed. Per title ID the highest version is used.
- Files spanning several games, with no readable metadata, or with an invalid title ID are skipped with a reason.
- Untrimmed XCIs get a trim action.

## Trimming
`xcitool.Inspect` reads the card header (`HEAD` at 0x100, optional 0x1000 key-area prefix) and root HFS0. The trimmed size is the larger of `ValidDataEndAddress` (offset 0x118, 0x200-byte pages) and the real end of the partitions, rounded up to 0x200. Trim only runs if every byte removed is `0xFF`.

## Not done yet
NSP-to-XCI builder, scan adapter, console/GUI wiring, settings, rar/7z. See `RESUME.md`.
