package xcibuild

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

const (
	maxTicketSize = 0x10000
	copyBufSize   = 1 << 20
)

// SecureFile is one NCA placed in the secure partition.
type SecureFile struct {
	Name   string
	Source string
	// Offset and Size locate the NCA inside Source.
	Offset, Size int64
	// Converted is true when the NCA header was rewritten (title-key NCA, or
	// GameCardDistribution). Other NCAs are copied byte for byte.
	Converted bool

	newHeader  []byte   // replacement for bytes 0x000-0x400, or nil
	origHeader [32]byte // SHA-256 of the source's first 0xC00 bytes
	identity   [32]byte // see ncaIdentity
}

// Image is a fully planned XCI. Nothing is written until WriteTo.
type Image struct {
	Files []SecureFile
	// Skipped lists "<source>: <file>" entries that are not copied (tickets,
	// certificates, XML/images, duplicate NCAs, NCAs of a superseded update).
	Skipped []string
	// Warnings are problems that did not stop the build, for example a
	// content meta NCA that could not be read (then no superseded update is
	// removed and both stay in the image).
	Warnings []string
	// Size is the exact output size (already trimmed: no 0xFF tail).
	Size uint64

	card                         []byte
	root, update, normal, secure *hfsLayout
}

// Prepare reads the source headers, converts title-key NCA headers in memory
// and computes every header of the output XCI. sources are written into the
// secure partition in the given order (the planner passes base, update, DLC,
// or an existing XCI first and then the NSPs to add to it).
//
// A source is an NSP, or a plain .xci whose secure-partition NCAs are passed
// through unchanged (.xcz and .nsz are refused). NCAs with the same name in
// several sources are written once. When two versions of the same title are
// supplied (an XCI with update v1 plus an update v2 NSP), the older version's
// content meta NCA and the NCAs only it references are left out; this needs
// every .cnmt.nca to be readable with the loaded keys, otherwise both stay
// and Image.Warnings says why.
func Prepare(sources []string, keys KeyProvider, opts ConvertOptions) (*Image, error) {
	if len(sources) == 0 {
		return nil, errors.New("no source files")
	}
	headerKey, err := key(keys, "header_key", 32)
	if err != nil {
		return nil, err
	}
	type nsp struct {
		path    string
		f       *os.File
		entries []pfsEntry
	}
	var nsps []nsp
	defer func() {
		for _, n := range nsps {
			n.f.Close()
		}
	}()
	for _, src := range sources {
		kind, err := kindOf(src)
		if err != nil {
			return nil, err
		}
		f, err := os.Open(src)
		if err != nil {
			return nil, err
		}
		nsps = append(nsps, nsp{path: src, f: f})
		st, err := f.Stat()
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: not a regular file", src)
		}
		var entries []pfsEntry
		if kind == sourceXCI {
			entries, err = readXciSecure(f, st.Size())
		} else {
			entries, err = readPfs0(f, st.Size())
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", src, err)
		}
		nsps[len(nsps)-1].entries = entries
	}

	im := &Image{}
	tickets := map[[16]byte]ticket{}
	for _, n := range nsps {
		for _, e := range n.entries {
			if !strings.EqualFold(extOf(e.Name), ".tik") {
				continue
			}
			if e.Size > maxTicketSize {
				return nil, fmt.Errorf("%s: ticket %q is too large", n.path, e.Name)
			}
			b := make([]byte, e.Size)
			if err := readFull(n.f, b, e.Offset); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", n.path, e.Name, err)
			}
			t, err := parseTicket(b)
			if err != nil {
				return nil, fmt.Errorf("%s: ticket %q: %w", n.path, e.Name, err)
			}
			if old, ok := tickets[t.RightsID]; ok && old.TitleKey != t.TitleKey {
				return nil, fmt.Errorf("conflicting tickets for rights ID %x", t.RightsID[:])
			}
			tickets[t.RightsID] = t
		}
	}

	seen := map[string]int{}
	hasMeta := false
	var secure []hfsFile
	type metaSrc struct {
		index int
		h     *ncaHeader
		r     *os.File
	}
	var metaSrcs []metaSrc
	for _, n := range nsps {
		for _, e := range n.entries {
			lower := strings.ToLower(e.Name)
			switch {
			case strings.HasSuffix(lower, ".ncz"):
				return nil, fmt.Errorf("%s: %q is NCZ-compressed; decompress the NSZ first", n.path, e.Name)
			case !strings.HasSuffix(lower, ".nca"):
				im.Skipped = append(im.Skipped, n.path+": "+e.Name)
				continue
			}
			if e.Size < ncaHeaderSize {
				return nil, fmt.Errorf("%s: %q is too small to be an NCA", n.path, e.Name)
			}
			enc := make([]byte, ncaHeaderSize)
			if err := readFull(n.f, enc, e.Offset); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", n.path, e.Name, err)
			}
			h, err := decryptNcaHeader(headerKey, enc)
			if err != nil {
				return nil, fmt.Errorf("%s: %s: %w", n.path, e.Name, err)
			}
			if h.contentSize() != uint64(e.Size) {
				return nil, fmt.Errorf("%s: %s: NCA header size %d does not match entry size %d", n.path, e.Name, h.contentSize(), e.Size)
			}
			ident := ncaIdentity(h.plain)
			newHeader, err := convertNcaHeader(h, tickets, keys, headerKey, opts)
			if err != nil {
				return nil, fmt.Errorf("%s: %s: %w", n.path, e.Name, err)
			}
			final := enc[:ncaHashedSize]
			if newHeader != nil {
				final = newHeader[:ncaHashedSize]
			}
			hf := hfsFile{Name: e.Name, Size: uint64(e.Size), HashedSize: ncaHashedSize, Hash: sha256.Sum256(final)}
			if i, dup := seen[lower]; dup {
				// Same NCA: identical header, or the same header apart from
				// the fields title-key conversion changes (an XCI holding
				// the converted copy of an NSP's title-key NCA).
				if secure[i].Size == hf.Size && (im.Files[i].origHeader == sha256.Sum256(enc) || im.Files[i].identity == ident) {
					im.Skipped = append(im.Skipped, n.path+": "+e.Name+" (duplicate)")
					continue
				}
				return nil, fmt.Errorf("%s: %q also appears in another source with different content", n.path, e.Name)
			}
			seen[lower] = len(secure)
			secure = append(secure, hf)
			im.Files = append(im.Files, SecureFile{
				Name: e.Name, Source: n.path, Offset: e.Offset, Size: e.Size,
				Converted: newHeader != nil, newHeader: newHeader, origHeader: sha256.Sum256(enc), identity: ident,
			})
			if strings.HasSuffix(lower, ".cnmt.nca") {
				hasMeta = true
				metaSrcs = append(metaSrcs, metaSrc{index: len(im.Files) - 1, h: h, r: n.f})
			}
		}
	}
	if len(secure) == 0 {
		return nil, errors.New("the sources contain no NCA files")
	}
	if !hasMeta {
		return nil, errors.New("the sources contain no .cnmt.nca (content meta) file")
	}

	// Drop an older version of a title when a newer one is supplied.
	var metas []metaFile
	readable := true
	for _, m := range metaSrcs {
		sf := im.Files[m.index]
		cm, err := readContentMeta(m.h, m.r, sf.Offset, keys)
		if err != nil {
			im.Warnings = append(im.Warnings, fmt.Sprintf("%s: %s: cannot read content meta (%v); superseded updates are not removed", sf.Source, sf.Name, err))
			readable = false
			continue
		}
		metas = append(metas, metaFile{index: m.index, meta: cm})
	}
	if readable {
		if drop := dropSuperseded(im.Files, metas); len(drop) > 0 {
			var files []SecureFile
			var hfs []hfsFile
			for i, f := range im.Files {
				if why, ok := drop[i]; ok {
					im.Skipped = append(im.Skipped, f.Source+": "+f.Name+" ("+why+")")
					continue
				}
				files = append(files, f)
				hfs = append(hfs, secure[i])
			}
			im.Files, secure = files, hfs
		}
	}

	if im.secure, err = buildHfs0(secure); err != nil {
		return nil, err
	}
	if im.update, err = buildHfs0(nil); err != nil {
		return nil, err
	}
	if im.normal, err = buildHfs0(nil); err != nil {
		return nil, err
	}
	var parts []hfsFile
	for _, p := range []struct {
		name string
		l    *hfsLayout
	}{{"update", im.update}, {"normal", im.normal}, {"secure", im.secure}} {
		e, err := partitionEntry(p.name, p.l)
		if err != nil {
			return nil, err
		}
		parts = append(parts, e)
	}
	if im.root, err = buildHfs0(parts); err != nil {
		return nil, err
	}
	if im.root.TotalSize > math.MaxInt64-RootOffset {
		return nil, errors.New("image size overflows")
	}
	im.Size = RootOffset + im.root.TotalSize
	secureStart := RootOffset + uint64(len(im.root.Header)) + im.root.Offsets[2]
	if im.card, err = cardHeader(im.root.Header, secureStart, im.Size); err != nil {
		return nil, err
	}
	return im, nil
}

