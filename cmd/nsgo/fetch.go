package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// listPins writes the files that builds for targetFlag's targets download, each as its name in NSGO_DOWNLOADS_DIR, its URL and its SHA-256: nsgo's own to package with and, given dir, an app's, the native libraries its packages declare.
func listPins(ctx context.Context, w io.Writer, targetFlag, dir string) error {
	requested := splitList(targetFlag)
	if len(requested) == 0 {
		return errors.New("fetch: set -target to the build targets whose pins to list")
	}
	targets, err := expandTargets(requested)
	if err != nil {
		return err
	}
	var p *project
	if dir != "" {
		if p, err = load(dir); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, target := range targets {
		var pins []pinned
		if system, arch, _ := strings.Cut(target, "_"); system == "linux" {
			pins = append(pins, appImageRuntimes[goArch(arch)])
		}
		if p != nil {
			natives, err := p.nativePins(ctx, target)
			if err != nil {
				return err
			}
			pins = append(pins, natives...)
		}
		for _, pin := range pins {
			if pin.name == "" || seen[pin.name] {
				continue
			}
			seen[pin.name] = true
			if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", pin.name, pin.url, pin.sha256); err != nil {
				return err
			}
		}
	}
	return nil
}

// splitList splits a comma-separated flag.
func splitList(s string) []string {
	var out []string
	for f := range strings.SplitSeq(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}
