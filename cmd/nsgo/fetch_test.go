package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchPackagingPins(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target string
		pins   []pinned
	}{
		{"linux_x64", []pinned{appImageRuntimes["amd64"]}},
		{"linux", []pinned{appImageRuntimes["arm64"], appImageRuntimes["amd64"]}},
		// macOS and Windows packages fetch nothing.
		{"macos_universal,macos_arm64,windows,web,ios,tui_linux_x64", nil},
	} {
		t.Run(tc.target, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestCLIProcess$", "--", "fetch", "-target", tc.target)
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "NSGO_CLI_PROCESS=1", "NSGO_DELEGATED=1")
			out, err := cmd.CombinedOutput()
			var want strings.Builder
			for _, pin := range tc.pins {
				want.WriteString(pin.name + "\t" + pin.url + "\t" + pin.sha256 + "\n")
			}
			if err != nil || string(out) != want.String() {
				t.Fatalf("fetch output = %q, %v; want %q", out, err, want.String())
			}
		})
	}
}

// Given an app's directory, fetch also lists the native libraries that the app's packages download for the targets, a universal build's for both architectures, but not one that comes with its package.
func TestFetchNativeLibraries(t *testing.T) {
	p := nativeFixture(t, "linux_x64", "libfixture.so", nativeELF(false))
	var manifest strings.Builder
	manifest.WriteString("version: 2\nlibraries:\n  linux_x64:\n    - {name: libfixture.so, path: lib/libfixture.so, sha256: " + strings.Repeat("0", 64) + ", licenses: [legal/native.txt]}\n")
	want := func(target, name, digit string) string {
		digest, url := strings.Repeat(digit, 64), "https://example.com/"+target
		manifest.WriteString("  " + target + ":\n    - {name: " + name + ", url: \"" + url + "\", sha256: " + digest + ", licenses: [legal/native.txt]}\n")
		return digest + "\t" + url + "\t" + digest + "\n"
	}
	runtime := appImageRuntimes["amd64"]
	lines := want("ios", "Fixture.framework", "a") + runtime.name + "\t" + runtime.url + "\t" + runtime.sha256 + "\n" +
		want("macos_arm64", "libfixture.dylib", "b") + want("macos_x64", "libfixture.dylib", "c")
	writeFiles(t, filepath.Dir(p.Dir), map[string]string{"app/nsgo.yaml": "name: Fixture\nid: dev.example.fixture\n", "dep/" + nativeManifestName: manifest.String()})
	var out bytes.Buffer
	if err := listPins(t.Context(), &out, "ios,linux_x64,web,macos_universal,macos_arm64", p.Dir); err != nil {
		t.Fatal(err)
	}
	if out.String() != lines {
		t.Fatalf("fetch lists\n%s\nwant\n%s", out.String(), lines)
	}
}