func extOf(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i:]
	}
	return ""
}

// countWriter tracks the output position.
type countWriter struct {
	w io.Writer
	n uint64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += uint64(n)
	return n, err
}

func (c *countWriter) fill(b byte, until uint64) error {
	if until < c.n {
		return fmt.Errorf("internal layout error: at %d, cannot pad back to %d", c.n, until)
	}
	chunk := bytes.Repeat([]byte{b}, 0x1000)
	for c.n < until {
		k := until - c.n
		if k > uint64(len(chunk)) {
			k = uint64(len(chunk))
		}
		if _, err := c.Write(chunk[:k]); err != nil {
			return err
		}
	}
	return nil
}

// WriteTo streams the XCI. Source NCAs are re-read and their headers checked
// against what Prepare saw, so a source that changed in between is an error.
func (im *Image) WriteTo(w io.Writer) (int64, error) {
	cw := &countWriter{w: w}
	err := im.write(cw)
	return int64(cw.n), err
}

func (im *Image) write(cw *countWriter) error {
	if im == nil || im.root == nil || len(im.card) != cardHeaderSize {
		return errors.New("image is not prepared")
	}
	if _, err := cw.Write(im.card); err != nil {
		return err
	}
	if err := cw.fill(0x00, certAreaOffset); err != nil {
		return err
	}
	if err := cw.fill(0xFF, RootOffset); err != nil {
		return err
	}
	if _, err := cw.Write(im.root.Header); err != nil {
		return err
	}
	rootData := RootOffset + uint64(len(im.root.Header))
	for i, p := range []*hfsLayout{im.update, im.normal, im.secure} {
		if cw.n != rootData+im.root.Offsets[i] {
			return fmt.Errorf("internal layout error: partition %d at %d", i, cw.n)
		}
		if _, err := cw.Write(p.Header); err != nil {
			return err
		}
	}

	files := map[string]*os.File{}
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	buf := make([]byte, copyBufSize)
	secureData := rootData + im.root.Offsets[2] + uint64(len(im.secure.Header))
	for i, sf := range im.Files {
		if err := cw.fill(0x00, secureData+im.secure.Offsets[i]); err != nil {
			return err
		}
		f := files[sf.Source]
		if f == nil {
			var err error
			if f, err = os.Open(sf.Source); err != nil {
				return err
			}
			files[sf.Source] = f
		}
		head := make([]byte, ncaHeaderSize)
		if err := readFull(f, head, sf.Offset); err != nil {
			return fmt.Errorf("%s: %s: %w", sf.Source, sf.Name, err)
		}
		if sha256.Sum256(head) != sf.origHeader {
			return fmt.Errorf("%s: %s changed since the build was planned", sf.Source, sf.Name)
		}
		if sf.newHeader != nil {
			copy(head, sf.newHeader)
		}
		if _, err := cw.Write(head); err != nil {
			return err
		}
		rest := sf.Size - ncaHeaderSize
		n, err := io.CopyBuffer(cw, io.NewSectionReader(f, sf.Offset+ncaHeaderSize, rest), buf)
		if err != nil {
			return fmt.Errorf("%s: copy %s: %w", sf.Source, sf.Name, err)
		}
		if n != rest {
			return fmt.Errorf("%s: %s is truncated (%d of %d bytes)", sf.Source, sf.Name, n, rest)
		}
	}
	if err := cw.fill(0x00, im.Size); err != nil {
		return err
	}
	if cw.n != im.Size {
		return fmt.Errorf("internal layout error: wrote %d bytes, expected %d", cw.n, im.Size)
	}
	return nil
}

