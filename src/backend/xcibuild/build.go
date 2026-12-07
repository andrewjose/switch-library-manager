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
}

// Image is a fully planned XCI. Nothing is written until WriteTo.
type Image struct {
	Files []SecureFile
	// Skipped lists "<nsp>: <file>" entries that are not copied (tickets,
	// certificates, XML/images, duplicate NCAs).
	Skipped []string
	// Size is the exact output size (already trimmed: no 0xFF tail).
	Size uint64

	card                         []byte
	root, update, normal, secure *hfsLayout
}

// Prepare reads the NSP headers, converts title-key NCA headers in memory
// and computes every header of the output XCI. sources are written into the
// secure partition in the given order (the planner passes base, update, DLC).
func Prepare(sources []string, keys KeyProvider, opts ConvertOptions) (*Image, error) {
	if len(sources) == 0 {
		return nil, errors.New("no source NSPs")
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
		entries, err := readPfs0(f, st.Size())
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
				if secure[i].Size == hf.Size && im.Files[i].origHeader == sha256.Sum256(enc) {
					im.Skipped = append(im.Skipped, n.path+": "+e.Name+" (duplicate)")
					continue
				}
				return nil, fmt.Errorf("%s: %q also appears in another NSP with different content", n.path, e.Name)
			}
			seen[lower] = len(secure)
			secure = append(secure, hf)
			im.Files = append(im.Files, SecureFile{
				Name: e.Name, Source: n.path, Offset: e.Offset, Size: e.Size,
				Converted: newHeader != nil, newHeader: newHeader, origHeader: sha256.Sum256(enc),
			})
			if strings.HasSuffix(lower, ".cnmt.nca") {
				hasMeta = true
			}
		}
	}
	if len(secure) == 0 {
		return nil, errors.New("the sources contain no NCA files")
	}
	if !hasMeta {
		return nil, errors.New("the sources contain no .cnmt.nca (content meta) file")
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
}

// Build writes one XCI at output from the given NSPs. It refuses to
// overwrite an existing file and removes its own partial output on failure.
func (b *Builder) Build(sources []string, output string) (err error) {
	if b == nil {
		return errors.New("nil builder")
	}
	im, err := Prepare(sources, b.Keys, b.Options)
	if err != nil {
		return err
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
