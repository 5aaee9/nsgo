package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/macho"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Go links iOS only through a C toolchain (iosEnv), which on a Mac is Xcode's. On Linux it is LLVM's clang and ld64.lld, and this file is what they take in place of the iOS SDK, which Apple licenses for Macs alone. An app needs little of one, as NSGo has no C: declarations for the C files of Go's runtime/cgo, which iossysroot holds, and the names of the system functions Go files import, which their sources give (iosImports). An SDK that SDKROOT names replaces both (sdkRootIOS).

// iosSysrootFiles are the headers, written for NSGo with only what runtime/cgo and the code cgo generates use of them.
//
//go:embed iossysroot
var iosSysrootFiles embed.FS

// iosSDKVersion is the SDK version an app built without Xcode names. iOS picks the behavior it gives an app by it, so it is the newest one NSGo's apps have run with.
const iosSDKVersion = "27.3"

// minIOSLLVM is the oldest LLVM whose ld64.lld links apps that iOS runs: earlier ones do not mark the segment __DATA_CONST read-only (SG_READ_ONLY), as iOS requires of an app that names the SDK of iOS 18.4 or later.
const minIOSLLVM = 16

// iosLibraries are the libraries every link finds, by their path on iOS, with the symbols C code takes from them: what the headers declare and what clang and ld64.lld refer to by themselves, and an app extension's entry point. iosImports gives the rest.
var iosLibraries = map[string][]string{
	"/usr/lib/libSystem.B.dylib": strings.Fields(`
		___error ___stderrp _abort _fprintf _free _malloc _nanosleep _setenv _strerror _unsetenv _vfprintf
		_pthread_attr_destroy _pthread_attr_init _pthread_attr_setdetachstate _pthread_attr_setstacksize
		_pthread_cond_broadcast _pthread_cond_wait _pthread_create _pthread_get_stackaddr_np _pthread_get_stacksize_np
		_pthread_key_create _pthread_mutex_lock _pthread_mutex_unlock _pthread_self _pthread_setspecific _pthread_sigmask
		___stack_chk_fail ___stack_chk_guard _bzero _memcmp _memcpy _memmove _memset dyld_stub_binder`),
	"/usr/lib/libresolv.9.dylib":                                         nil,
	"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation": nil,
	"/System/Library/Frameworks/Foundation.framework/Foundation":         {shareEntry},
	"/System/Library/Frameworks/Security.framework/Security":             nil,
	"/System/Library/Frameworks/UIKit.framework/UIKit":                   nil,
}

// withXcode reports whether a build runs Xcode's tools: on a Mac, or when a test's runner stands in for them.
func withXcode(ctx context.Context) bool { return macHost || hasCustomRunner(ctx) }

// iosSDK is the iPhoneOS SDK a build without Xcode compiles and links against.
type iosSDK struct {
	path    string
	name    string // CanonicalName, such as iphoneos27.3
	version string
	build   string // ProductBuildVersion, such as 24C60
}

// sdkRootIOS returns the iPhoneOS SDK the SDKROOT environment variable names, as it does for Apple's tools, or nil when it is unset.
func sdkRootIOS() (*iosSDK, error) {
	root := os.Getenv("SDKROOT")
	if root == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(root, "SDKSettings.json"))
	if err != nil {
		return nil, fmt.Errorf("SDKROOT names no SDK: %w", err)
	}
	var settings struct{ CanonicalName, Version string }
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("SDKROOT: SDKSettings.json: %w", err)
	}
	if _, ok := appleVersion(settings.Version); !ok || settings.CanonicalName != iOS.sdk+settings.Version {
		return nil, fmt.Errorf("SDKROOT names the SDK %q, not an iPhoneOS SDK", settings.CanonicalName)
	}
	data, err = os.ReadFile(filepath.Join(root, "System", "Library", "CoreServices", "SystemVersion.plist"))
	if err != nil {
		return nil, fmt.Errorf("SDKROOT: %w", err)
	}
	plist, err := decodePlist(data)
	if err != nil {
		return nil, fmt.Errorf("SDKROOT: SystemVersion.plist: %w", err)
	}
	dict, _ := plist.(map[string]any)
	build, _ := dict["ProductBuildVersion"].(string)
	if build == "" {
		return nil, errors.New("SDKROOT: SystemVersion.plist names no ProductBuildVersion")
	}
	return &iosSDK{path: root, name: settings.CanonicalName, version: settings.Version, build: build}, nil
}

