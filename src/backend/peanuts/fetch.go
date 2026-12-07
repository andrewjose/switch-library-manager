package peanuts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// Origins of a loaded list.
const (
	OriginRemote   = "remote"
	OriginCache    = "cache"
	OriginSnapshot = "snapshot"
)

// CacheFileName is the cached copy written next to the app's other data
// files.
const CacheFileName = "peanuts-games.json"

// maxListBytes bounds the download (the real list is a few dozen KiB).
const maxListBytes = 8 << 20

// FetchOptions configures FetchList.
type FetchOptions struct {
	URL      string        // default SourceURL
	CacheDir string        // where CacheFileName is read and written; "" = no cache
	Timeout  time.Duration // default 15 s
	Client   *http.Client  // default http.DefaultClient (with the timeout)
}

// FetchList downloads the Peanuts Native list, validates it, saves it to the
// cache and returns it with OriginRemote. On any failure it falls back to the
// cached copy (OriginCache), then to the embedded snapshot (OriginSnapshot),
// and returns the reason for the fallback as err alongside the usable list.
// The list is nil only if even the snapshot cannot be parsed.
func FetchList(ctx context.Context, opts FetchOptions) (*List, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.URL == "" {
		opts.URL = SourceURL
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	list, err := download(ctx, opts)
	if err == nil {
		if opts.CacheDir != "" {
			if werr := writeCache(opts.CacheDir, list.raw); werr != nil {
				return list.list, OriginRemote, fmt.Errorf("peanuts list downloaded but not cached: %w", werr)
			}
		}
		return list.list, OriginRemote, nil
	}
	if cached, cerr := LoadCache(opts.CacheDir); cerr == nil {
		return cached, OriginCache, fmt.Errorf("peanuts list refresh failed, using the cached copy: %w", err)
	}
	snap, serr := Snapshot()
	if serr != nil {
		return nil, "", errors.Join(err, serr)
	}
	return snap, OriginSnapshot, fmt.Errorf("peanuts list refresh failed, using the built-in copy: %w", err)
}

// LoadCache reads the cached list from dir.
func LoadCache(dir string) (*List, error) {
	if dir == "" {
		return nil, errors.New("no cache folder")
	}
	data, err := os.ReadFile(filepath.Join(dir, CacheFileName))
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

type downloaded struct {
	list *List
	raw  []byte
}

func download(ctx context.Context, opts FetchOptions) (downloaded, error) {
	u, err := url.Parse(opts.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return downloaded{}, fmt.Errorf("invalid peanuts list URL %q", opts.URL)
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, opts.URL, nil)
	if err != nil {
		return downloaded{}, err
	}
	client := opts.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return downloaded{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return downloaded{}, fmt.Errorf("peanuts list: HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxListBytes+1))
	if err != nil {
		return downloaded{}, err
	}
	if len(data) > maxListBytes {
		return downloaded{}, errors.New("peanuts list: response too large")
	}
	l, err := Parse(data)
	if err != nil {
		return downloaded{}, err
	}
	return downloaded{list: l, raw: data}, nil
}

func writeCache(dir string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".peanuts-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	dst := filepath.Join(dir, CacheFileName)
	if err := os.Rename(name, dst); err != nil {
		// Windows cannot rename over an existing file.
		if rmErr := os.Remove(dst); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return err
		}
		return os.Rename(name, dst)
	}
	return nil
}

// LoadList returns the list to use for the cross-check: with refresh off it
// is the embedded snapshot (fully offline); with refresh on it is FetchList.
// The returned note explains any fallback and is "" when none happened.
func LoadList(ctx context.Context, refresh bool, opts FetchOptions) (*List, string, string) {
	if !refresh {
		l, err := Snapshot()
		if err != nil {
			return nil, "", err.Error()
		}
		return l, OriginSnapshot, ""
	}
	l, origin, err := FetchList(ctx, opts)
	note := ""
	if err != nil {
		note = err.Error()
	}
	return l, origin, note
}
