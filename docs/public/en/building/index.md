---
title: Building
description: Build release packages for every target and find what to hand out.
group: Build and release
order: 80
---

## Build

```sh
nsgo build
```

`build` writes a release package for each target in `nsgo.yaml`'s `build.targets`.

- `-target` picks others; `all` means every target that needs only Go and Xcode.
- Experimental targets: `miniprogram` and [mini programs](mini-programs.md), `minigame` and [mini games](mini-games.md), and `harmonyos` for [HarmonyOS](harmonyos.md). `android_x64` needs an Android NDK.
- `-run` starts the build on this machine, or installs it on the device `-device` picks.

## What to hand out

Everything goes in `dist/releases`:

| In `dist/releases` | What |
| --- | --- |
| `*.dmg`, `*-setup.exe`, `*.deb`, `*.pkg.tar.gz`, `*.AppImage` | [Installers](installers.md) for macOS, Windows and Linux |
| `*.AppImage.zsync` | Delta update controls for AppImageUpdate and compatible launchers |
| `*-windows-<arch>.exe` | With `windows.portable`, the Windows executable alone, which [updates itself](publishing.md#windows-copies) where the user puts it |
| `*-ios.ipa`, `*-tvos.ipa`, `*-watchos.ipa`, `*.apk` | The iOS, tvOS, watchOS and Android packages, for the stores or devices |
| `*.pkg`, `*.msix`, `*.aab`, `*.flatpak`, `*.tar.gz` and `flatpak/` | A `store` build's [store packages](stores.md) |
| `install.sh`, `install.ps1` | Scripts installing the app from [GitHub releases](publishing.md#publish-on-github) |
| `appcast-<target>.xml` | The feeds apps built with NSGo 0.6 [update](publishing.md#updates) through |
| `nsgo-update.yaml` | The release's signed [update manifest](publishing.md#updates) of every target |
| `homebrew/<name>.rb`, `winget/` | Direct-release [Homebrew cask and winget manifests](publishing.md#channels) |
| `*-web.zip` | The site, to unpack and serve as it is |
| `miniprogram/<platform>/` | Each mini program's project, to upload from its developer tool |
| `minigame/<platform>/` | Each mini game's project, to upload from its developer tool |

Files are named `<name>-<version>-<system>-<arch>`, such as `hello-1.2.0-windows-x64-setup.exe`, each with a `.sha256` beside it. A build of another version empties the folder first.

The web build includes precompressed `.wasm.br` and `.wasm.gz`; see [Publishing on the web](../web.md) for how to serve them.

## iOS on Linux

Linux builds iOS packages too, with clang and lld of LLVM 16 or newer in place of Xcode:

```sh
sudo apt install clang lld  # on Ubuntu 24.04 or Debian 13
nsgo build -target ios
```

`nsgo doctor` tells what is missing. A share extension or a keyboard also needs `ar` of binutils, which Ubuntu and Debian install with clang. To install the package on devices, [sign it with rcodesign](signing.md#sign-ios-packages-on-linux). With `SDKROOT` naming an iPhoneOS SDK, such as one copied from a Mac's Xcode, the build compiles and links against it, and `Info.plist` names that SDK. It takes a Mac with Xcode to:

- build an app with in-app purchases, age ranges, widgets, Live Activities or asset packs, or, without `SDKROOT`, with a package that has C code of its own
- compile an Icon Composer `.icon` and give the launch screen a color or image: `nsgo icon` on a Mac compiles them into [`icon.apple_catalog`](configuration.md#icons), which Linux builds then ship; without it, set `icon.png` or `icon.svg` too
- upload to the App Store without `icon.apple_catalog`, as it wants the icon as Xcode compiles it
- build for the simulator, tvOS or watchOS, or run the app with `nsgo dev`

## Pinned packaging downloads

`nsgo fetch -target linux_x64,macos_arm64,windows_x64` lists the files `build` downloads to package, with their URLs and checksums. Given an app's directory, as in `nsgo fetch -target ios .`, it also lists the [native files of the app's libraries](../libraries.md#libraries-from-go-packages). For offline CI, put them in a folder under the listed names and point `NSGO_DOWNLOADS_DIR` at it. This does not cover Go modules.

In GitHub Actions, [setup-nsgo](https://github.com/nsgo-dev/setup-nsgo) with `fetch: linux_x64,macos_arm64,windows_x64` downloads them into `NSGO_DOWNLOADS_DIR`, checks their pins and caches them.

## Terminal

`nsgo dev -target tui` runs the app in a terminal, and `nsgo build -target tui_macos_arm64` (or another `tui_` target) builds a console executable. A cell is 8 by 16 points. Text, borders, scrolling, wheel listeners, focus, editing, animations, alerts, context menus and registered `core.TerminalRenderer` native components work; canvases draw in braille dots and images in half blocks, while videos, web views and unregistered native components keep their box and show their accessibility label. While `dev` owns the terminal, logs go to `.nsgo/tui.log`. See `examples/tui`.

## License notices

`build` puts `THIRD_PARTY_NOTICES.txt` in the package, with the licenses of everything the app links. `core.ThirdPartyNotices()` returns it, for a credits screen.

An unknown license fails the build and a copyleft one warns. Change the rules, allow a module you reviewed, or append notices for bundled non-Go assets (3D models, textures, fonts, audio) via `licenses.notices`:

```yaml
licenses:
  unknown: error
  copyleft: warn
  allow: [example.org/reviewed-module]
  notices:
    - path: THIRD_PARTY_NOTICES.md
    - name: Fox model
      license: CC-BY-4.0
      author: Example Studio
      source: https://example.com/fox
```

A `path`-only entry appends that project-relative file verbatim; a structured entry takes `name` and `license` with optional `author`, `source`, `text` and `path`. Extra notices are deduplicated, appended after Go module notices on every target, and fail the build if a referenced file is missing or outside the project.

`nsgo licenses` writes the same notices without building, for builds that compile the app with plain `go build` (such as a Nix package). It collects them for `-target` as a release build would (by default the desktop target that `GOOS` and `GOARCH` name, as a plain `go build` there would build), applies the same license policy, and writes the text with `-o FILE` (standard output without `-o`) and/or an overlay with `-overlay DIR`: `DIR/zz_nsgo_notices.go` and `DIR/overlay.json`, so `go build -overlay DIR/overlay.json` links the notices into `core.ThirdPartyNotices()`. The directory must be outside the app package.

Go code copied into the app's module by hand, such as a forked library, is first party unless its directory holds `nsgo-vendor.yaml`. Then the directory and its subpackages get a section of their own, labeled `<import path>, copied from <module> <version>` (with ` via <source>` when `source` is set), and the license policy applies to them as to a dependency; `licenses.allow` takes the directory's import path. `base`, `paths` (module directory to directory relative to the record) and `excluded` record how to sync the copy; nsgo only validates them.

```yaml
version: 1
module: go.mau.fi/gomuks
module_version: v0.0.0-20261213210920-89c56ff8f79c
source: github.com/crychic-dev/gomuks
base: c6e34f5f84242f649fedf32938e448fd2475f94f
paths:
  pkg/hicli: .
  pkg/slidingsync: slidingsync
excluded:
  - pkg/hicli/hitest
```

## Embed in another app

`-embed` packages the app for your own iOS or Android app, as an XCFramework or AAR. See [Embedding](../embedding.md).