// iosNeedsStubs reports whether a build links against the stubs of iosStubs: without Xcode, and without an SDK in SDKROOT.
func iosNeedsStubs(ctx context.Context) (bool, error) {
	if withXcode(ctx) {
		return false, nil
	}
	sdk, err := sdkRootIOS()
	return sdk == nil, err
}

// iosClangEnv is iosEnv without Xcode: for devices alone, as only a Mac runs the simulators.
func iosClangEnv(ctx context.Context, sys *appleOS, simulator bool) ([]string, error) {
	if sys.target != iOS.target || simulator {
		return nil, fmt.Errorf("the %s SDK needs a Mac with Xcode", sys.sdkName(simulator))
	}
	clang, err := findIOSClang(ctx)
	if err != nil {
		return nil, err
	}
	// The linker named is unused where clang only compiles, and runtime/cgo's -Werror makes that warning an error.
	flags := " -target " + sys.triple(false) + " -fuse-ld=lld -Qunused-arguments"
	sdk, err := sdkRootIOS()
	if err != nil {
		return nil, err
	}
	if sdk != nil {
		// clang tells an SDK's platform from its directory's name, which in the Nix store starts with a hash, and warns of a mismatch that -Werror makes an error.
		flags = "-isysroot " + sdk.path + flags + " -Wno-incompatible-sysroot"
	} else {
		sysroot, err := iosSysroot()
		if err != nil {
			return nil, err
		}
		flags = "-isysroot " + sysroot + flags
	}
	return append([]string{"GOOS=ios", "GOARCH=arm64"}, appleCgoEnv(clang, flags)...), nil
}

// findIOSClang returns a clang that finds LLVM's linker of Apple's formats, ld64.lld: the one on PATH, or the newest of clang-21 and its like, the names Debian gives versions installed side by side.
func findIOSClang(ctx context.Context) (string, error) {
	if runtime.GOOS == "windows" {
		return "", errors.New("building for iOS needs a Mac with Xcode, or Linux")
	}
	names := []string{"clang"}
	for version := 40; version >= minIOSLLVM; version-- {
		names = append(names, "clang-"+strconv.Itoa(version))
	}
	var problem error
	for _, name := range names {
		clang, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		clang = unwrapClang(clang)
		if err = checkIOSLinker(ctx, clang); err == nil {
			return clang, nil
		}
		if problem == nil {
			problem = err
		}
	}
	if problem == nil {
		problem = errors.New("install both")
	}
	return "", fmt.Errorf("building for iOS on Linux needs clang and lld of LLVM %d or newer: %w", minIOSLLVM, problem)
}

// checkIOSLinker fails unless clang finds an ld64.lld of LLVM minIOSLLVM or newer.
func checkIOSLinker(ctx context.Context, clang string) error {
	// clang prints the path of a program it finds, and otherwise the name it was given.
	linker, err := output(ctx, clang, "-target", iOS.triple(false), "-print-prog-name=ld64.lld")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(linker) {
		return fmt.Errorf("%s finds no ld64.lld", clang)
	}
	// "LLD 21.1.8", or "Debian LLD 14.0.6".
	version, err := output(ctx, linker, "--version")
	if err != nil {
		return err
	}
	_, number, _ := strings.Cut(version, "LLD ")
	major, _, _ := strings.Cut(number, ".")
	if n, err := strconv.Atoi(major); err != nil || n < minIOSLLVM {
		return fmt.Errorf("%s is %s", linker, version)
	}
	return nil
}

// unwrapClang returns the compiler behind nixpkgs' wrapper, which adds this machine's C library to every compilation, one for iOS included; any other clang is returned as it is.
func unwrapClang(clang string) string {
	real, err := filepath.EvalSymlinks(clang)
	if err != nil {
		return clang
	}
	wrapped, err := os.ReadFile(filepath.Join(filepath.Dir(real), "..", "nix-support", "orig-cc"))
	if err != nil {
		return clang
	}
	return filepath.Join(strings.TrimSpace(string(wrapped)), "bin", "clang")
}

