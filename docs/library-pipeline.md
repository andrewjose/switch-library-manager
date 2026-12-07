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

## Builder (NSP -> XCI), `backend/xcibuild`
`xcibuild.Builder{Keys: ...}` implements `pipeline.Builder`. Keys come from any `KeyProvider`: `xcibuild.LoadKeys("prod.keys")`, or `xcibuild.HexKeys{Source: keys}` around the app's existing `settings.SwitchKeys()` store. Needed: `header_key`, and for title-key NCAs `titlekek_XX` and `key_area_key_application_XX` for the NCA's master key revision.

What it does (`Prepare` plans everything in memory from headers only, `WriteTo` streams):
- Reads every source NSP's PFS0. Keeps only `.nca` files; skips `.tik`, `.cert`, `.cnmt.xml`, icons and other files (listed in `Image.Skipped`). `.ncz` (NSZ) is refused: decompress first. Identical NCAs that appear in two NSPs are written once; same name with different content is an error. At least one `.cnmt.nca` is required.
- NCAs without a rights ID are copied byte for byte. NCAs with a rights ID get standard crypto: the common ticket's title key is decrypted with `titlekek_<rev>`, re-encrypted with `key_area_key_application_<rev>` into key-area slot 2, the key-area index is set to 0 and the rights ID cleared. Only header sectors 0-1 (bytes 0x000-0x400) are rewritten; the content key does not change, so section data is copied unchanged. Personalized tickets are refused.
- Option `GameCardDistribution` (off by default) also sets DistributionType=GameCard in every NCA (then every NCA header changes).
- Writes: card header at 0x0, zeros, cert area 0x7000-0xF000 as 0xFF, root HFS0 at 0xF000 with `update` (empty), `normal` (empty), `secure` (all NCAs, in source order: base, update, DLC). HFS0 headers padded to 0x200, files 0x200-aligned, hashed region 0x200 per NCA and the full sub-header per partition, root header hash in the card header. The file is already trimmed (no 0xFF tail); `xcitool.Inspect` accepts it.
- Refuses to overwrite `output`, removes its own partial output on failure, and re-checks each source NCA's header hash while writing (a source that changed after planning is an error).

Limits / not verified (see `docs/xci-builder-research.md`):
- Card-header RSA signature is zeros and `CardHeaderEncryptedData` (0x190) is zeros (needs the private XCI header key); PackageId 0, KekIndex 0, InitialDataHash is the hash of an all-zero InitialData. ROM size code is the smallest nominal card size (1/2/4/8/16/32 GiB) that holds the image.
- Converted NCAs no longer match their fixed-key RSA header signature, their content ID (file name = hash prefix), or the hash recorded in the CNMT. Consoles need signature patches; installers that verify NCA hashes will flag converted NCAs.
- Everything is tested only with synthetic random keys and fake NCAs/NSPs. Real files, real keys, emulators and console loading are untested.

## Not done yet
Scan adapter, console/GUI wiring, settings, rar/7z, real-file verification of the builder. See `RESUME.md`.