// Builder implements pipeline.Builder with the native Go XCI writer.
type Builder struct {
	Keys    KeyProvider
	Options ConvertOptions
	// Warn, when set, receives Image.Warnings of each build.
	Warn func(msg string)
}

// Build writes one XCI at output from the given sources (NSPs and/or one or
// more plain XCIs, see Prepare). It refuses to overwrite an existing file and
// removes its own partial output on failure. Image warnings go to Warn.
func (b *Builder) Build(sources []string, output string) (err error) {
	if b == nil {
		return errors.New("nil builder")
	}
	im, err := Prepare(sources, b.Keys, b.Options)
	if err != nil {
		return err
	}
	if b.Warn != nil {
		for _, w := range im.Warnings {
			b.Warn(w)
		}
	}
	f, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("refusing to overwrite existing %s", output)
		}
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			if rmErr := os.Remove(output); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				err = fmt.Errorf("%w (and removing partial output failed: %v)", err, rmErr)
			}
		}
	}()
	bw := bufio.NewWriterSize(f, copyBufSize)
	if _, err = im.WriteTo(bw); err != nil {
		return err
	}
	if err = bw.Flush(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	return f.Close()
}

// ncaIdentity hashes a decrypted NCA header with the fields that title-key
// conversion or GameCardDistribution change (distribution type, key-area
// index, rights ID, key area) zeroed. Two copies of one NCA, one converted,
// have the same identity; different NCAs differ in their FS header hashes.
func ncaIdentity(plain []byte) [32]byte {
	c := append([]byte(nil), plain...)
	c[ncaDistributionOff] = 0
	c[ncaKeyAreaIndexOff] = 0
	copy(c[ncaRightsIDOff:ncaRightsIDOff+16], make([]byte, 16))
	copy(c[ncaKeyAreaOff:ncaKeyAreaOff+4*ncaKeySlotSize], make([]byte, 4*ncaKeySlotSize))
	return sha256.Sum256(c)
}
