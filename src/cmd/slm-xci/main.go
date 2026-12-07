// Command slm-xci builds one XCI from NSP files (and optionally an existing
// plain XCI to extend) using the native xcibuild package. It is a manual check
// tool for real files: it only READS the sources and the keys file, writes a
// new XCI (never overwriting), and prints a summary.
//
//	slm-xci -keys prod.keys -out game.xci base.nsp update.nsp [dlc.nsp ...]
//	slm-xci -keys prod.keys -out new.xci old.xci dlc.nsp newer-update.nsp
//	slm-xci -keys prod.keys -plan base.nsp update.nsp      (nothing is written)
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trembon/switch-library-manager/backend/xcibuild"
	"github.com/trembon/switch-library-manager/backend/xcitool"
)

func main() {
	os.Exit(run())
}

func run() int {
	keysPath := flag.String("keys", "", "path to prod.keys (required)")
	out := flag.String("out", "", "output .xci path (must not exist)")
	plan := flag.Bool("plan", false, "plan only: read the sources, print what would be built, write nothing")
	gamecard := flag.Bool("gamecard", false, "set DistributionType=GameCard in every NCA header")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: slm-xci -keys prod.keys (-plan | -out game.xci) (base.nsp | game.xci) [update.nsp dlc.nsp ...]")
		flag.PrintDefaults()
	}
	flag.Parse()
	srcs := flag.Args()
	if *keysPath == "" || len(srcs) == 0 || (!*plan && *out == "") {
		flag.Usage()
		return 2
	}

	keys, err := xcibuild.LoadKeys(*keysPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "keys:", err)
		return 1
	}
	opts := xcibuild.ConvertOptions{GameCardDistribution: *gamecard}

	im, err := xcibuild.Prepare(srcs, keys, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "plan:", err)
		return 1
	}
	converted := 0
	for _, f := range im.Files {
		tag := "copied as is"
		if f.Converted {
			tag = "header converted"
			converted++
		}
		fmt.Printf("  %-44s %12d bytes  %s  (from %s)\n", f.Name, f.Size, tag, filepath.Base(f.Source))
	}
	for _, s := range im.Skipped {
		fmt.Println("  skipped:", s)
	}
	for _, w := range im.Warnings {
		fmt.Println("  warning:", w)
	}
	fmt.Printf("secure partition: %d NCAs (%d converted); XCI size %d bytes\n", len(im.Files), converted, im.Size)
	if *plan {
		return 0
	}

	b := &xcibuild.Builder{Keys: keys, Options: opts}
	if err := b.Build(srcs, *out); err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		return 1
	}
	f, err := os.Open(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "reopen output:", err)
		return 1
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fmt.Fprintln(os.Stderr, "stat output:", err)
		return 1
	}
	info, err := xcitool.Inspect(f, st.Size())
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrote the file but it does not parse as an XCI:", err)
		return 1
	}
	fmt.Printf("wrote %s (%d bytes); trimmed=%v; partitions:", *out, st.Size(), info.IsTrimmed())
	for _, p := range info.Partitions {
		fmt.Printf(" %s(%d)", p.Name, p.Size)
	}
	fmt.Println()
	return 0
}
