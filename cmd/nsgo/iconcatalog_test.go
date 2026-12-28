package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeActoolContext stands in for Xcode, whose actool compiles a catalog of the bytes it returns and names it AppIcon. compiles counts the catalogs it compiled.
func fakeActoolContext(t *testing.T, catalog string, compiles *int) context.Context {
	t.Helper()
	isolateIconCache(t)
	return withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		if strings.Join(cmd.args, " ") == "actool --version" {
			return actoolVersionPlist("27.3"), nil
		}
		if len(cmd.args) < 2 || cmd.args[0] != "actool" || cmd.args[1] != "--compile" {
			t.Fatalf("unexpected xcrun args: %q", cmd.args)
		}
		*compiles++
		files := actoolArg(cmd.args, "--compile")
		if err := writeDir(files, map[string][]byte{"Assets.car": []byte(catalog), "AppIcon60x60@2x.png": []byte("png")}); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(actoolArg(cmd.args, "--output-partial-info-plist"), encodePlist(map[string]any{"CFBundleIcons": map[string]any{"CFBundlePrimaryIcon": map[string]any{"CFBundleIconName": "AppIcon"}}}), 0o644)
	})
}

// iconComposerProject is an app with an Icon Composer icon, whose catalog icon.apple_catalog names.
func iconComposerProject(t *testing.T) *project {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"assets/AppIcon.icon/icon.json": "{}", "assets/AppIcon.icon/Assets/icon.svg": "<svg/>"})
	p := &project{Dir: dir, Name: "App", ID: "dev.example.app"}
	p.Icon.Apple = filepath.Join(dir, "assets", "AppIcon.icon")
	p.Icon.AppleCatalog = filepath.Join(dir, "assets", "AppIcon.catalog")
	return p
}

// A catalog nsgo icon compiled on a Mac goes into the bundles built without Xcode, as long as the app's icon and devices stay as they were.
func TestIOSCatalogWithoutXcode(t *testing.T) {
	p := iconComposerProject(t)
	compiles := 0
	if err := compileIOSCatalog(fakeActoolContext(t, "catalog", &compiles), p, p.Icon.AppleCatalog); err != nil {
		t.Fatal(err)
	}
	if compiles != 1 {
		t.Fatalf("actool compiled %d catalogs, want 1", compiles)
	}
	// A Mac's Finder leaves these, which no other checkout has.
	writeFiles(t, p.Icon.Apple, map[string]string{".DS_Store": "finder"})

	setMacHost(t, false)
	ctx := t.Context()
	app := t.TempDir()
	plist, err := writeIOSAssets(ctx, p, iOS, app, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plist, "<key>CFBundleIconName</key>") {
		t.Errorf("Info.plist entries %q name no icon", plist)
	}
	if data, err := os.ReadFile(filepath.Join(app, "Assets.car")); err != nil || string(data) != "catalog" {
		t.Errorf("the bundle's catalog is %q, %v", data, err)
	}

	p.Apple.Info = map[string]any{"MinimumOSVersion": "17.0"}
	if _, err := writeIOSAssets(ctx, p, iOS, t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "run nsgo icon on a Mac") {
		t.Errorf("for another minimum iOS version: %v", err)
	}
	p.Apple.Info = nil
	writeFiles(t, p.Icon.Apple, map[string]string{"icon.json": "{\"fill\": \"automatic\"}"})
	if _, err := writeIOSAssets(ctx, p, iOS, t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "compiled from another icon") {
		t.Errorf("for another icon: %v", err)
	}
	p.Icon.AppleCatalog = t.TempDir()
	if _, err := writeIOSAssets(ctx, p, iOS, t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "run nsgo icon on a Mac to compile it") {
		t.Errorf("without a catalog: %v", err)
	}
}

// nsgo icon replaces a catalog it compiled, and leaves any other folder alone.
func TestCompileIOSCatalogReplacesOnlyItsOwn(t *testing.T) {
	p := iconComposerProject(t)
	compiles := 0
	ctx := fakeActoolContext(t, "first", &compiles)
	if err := compileIOSCatalog(ctx, p, p.Icon.AppleCatalog); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, p.Icon.Apple, map[string]string{"icon.json": "{\"fill\": \"automatic\"}"})
	if err := compileIOSCatalog(ctx, p, p.Icon.AppleCatalog); err != nil {
		t.Fatal(err)
	}
	if compiles != 2 {
		t.Errorf("actool compiled %d catalogs, want 2", compiles)
	}
	other := t.TempDir()
	writeFiles(t, other, map[string]string{"notes.txt": "mine"})
	if err := compileIOSCatalog(ctx, p, other); err == nil || !strings.Contains(err.Error(), "did not write") {
		t.Errorf("into a folder of other files: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(other, "notes.txt")); err != nil || string(data) != "mine" {
		t.Errorf("the folder's file is %q, %v", data, err)
	}
}

func TestIconCommandNeedsXcode(t *testing.T) {
	setMacHost(t, false)
	if err := iconCommand(t.Context(), t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "run it on a Mac") {
		t.Errorf("iconCommand: %v", err)
	}
}