// iosSysroot returns the directory that stands in for the SDK, which it writes to the user's cache once: its name comes from its contents, so it stays the same between builds, as Go compiles runtime/cgo again whenever clang's flags change.
func iosSysroot() (string, error) {
	files := iosStubs(nil)
	// clang records Version in the executable (LC_BUILD_VERSION). LLVM 22 fails without CanonicalName, and later ones ignore the file without DefaultDeploymentTarget.
	files["SDKSettings.json"] = []byte(strings.ReplaceAll(`{
	"CanonicalName": "iphoneosVERSION",
	"DefaultDeploymentTarget": "VERSION",
	"MaximumDeploymentTarget": "VERSION.99",
	"Version": "VERSION"
}
`, "VERSION", iosSDKVersion))
	const root = "iossysroot"
	if err := fs.WalkDir(iosSysrootFiles, root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := iosSysrootFiles.ReadFile(name)
		files[strings.TrimPrefix(name, root+"/")] = data
		return err
	}); err != nil {
		return "", err
	}
	sum := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(sum, "%s:%d:%s", name, len(files[name]), files[name])
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "nsgo", "ios-sysroot", hex.EncodeToString(sum.Sum(nil)[:16]))
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), "tmp-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := writeTree(tmp, files); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		if _, statErr := os.Stat(dir); statErr != nil {
			return "", err
		}
	}
	return dir, nil
}

