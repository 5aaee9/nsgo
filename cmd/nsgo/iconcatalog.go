package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// An app's icon and launch screen reach an iPhone or iPad as an asset catalog, which only Xcode's actool compiles. icon.apple_catalog keeps one that nsgo icon compiled on a Mac, so builds without actool, such as on Linux, ship the same catalog. A stamp names what it was compiled from, and such a build fails once the icon, the launch screen or the devices and minimum iOS version it is for change.

// iosCatalogStamp is the file in icon.apple_catalog that names what the catalog was compiled from: assetsDigest of actool's arguments and inputs, without actool's version, in hex.
const iosCatalogStamp = "nsgo-catalog.sha256"

// iosCatalogDigest returns the digest iosCatalogStamp holds for the catalog actool compiles for p's devices on platform from minimum on, and its inputs, written under tmp, with the icon's name.
func iosCatalogDigest(p *project, tmp, platform, minimum string, idioms []string) (string, []string, string, error) {
	inputs, name, err := p.iosAssetInputs(tmp)
	if err != nil {
		return "", nil, "", err
	}
	if len(inputs) == 0 {
		return "", nil, "", errors.New("the app has no icon or launch screen to compile")
	}
	sum, err := assetsDigest("", actoolArgs(name, platform, minimum, idioms), inputs)
	return hex.EncodeToString(sum), inputs, name, err
}

// writeIOSCatalog puts icon.apple_catalog into an iOS bundle and returns the Info.plist entries naming its icon. It fails unless the catalog is the one actool compiles from the app's icon and launch screen now.
func writeIOSCatalog(p *project, app, platform, minimum string, idioms []string) (string, error) {
	catalog := p.Icon.AppleCatalog
	tmp, err := os.MkdirTemp("", "nsgo-assets-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	digest, _, _, err := iosCatalogDigest(p, tmp, platform, minimum, idioms)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(catalog, iosCatalogStamp))
	if err != nil {
		return "", fmt.Errorf("icon.apple_catalog: %w; run nsgo icon on a Mac to compile it", err)
	}
	if string(bytes.TrimSpace(data)) != digest {
		return "", fmt.Errorf("icon.apple_catalog %s was compiled from another icon or launch screen, or for other devices or minimum iOS version; run nsgo icon on a Mac to compile it again", rel(catalog))
	}
	data, err = os.ReadFile(filepath.Join(catalog, "Info.plist"))
	if err != nil {
		return "", err
	}
	return plistEntries(string(data)), copyAssetFiles(filepath.Join(catalog, "files"), app)
}

// iconCommand compiles the iOS asset catalog of the app in dir into out, else icon.apple_catalog (compileIOSCatalog).
func iconCommand(ctx context.Context, dir, out string) error {
	if !withXcode(ctx) {
		return errors.New("nsgo icon compiles with Xcode's actool: run it on a Mac")
	}
	p, err := load(dir)
	if err != nil {
		return err
	}
	if out == "" && p.Icon.AppleCatalog == "" {
		return errors.New("set icon.apple_catalog in nsgo.yaml, or give -o")
	}
	out, err = filepath.Abs(cmp.Or(out, p.Icon.AppleCatalog))
	if err != nil {
		return err
	}
	return compileIOSCatalog(ctx, p, out)
}

// compileIOSCatalog compiles p's iOS asset catalog with Xcode's actool into out: the files actool writes into a bundle under files, an Info.plist with the entries naming the icon, and iosCatalogStamp. It replaces only a folder it wrote before.
func compileIOSCatalog(ctx context.Context, p *project, out string) error {
	if entries, err := os.ReadDir(out); err == nil && len(entries) > 0 {
		if _, err := os.Stat(filepath.Join(out, iosCatalogStamp)); err != nil {
			return fmt.Errorf("%s holds files nsgo icon did not write", rel(out))
		}
	}
	minimum, err := p.appleMinimum(iOS)
	if err != nil {
		return err
	}
	_, idioms := p.appleDevices(iOS)
	tmp, err := os.MkdirTemp("", "nsgo-assets-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	digest, inputs, name, err := iosCatalogDigest(p, tmp, iOS.sdk, minimum, idioms)
	if err != nil {
		return err
	}
	version, err := actoolVersion(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(out), ".nsgo-icon-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	plist, err := compileAssetsWith(ctx, version, inputs, name, filepath.Join(staging, "files"), iOS.sdk, minimum, idioms)
	if err != nil {
		return err
	}
	if err := writeDir(staging, map[string][]byte{
		"Info.plist": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	` + plist + `
</dict>
</plist>
`),
		iosCatalogStamp: []byte(digest + "\n"),
	}); err != nil {
		return err
	}
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	return os.Rename(staging, out)
}
