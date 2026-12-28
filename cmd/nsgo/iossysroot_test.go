package main

import (
	"bytes"
	"debug/macho"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
	projectcfg "github.com/nsgo-dev/nsgo/project"
)

const libSystem = "/usr/lib/libSystem.B.dylib"

// useCacheDir gives the test a user cache directory of its own.
func useCacheDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LocalAppData", dir)
}

// fakeTools puts the shell scripts tools, by name, on PATH, ahead of the real ones, or alone.
func fakeTools(t *testing.T, alone bool, tools map[string]string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the tools are shell scripts")
	}
	dir := t.TempDir()
	for name, script := range tools {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := dir
	if !alone {
		path += string(os.PathListSeparator) + os.Getenv("PATH")
	}
	t.Setenv("PATH", path)
	return dir
}

// The link of an app finds each function a header declares, whether its C code comes to call it or not.
func TestIOSHeadersDeclareWhatTheStubsExport(t *testing.T) {
	declaration := regexp.MustCompile(`(?m)^(?:__attribute__\(\(noreturn\)\) )?(?:extern )?[a-zA-Z][\w ]*[ *](\w+)(?:\(.*\))?;$`)
	found := 0
	if err := fs.WalkDir(iosSysrootFiles, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := iosSysrootFiles.ReadFile(name)
		if err != nil {
			return err
		}
		for _, m := range declaration.FindAllStringSubmatch(string(data), -1) {
			if strings.HasPrefix(m[0], "typedef") {
				continue
			}
			found++
			if !slices.Contains(iosLibraries[libSystem], "_"+m[1]) {
				t.Errorf("%s declares %s, which iosLibraries does not list", name, m[1])
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if found < 25 {
		t.Errorf("found only %d declarations", found)
	}
}

// runtime/cgo compiled with NSGo's headers is what it is with the iOS SDK's: the same types, constants and calls. A Go version whose C files need more fails here, or on Linux in TestIOSAppLinksWithoutXcode.
func TestIOSHeadersMatchTheSDK(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the iOS SDK is on a Mac alone")
	}
	sdk, err := output(t.Context(), "xcrun", "--sdk", "iphoneos", "--show-sdk-path")
	if err != nil {
		t.Skipf("no iOS SDK: %v", err)
	}
	useCacheDir(t)
	sysroot, err := iosSysroot()
	if err != nil {
		t.Fatal(err)
	}
	list := exec.CommandContext(t.Context(), "go", "list", "-json=Dir,CFiles", "runtime/cgo")
	list.Env = append(os.Environ(), "GOOS=ios", "GOARCH=arm64", "CGO_ENABLED=1")
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct {
		Dir    string
		CFiles []string
	}
	if err := json.Unmarshal(out, &pkg); err != nil {
		t.Fatal(err)
	}
	if len(pkg.CFiles) == 0 {
		t.Fatal("runtime/cgo has no C files")
	}
	version := regexp.MustCompile(`(?m)^\s*\.build_version.*\n`)
	for _, file := range pkg.CFiles {
		assembly := func(sysroot string) []byte {
			cmd := exec.CommandContext(t.Context(), "xcrun", "clang", "-isysroot", sysroot, "-target", iOS.triple(false), "-O2", "-Wall", "-Werror", "-S", "-o", "-", filepath.Join(pkg.Dir, file))
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s with %s: %v\n%s", file, sysroot, err, stderr.Bytes())
			}
			return version.ReplaceAll(out, nil)
		}
		if ours, apple := assembly(sysroot), assembly(sdk); !bytes.Equal(ours, apple) {
			t.Errorf("%s compiles to other code than with the SDK:\n%s\nwith the SDK:\n%s", file, ours, apple)
		}
	}
}

func TestIOSImports(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"dep/dep.go": `package dep

//go:cgo_import_dynamic libc_open open "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic _ _ "/usr/lib/libobjc.A.dylib"
//go:cgo_import_dynamic x509_CFRelease CFRelease "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic purego_dlopen dlopen "/usr/lib/libSystem.B.dylib"
`,
		"dep/plain.go":    "package dep\n",
		"app/main.go":     "package main\n\n//go:cgo_import_dynamic app_replaced replaced \"/usr/lib/libSystem.B.dylib\"\n",
		"overlay/main.go": "package main\n\n//go:cgo_import_dynamic app_added added \"/usr/lib/libSystem.B.dylib\"\n",
	})
	pkgs := []licensePackage{
		{Dir: filepath.Join(dir, "dep"), DepOnly: true, GoFiles: []string{"dep.go"}, CgoFiles: []string{"plain.go"}},
		{Dir: filepath.Join(dir, "app"), GoFiles: []string{"main.go"}},
	}
	overlay := map[string]string{"main.go": filepath.Join(dir, "overlay", "main.go")}
	imports, err := iosImports(pkgs, overlay)
	if err != nil {
		t.Fatal(err)
	}
	const coreFoundation = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	if want := map[string][]string{libSystem: {"_open", "_dlopen", "_added"}, coreFoundation: {"_CFRelease"}}; !maps.EqualFunc(imports, want, slices.Equal) {
		t.Fatalf("imports = %q, want %q", imports, want)
	}

	stubs := iosStubs(imports)
	if got, want := string(stubs["System/Library/Frameworks/CoreFoundation.framework/CoreFoundation.tbd"]), `--- !tapi-tbd
tbd-version: 4
targets: [ arm64-ios ]
install-name: '`+coreFoundation+`'
exports:
  - targets: [ arm64-ios ]
    symbols: [ _CFRelease ]
...
`; got != want {
		t.Errorf("CoreFoundation's stub:\n%s\nwant:\n%s", got, want)
	}
	system := string(stubs["usr/lib/libSystem.tbd"])
	for _, want := range []string{"install-name: '" + libSystem + "'", " _added,", " _dlopen,", " _open,", " _pthread_create,", " dyld_stub_binder "} {
		if !strings.Contains(system, want) {
			t.Errorf("libSystem's stub lacks %q:\n%s", want, system)
		}
	}
	if strings.Count(system, "_malloc,") != 1 || slices.Contains(iosLibraries[libSystem], "_open") {
		t.Errorf("the stubs repeat a symbol, or changed iosLibraries: %q", iosLibraries[libSystem])
	}
	if _, ok := stubs["usr/lib/libresolv.tbd"]; !ok {
		t.Errorf("no stub for -lresolv: %q", slices.Sorted(maps.Keys(stubs)))
	}
}

