# NSP -> XCI builder: source research (2026-12-06)

Goal: decide which open-source code or documentation the native Go builder
(`src/backend/xcibuild`) may use. This repository is MIT licensed, so only
permissively licensed code (MIT, BSD, ISC, Apache-2.0) may be ported, with
attribution. Licenses below were read from each project's own LICENSE file
(shallow clones into `/tmp/ref/<name>`, read only, nothing executed).

## Candidates

| Project | Language | LICENSE file | What it has | Used? |
|---|---|---|---|---|
| [hacbuild](https://github.com/LucaFraga/hacbuild) (Luca Corigliano) | C# | MIT | HFS0 writer (0x200-aligned header and file data, hashed region 0x200 or file size), XCI header writer (root HFS0 at file offset 0xF000, partition order update/normal/secure[/logo], fake random RSA signature, SelSec=1, SelT1Key=2, SelKey=0, LimArea = secure start page, ValidDataEnd = size/0x200 - 1, cert area filled with 0xFF from 0x7000). No NSP input, no title-key handling. | Reference for layout decisions only. No code copied; the Go code is written from the SwitchBrew spec and checked against hacbuild's choices. |
| [hactool](https://github.com/SciresM/hactool) (SciresM) | C | ISC | XCI/HFS0/NCA/ticket readers. Title key path: decrypt with `titlekek[master_key_rev]` (AES-ECB), master key rev = max(crypto_type, crypto_type2) - 1 (0 and 1 both mean 0); standard crypto uses key-area slot 2 for AES-CTR (and BKTR / CTR-EX) sections and slots 0-1 for XTS. Ticket: title key at file 0x180, rights ID at 0x2A0 (RSA-2048 signature type). | Reference to confirm the key-slot and key-generation rules. No code copied. |
| [nsz](https://github.com/nicoboss/nsz) (Nico Bosshard, Blake Warner) | Python | MIT (with explicit relicensing permission for the NUT code it contains) | XCZ writer reuses the original XCI header; its `Hfs0Stream` writes hashed size 0 / zero hashes. Not an NSP->XCI builder. | Not used (nothing needed). |
| [NSC_Builder](https://github.com/julesontheroad/NSC_Builder) | Python | MIT file at repo root | Full NSP->XCI conversion including title-rights removal. | **Rejected.** Its `ztools/Fs` and `ztools/nutFs` code derives from NUT (blawar/nut), whose LICENSE is **GPL-3.0**, and no relicensing grant for NSC_Builder was found. Provenance is unclear, so it is treated as not usable; its code was not read for porting. |
| [NUT](https://github.com/blawar/nut) | Python | GPL-3.0 | Ticket / title-rights handling. | **Rejected** (GPL). |
| [nxdumptool](https://github.com/DarkMatterCore/nxdumptool) | C | GPL-3.0 | Card dumping, card capacity tables. | **Rejected** (GPL); not read. |
| [NXTools / nstool](https://github.com/jakcron/NXTools) | C++ | MIT | Readers for NCA/XCI/HFS0. | Not needed beyond the above. |
| [LibHac](https://github.com/Thealexbarney/LibHac) | C# | unknown (LICENSE not readable) | Full FS stack. | Not checked: the GitHub clone asked for credentials (repo moved or private). Treated as not usable. |
| Ryujinx | C# | not checked (clone failed the same way) | Emulator. | Not used. |

Documentation used: SwitchBrew wiki pages [XCI](https://switchbrew.org/wiki/XCI),
[NCA](https://switchbrew.org/wiki/NCA), [Ticket](https://switchbrew.org/wiki/Ticket).
Facts taken from them are format descriptions, not code.

## Decisions taken from the sources

- **Layout (XCI file without the 0x1000 card key area):** card header at 0x0
  (0x100 signature + 0x100 fields), zeros to 0x7000, cert area 0x7000-0xF000
  filled with 0xFF, root HFS0 at 0xF000 (SwitchBrew card offset 0x10000 minus
  the key area; same as hacbuild).
- **HFS0:** header = magic, count, string-table size, reserved, 0x40-byte entries,
  string table; the string table is zero-padded so the header is a multiple of
  0x200 (hacbuild). File data starts 0x200-aligned; files padded with zeros to
  0x200. Hashed region: for files, min(size, 0x200) (SwitchBrew "usually 0x200
  for NCAs", hacbuild); for root partition entries, the sub-HFS0 header size
  (SwitchBrew: "the pre-filedata portion"). Hash = SHA-256 of that region.
- **Root partitions:** `update`, `normal`, `secure` in that order (hacbuild
  "CARD1"); `update` and `normal` are empty HFS0s (no system update or
  normal-area content is available from NSPs). No `logo` partition.
- **Header fields:** see `src/backend/xcibuild/xci.go` comments; values follow
  SwitchBrew, with hacbuild's choices where SwitchBrew gives none.
- **Title-key conversion (rights ID != 0):** title key from a common ticket
  (data offset 0x40 of the ticket body), decrypted with
  `titlekek_<rev>` (AES-128-ECB); re-encrypted with
  `key_area_key_application_<rev>` (AES-128-ECB) into key-area slot 2 (header
  0x320), key-area index byte 0x207 set to 0 (application), rights ID zeroed,
  header sectors 0-1 re-encrypted with AES-128-XTS (`header_key`, 0x200 sectors,
  big-endian sector-number tweak). For standard crypto the AES-CTR content key is
  the decrypted slot 2, which equals the title key, so section data needs no
  change (hactool uses the title key directly for rights-ID NCAs and slot 2 for
  standard ones).
- **Known consequence:** the NCA fixed-key RSA signature covers header bytes
  0x200-0x400 (SwitchBrew), which now differ, so it no longer verifies; the
  card-header RSA signature cannot be produced either. Consoles need
  signature patches; emulators generally do not check. This matches what
  every NSP->XCI converter produces.