// writeTree writes files, by their slash-separated paths, under dir.
func writeTree(dir string, files map[string][]byte) error {
	for name, data := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// iosStubs are the libraries of iosLibraries and imports as an SDK has them, by their path in it: text files that name what each library exports, all a linker reads of one.
func iosStubs(imports map[string][]string) map[string][]byte {
	symbols := maps.Clone(iosLibraries)
	for library, names := range imports {
		symbols[library] = slices.Concat(symbols[library], names)
	}
	files := map[string][]byte{}
	for library, names := range symbols {
		names = slices.Clone(names)
		slices.Sort(names)
		// A framework's stub is beside its binary; -lresolv finds libresolv.tbd, whatever the version in the library's name.
		dir, base := path.Split(library)
		if !strings.HasSuffix(dir, ".framework/") {
			base, _, _ = strings.Cut(base, ".")
		}
		files[strings.TrimPrefix(dir, "/")+base+".tbd"] = fmt.Appendf(nil, `--- !tapi-tbd
tbd-version: 4
targets: [ arm64-ios ]
install-name: '%s'
exports:
  - targets: [ arm64-ios ]
    symbols: [ %s ]
...
`, library, strings.Join(slices.Compact(names), ", "))
	}
	return files
}

// iosStubFlags are clang's flags that find the libraries of iosStubs under dir before the sysroot's.
func iosStubFlags(dir string) []string {
	return []string{"-L" + filepath.Join(dir, "usr", "lib"), "-F" + filepath.Join(dir, "System", "Library", "Frameworks")}
}

// writeIOSStubs makes dir hold the stubs a link of pkgs, as go list -deps gives them, needs, and no others. files are those the build's overlay adds to the package it builds, by name.
func writeIOSStubs(dir string, pkgs []licensePackage, files map[string]string) error {
	imports, err := iosImports(pkgs, files)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return writeTree(dir, iosStubs(imports))
}

// iosImports are the symbols the Go files of pkgs import from the system's libraries, by the library's path on iOS. Go's standard library, golang.org/x/sys, purego and others call the system through functions they import with //go:cgo_import_dynamic, which gives a function's library too; Go hands an external linker only the names, for an SDK to resolve.
func iosImports(pkgs []licensePackage, files map[string]string) (map[string][]string, error) {
	directive := []byte("//go:cgo_import_dynamic ")
	imports := map[string][]string{}
	for _, pkg := range pkgs {
		for _, name := range slices.Concat(pkg.GoFiles, pkg.CgoFiles) {
			file := filepath.Join(pkg.Dir, name)
			if added, ok := files[name]; ok && !pkg.DepOnly {
				file = added
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			if !bytes.Contains(data, directive) {
				continue
			}
			for line := range bytes.Lines(data) {
				args, ok := bytes.CutPrefix(line, directive)
				if !ok {
					continue
				}
				// The function's name in Go, its name in the library and the library, quoted; "_ _" imports a library alone.
				fields := strings.Fields(string(args))
				if len(fields) < 3 || fields[1] == "_" {
					continue
				}
				library := strings.Trim(fields[2], `"`)
				// The sources name a framework's binary as macOS lays one out, in Versions/A.
				if framework, _, ok := strings.Cut(library, ".framework/"); ok {
					library = framework + ".framework/" + path.Base(framework)
				}
				imports[library] = append(imports[library], "_"+fields[1])
			}
		}
	}
	return imports, nil
}

// iosExtensionLinkArgs makes args, shareLinkArgs's for archive, ones that link an app extension without Xcode; with it they stay as they are. It writes what they name to tmp: the stubs for what the extension's package pkg imports, as go list finds it in dir with env, tags and overlay, which adds files, unless SDKROOT names an SDK, and the archive's objects, as ld64.lld up to LLVM 18 at least loads an archive only with an index, which GNU ar cannot make of objects for iOS.
func iosExtensionLinkArgs(ctx context.Context, tmp string, args []string, archive, dir string, env, tags []string, overlay, pkg string, files map[string]string) ([]string, error) {
	if withXcode(ctx) {
		return args, nil
	}
	stubbed, err := iosNeedsStubs(ctx)
	if err != nil {
		return nil, err
	}
	var stubFlags []string
	if stubbed {
		pkgs, err := listLinkedPackages(ctx, "go", dir, append(os.Environ(), env...), tags, nil, overlay, []string{pkg}, "Dir,DepOnly,GoFiles,CgoFiles", "for an app extension")
		if err != nil {
			return nil, err
		}
		stubs := filepath.Join(tmp, "stubs")
		if err := writeIOSStubs(stubs, pkgs, files); err != nil {
			return nil, err
		}
		stubFlags = iosStubFlags(stubs)
	}
	objects, err := extractObjects(archive, tmp)
	if err != nil {
		return nil, err
	}
	var linked []string
	for _, arg := range args {
		if arg == forceLoad(archive) {
			linked = append(linked, objects...)
		} else {
			linked = append(linked, arg)
		}
	}
	return append(linked, stubFlags...), nil
}

// extractObjects writes the Mach-O objects in the ar archive at path to dir and returns their paths, in the archive's order.
func extractObjects(path, dir string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	damaged := fmt.Errorf("%s is not an archive of objects", filepath.Base(path))
	data, ok := bytes.CutPrefix(data, []byte("!<arch>\n"))
	if !ok {
		return nil, damaged
	}
	var objects []string
	const header = 60 // The name in 16 bytes, and the size in 10 at 48.
	for len(data) >= header {
		size, err := strconv.Atoi(strings.TrimSpace(string(data[48:58])))
		if err != nil || size < 0 || size > len(data)-header {
			return nil, damaged
		}
		member := data[header : header+size]
		// BSD's format, which llvm-ar writes for Mach-O, puts a name before the contents and its length here.
		if length, ok := strings.CutPrefix(strings.TrimSpace(string(data[:16])), "#1/"); ok {
			n, err := strconv.Atoi(length)
			if err != nil || n < 0 || n > size {
				return nil, damaged
			}
			member = member[n:]
		}
		// The others are the index and long names.
		if len(member) >= 4 && binary.LittleEndian.Uint32(member) == macho.Magic64 {
			object := filepath.Join(dir, strconv.Itoa(len(objects))+".o")
			if err := os.WriteFile(object, member, 0o600); err != nil {
				return nil, err
			}
			objects = append(objects, object)
		}
		// Members start at even offsets.
		data = data[min(header+size+size%2, len(data)):]
	}
	if len(objects) == 0 {
		return nil, damaged
	}
	return objects, nil
}