func TestIOSSysroot(t *testing.T) {
	useCacheDir(t)
	dir, err := iosSysroot()
	if err != nil {
		t.Fatal(err)
	}
	var settings struct{ Version string }
	data, err := os.ReadFile(filepath.Join(dir, "SDKSettings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &settings); err != nil || settings.Version != iosSDKVersion {
		t.Errorf("SDKSettings.json gives %q, %v; want %s", settings.Version, err, iosSDKVersion)
	}
	for _, name := range []string{"usr/include/pthread.h", "usr/lib/libSystem.tbd", "System/Library/Frameworks/UIKit.framework/UIKit.tbd"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Error(err)
		}
	}
	mark := filepath.Join(dir, "mark")
	if err := os.WriteFile(mark, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if again, err := iosSysroot(); err != nil || again != dir {
		t.Errorf("a second build uses %s, %v; want %s", again, err, dir)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Errorf("a second build wrote the sysroot again: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), "tmp-*")); len(left) > 0 {
		t.Errorf("left behind %q", left)
	}
}

func TestFindIOSClang(t *testing.T) {
	const finds, findsOld, lacks = "echo ${0%/*}/lld-18\n", "echo ${0%/*}/lld-14\n", "echo ld64.lld\n"
	linkers := map[string]string{"lld-18": "echo LLD 18.1.3\n", "lld-14": "echo Debian LLD 14.0.6\n"}
	for _, tc := range []struct {
		name  string
		tools map[string]string
		want  string
		err   string
	}{
		{"none", nil, "", "install both"},
		{"no linker", map[string]string{"clang": lacks}, "", "clang finds no ld64.lld"},
		{"old linker", map[string]string{"clang": findsOld}, "", "lld-14 is Debian LLD 14.0.6"},
		{"both", map[string]string{"clang": finds, "clang-19": finds}, "clang", ""},
		{"versioned", map[string]string{"clang": lacks, "clang-18": finds, "clang-19": finds}, "clang-19", ""},
		{"newer beside old", map[string]string{"clang": findsOld, "clang-14": findsOld, "clang-16": finds}, "clang-16", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := maps.Clone(linkers)
			maps.Copy(tools, tc.tools)
			dir := fakeTools(t, true, tools)
			got, err := findIOSClang(t.Context())
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), "LLVM 16 or newer") || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("findIOSClang = %q, %v; want an error with %q", got, err, tc.err)
				}
				return
			}
			if err != nil || got != filepath.Join(dir, tc.want) {
				t.Fatalf("findIOSClang = %q, %v; want %s", got, err, tc.want)
			}
		})
	}
	t.Run("nixpkgs wrapper", func(t *testing.T) {
		dir := fakeTools(t, true, nil)
		writeFiles(t, dir, map[string]string{"wrapper/nix-support/orig-cc": filepath.Join(dir, "real") + "\n"})
		for path, script := range map[string]string{"wrapper/bin/clang": "exit 1\n", "real/bin/clang": finds, "real/bin/lld-18": linkers["lld-18"]} {
			path = filepath.Join(dir, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(filepath.Join(dir, "wrapper", "bin", "clang"), filepath.Join(dir, "clang")); err != nil {
			t.Fatal(err)
		}
		if got, err := findIOSClang(t.Context()); err != nil || got != filepath.Join(dir, "real", "bin", "clang") {
			t.Fatalf("findIOSClang = %q, %v; want the wrapped compiler", got, err)
		}
	})
}

func TestIOSEnvWithoutXcode(t *testing.T) {
	setMacHost(t, false)
	t.Setenv("SDKROOT", "")
	useCacheDir(t)
	dir := fakeTools(t, true, map[string]string{"clang": "echo ${0%/*}/ld64.lld\n", "ld64.lld": "echo LLD 21.1.8\n"})
	for _, tc := range []struct {
		sys       *appleOS
		simulator bool
	}{{iOS, true}, {tvOS, false}, {tvOS, true}} {
		if env, err := iosEnv(t.Context(), tc.sys, tc.simulator); err == nil || !strings.Contains(err.Error(), "needs a Mac with Xcode") {
			t.Errorf("%s: %q, %v; want an error", tc.sys.sdkName(tc.simulator), env, err)
		}
	}
	env, err := iosEnv(t.Context(), iOS, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "GOOS=ios") || !slices.Contains(env, "GOARCH=arm64") || !slices.Contains(env, "CGO_ENABLED=1") {
		t.Errorf("environment %q", env)
	}
	cc := envValue(env, "CC")
	if len(cc) == 0 || cc[0] != filepath.Join(dir, "clang") || !slices.Contains(cc, "-fuse-ld=lld") || !slices.Contains(cc, iOS.triple(false)) {
		t.Errorf("CC = %q", cc)
	}

	info, err := appleBuildInfo(t.Context(), iOS, false)
	if err != nil || info["DTSDKName"] != "iphoneos"+iosSDKVersion || info["DTXcode"] != nil {
		t.Errorf("build info %v, %v", info, err)
	}
}

// The objects come out of an archive of GNU ar's, which Go makes on Linux, and of llvm-ar's, without the index and the long names beside them.
func TestExtractObjects(t *testing.T) {
	object := func(body string) string { return "\xcf\xfa\xed\xfe" + body }
	member := func(name, data string) string {
		header := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n", name, 0, 0, 0, 0o644, len(data))
		return header + data + strings.Repeat("\n", len(data)%2)
	}
	const magic = "!<arch>\n"
	one, two := object("one"), object("second")
	for _, tc := range []struct {
		name, archive string
		want          []string
	}{
		{"GNU", magic + member("/", "index") + member("//", "a-long-name-of-an-object.o/\n") + member("go.o/", one) + member("/0", two), []string{one, two}},
		{"BSD", magic + member("#1/20", "__.SYMDEF SORTED\x00\x00\x00\x00index") + member("#1/8", "go.o\x00\x00\x00\x00"+one) + member("000000.o", two), []string{one, two}},
		{"no objects", magic + member("/", "index"), nil},
		{"no archive", one, nil},
		{"cut off", (magic + member("go.o/", one) + member("000000.o/", two))[:140], nil},
		{"negative size", magic + strings.Replace(member("go.o/", one), "7         ", "-7        ", 1), nil},
		{"long name beyond the member", magic + member("#1/99", one), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "app.a")
			if err := os.WriteFile(path, []byte(tc.archive), 0o644); err != nil {
				t.Fatal(err)
			}
			objects, err := extractObjects(path, dir)
			if tc.want == nil {
				if err == nil || !strings.Contains(err.Error(), "app.a is not an archive of objects") {
					t.Fatalf("extractObjects = %q, %v; want an error", objects, err)
				}
				return
			}
			var got []string
			for _, object := range objects {
				data, err := os.ReadFile(object)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, string(data))
			}
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("extracted %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

// A build without Xcode writes the stubs it links, and names a package with C code, which may lack the SDK's headers.
func TestIOSBuildWarnsOfCCode(t *testing.T) {
	p := cgoAppFixture(t, "package main\n\nimport _ \""+fixtureApp+"/db\"\n\nfunc main() {}\n")
	writeFiles(t, p.Dir, map[string]string{"db/db.go": "package db\n\nimport \"C\"\n"})
	stubs := t.TempDir()
	warnings := beginWarningCapture()
	_, done, err := goBuildCommand(t.Context(), p, filepath.Join(t.TempDir(), "app"), []string{"GOOS=ios", "GOARCH=arm64", "CGO_ENABLED=1"}, buildExtra{target: "ios", iosStubs: stubs})
	warned := warnings()
	if err != nil {
		t.Fatal(err)
	}
	done()
	if len(warned) != 1 || !strings.Contains(warned[0], fixtureApp+"/db has C code") {
		t.Errorf("warned %q, want one warning of the package with C code", warned)
	}
	if _, err := os.Stat(filepath.Join(stubs, "usr", "lib", "libSystem.tbd")); err != nil {
		t.Error(err)
	}
}

func TestIOSSwiftPartsNeedXcode(t *testing.T) {
	setMacHost(t, false)
	p := &project{Name: "App", ID: "dev.example.app", Dir: t.TempDir()}
	p.Apple.Purchases = true
	p.Widgets = []widgetKind{{Kind: "Clock", Name: "Clock"}}
	_, err := buildIOSApp(t.Context(), p, iOS, t.TempDir(), false)
	if err == nil || !strings.Contains(err.Error(), "in-app purchases (apple.purchases), widgets and Live Activities need Xcode's swiftc") {
		t.Errorf("buildIOSApp: %v", err)
	}
}

// Without Xcode the same app gives the same executable each time, wherever its directory is.
func TestIOSAppReproducibleWithoutXcode(t *testing.T) {
	fullmatrix.Needs(t, "ios/arm64")
	setMacHost(t, false)
	t.Setenv("SDKROOT", "")
	if _, err := findIOSClang(t.Context()); err != nil {
		t.Skip(err)
	}
	var builds [2][]byte
	for i := range builds {
		p := ghosttyProject(t, false)
		p.Release = true
		app, err := buildIOSApp(t.Context(), p, iOS, t.TempDir(), false)
		if err != nil {
			t.Fatal(err)
		}
		if builds[i], err = os.ReadFile(filepath.Join(app, p.Name)); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(builds[0], builds[1]) {
		t.Error("two builds of one app differ")
	}
}

// Without Xcode an app links, with a share extension, a keyboard and the terminal's framework, against the libraries it links with Xcode.
func TestIOSAppLinksWithoutXcode(t *testing.T) {
	fullmatrix.Needs(t, "ios/arm64")
	setMacHost(t, false)
	t.Setenv("SDKROOT", "")
	if _, err := findIOSClang(t.Context()); err != nil {
		t.Skip(err)
	}
	p := ghosttyProject(t, true)
	writeFiles(t, p.Dir, map[string]string{"keyboard/main.go": `package main

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/keyboard"
)

func main() { nsgo.RunKeyboard(func(*keyboard.Session) keyboard.Instance { return keyboard.Instance{} }) }
`})
	p.Apple.ShareTypes = []string{"public.url"}
	p.Keyboard = &projectcfg.Keyboard{Main: "./keyboard", ID: p.ID + ".keyboard", Name: "Keys", Language: "en"}
	app, err := buildIOSApp(t.Context(), p, iOS, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{p.Name, "PlugIns/NSGoShare.appex/" + shareExecutable, "PlugIns/Keyboard.appex/" + keyboardExecutable} {
		binary := filepath.Join(app, filepath.FromSlash(file))
		f, err := macho.Open(binary)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		libraries, err := f.ImportedLibraries()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(libraries, libSystem) || !slices.Contains(libraries, "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation") {
			t.Errorf("%s links %q", file, libraries)
		}
		var version []uint32
		for _, load := range f.Loads {
			if raw := load.Raw(); f.ByteOrder.Uint32(raw) == machoBuildVersion {
				version = []uint32{f.ByteOrder.Uint32(raw[8:]), f.ByteOrder.Uint32(raw[16:])}
			}
		}
		sdk, _ := appleVersion(iosSDKVersion)
		if want := []uint32{2, sdk[0]<<16 | sdk[1]<<8 | sdk[2]}; !slices.Equal(version, want) {
			t.Errorf("%s names platform and SDK %x, want %x", file, version, want)
		}
	}
	if name := installName(t, filepath.Join(app, "Frameworks", ghosttyFramework, "GhosttyVT")); name != "@rpath/"+ghosttyFramework+"/GhosttyVT" {
		t.Errorf("the terminal framework's install name is %q", name)
	}
}

// fakeIOSSDK writes the files of an SDK that sdkRootIOS reads and returns its directory.
func fakeIOSSDK(t *testing.T, name, version, build string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"SDKSettings.json": fmt.Sprintf(`{"CanonicalName": %q, "Version": %q}`, name, version),
		"System/Library/CoreServices/SystemVersion.plist": `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>ProductBuildVersion</key><string>` + build + `</string></dict></plist>
`,
	})
	return dir
}

func TestSDKRootIOS(t *testing.T) {
	t.Setenv("SDKROOT", "")
	if sdk, err := sdkRootIOS(); sdk != nil || err != nil {
		t.Errorf("without SDKROOT: %v, %v", sdk, err)
	}
	root := fakeIOSSDK(t, "iphoneos26.4", "26.4", "23E237")
	t.Setenv("SDKROOT", root)
	sdk, err := sdkRootIOS()
	if err != nil {
		t.Fatal(err)
	}
	if want := (iosSDK{path: root, name: "iphoneos26.4", version: "26.4", build: "23E237"}); *sdk != want {
		t.Errorf("SDK %+v, want %+v", *sdk, want)
	}
	for _, tc := range []struct{ root, want string }{
		{fakeIOSSDK(t, "iphonesimulator26.4", "26.4", "23E237"), `the SDK "iphonesimulator26.4", not an iPhoneOS SDK`},
		{fakeIOSSDK(t, "macosx26.4", "26.4", "25E237"), `the SDK "macosx26.4", not an iPhoneOS SDK`},
		{fakeIOSSDK(t, "iphoneos26.4", "26.4", ""), "names no ProductBuildVersion"},
		{t.TempDir(), "SDKROOT names no SDK"},
	} {
		t.Setenv("SDKROOT", tc.root)
		if sdk, err := sdkRootIOS(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, %v; want an error with %q", tc.root, sdk, err, tc.want)
		}
	}
}

// With an SDK in SDKROOT, clang compiles and links against it, and the bundle names it as Xcode's would.
func TestIOSEnvWithSDKROOT(t *testing.T) {
	setMacHost(t, false)
	useCacheDir(t)
	fakeTools(t, true, map[string]string{"clang": "echo ${0%/*}/ld64.lld\n", "ld64.lld": "echo LLD 21.1.8\n"})
	root := fakeIOSSDK(t, "iphoneos26.4", "26.4", "23E237")
	t.Setenv("SDKROOT", root)
	env, err := iosEnv(t.Context(), iOS, false)
	if err != nil {
		t.Fatal(err)
	}
	cc := envValue(env, "CC")
	if i := slices.Index(cc, "-isysroot"); i < 0 || i+1 >= len(cc) || cc[i+1] != root || !slices.Contains(cc, "-Wno-incompatible-sysroot") {
		t.Errorf("CC = %q", cc)
	}
	if stubbed, err := iosNeedsStubs(t.Context()); stubbed || err != nil {
		t.Errorf("iosNeedsStubs: %v, %v", stubbed, err)
	}
	info, err := appleBuildInfo(t.Context(), iOS, false)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"DTPlatformVersion": "26.4", "DTPlatformBuild": "23E237", "DTSDKName": "iphoneos26.4", "DTSDKBuild": "23E237"} {
		if info[key] != want {
			t.Errorf("%s = %v, want %v", key, info[key], want)
		}
	}
	if info["DTXcode"] != nil {
		t.Errorf("build info %v names Xcode", info)
	}

	t.Setenv("SDKROOT", fakeIOSSDK(t, "iphonesimulator26.4", "26.4", "23E237"))
	if _, err := iosEnv(t.Context(), iOS, false); err == nil {
		t.Error("iosEnv took a simulator's SDK")
	}
}

// With the iPhoneOS SDK in SDKROOT an app and its extensions link against it, without stubs, and name its version.
func TestIOSAppLinksWithSDK(t *testing.T) {
	fullmatrix.Needs(t, "ios/arm64")
	setMacHost(t, false)
	sdk, err := sdkRootIOS()
	if sdk == nil || err != nil {
		t.Skipf("SDKROOT names no iPhoneOS SDK: %v", err)
	}
	if _, err := findIOSClang(t.Context()); err != nil {
		t.Skip(err)
	}
	p := ghosttyProject(t, false)
	p.Apple.ShareTypes = []string{"public.url"}
	app, err := buildIOSApp(t.Context(), p, iOS, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, ".nsgo", "ios-stubs")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the build wrote stubs: %v", err)
	}
	version, _ := appleVersion(sdk.version)
	for _, file := range []string{p.Name, "PlugIns/NSGoShare.appex/" + shareExecutable} {
		f, err := macho.Open(filepath.Join(app, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var got uint32
		for _, load := range f.Loads {
			if raw := load.Raw(); f.ByteOrder.Uint32(raw) == machoBuildVersion {
				got = f.ByteOrder.Uint32(raw[16:])
			}
		}
		if want := version[0]<<16 | version[1]<<8 | version[2]; got != want {
			t.Errorf("%s names the SDK %x, want %x", file, got, want)
		}
	}
	info := readPlist(t, filepath.Join(app, "Info.plist"))
	if info["DTSDKName"] != sdk.name || info["DTSDKBuild"] != sdk.build {
		t.Errorf("Info.plist names the SDK %v %v, want %s %s", info["DTSDKName"], info["DTSDKBuild"], sdk.name, sdk.build)
	}
}
