package main

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeRcodesign logs what it signs to the directory LOG, in order in calls, and keeps for each bundle the key, certificate and entitlements it was given.
const fakeRcodesign = `ents= last=
for arg; do
	[ "$last" = --entitlements-xml-file ] && ents=$arg
	last=$arg
done
name=${last##*/}
echo "$name $*" >>"$LOG/calls"
cat >"$LOG/$name.pem"
[ -z "$ents" ] || cat "$ents" >"$LOG/$name.plist"
`

// Off a Mac, rcodesign signs a device build from the inside out with a certificate the provisioning profile lists, whose key it reads from stdin.
func TestSignForDevicesWithoutKeychain(t *testing.T) {
	setMacHost(t, false)
	p12, err := filepath.Abs(filepath.Join("apk", "testdata", "modern.p12"))
	if err != nil {
		t.Fatal(err)
	}
	fromEnv, err := loadApplePKCS12(p12, "secret123")
	if err != nil {
		t.Fatal(err)
	}
	createdKey, created := testSelfSignedCert(t, "Apple Development: Created", 7)
	_, unrelated := testSelfSignedCert(t, "Apple Development: Unrelated", 8)

	// sign signs an app with a framework and a share extension, whose profiles list certs, and returns where fakeRcodesign logged it.
	sign := func(t *testing.T, tools map[string]string, certs ...*x509.Certificate) (string, *project, string, error) {
		t.Helper()
		dir := t.TempDir()
		p := &project{Name: "App", ID: "dev.example.app"}
		app := filepath.Join(dir, "App.app")
		for _, bundle := range []string{filepath.Join(app, "Frameworks", "Fixture.framework"), iosSharePath(app)} {
			if err := os.MkdirAll(bundle, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		profile := func(id string) string {
			path := filepath.Join(dir, id+".mobileprovision")
			var ders []any
			for _, cert := range certs {
				ders = append(ders, cert.Raw)
			}
			data := encodePlist(map[string]any{
				"DeveloperCertificates": ders,
				"Entitlements":          map[string]any{"application-identifier": "TEAM." + id, "com.apple.security.application-groups": []any{p.appGroup()}},
			})
			if err := os.WriteFile(path, buildTestCMSDefinite(data), 0o600); err != nil {
				t.Fatal(err)
			}
			return path
		}
		p.Sign.Profile, p.Sign.ShareProfile = profile(p.ID), profile(p.ID+".share")
		// An identity in a Mac's keychain, which there is none of here.
		p.Sign.Identity = "Apple Distribution: Example"
		log := t.TempDir()
		t.Setenv("LOG", log)
		fakeTools(t, false, tools)
		return log, p, app, signForStore(t.Context(), p, iOS, app)
	}
	rcodesign := map[string]string{"rcodesign": fakeRcodesign}

	t.Run("environment", func(t *testing.T) {
		useCacheDir(t)
		t.Setenv(appleCertEnv, p12)
		t.Setenv(appleCertPasswordEnv, "secret123")
		log, p, app, err := sign(t, rcodesign, unrelated, fromEnv.Cert)
		if err != nil {
			t.Fatal(err)
		}
		calls, err := os.ReadFile(filepath.Join(log, "calls"))
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		for line := range strings.Lines(string(calls)) {
			name, args, _ := strings.Cut(strings.TrimSpace(line), " ")
			order = append(order, name)
			if want := "sign --config-file " + os.DevNull + " --pem-file /dev/stdin --timestamp-url none --shallow "; !strings.HasPrefix(args, want) {
				t.Errorf("rcodesign %s, want %s…", args, want)
			}
			checkPEM(t, filepath.Join(log, name+".pem"), fromEnv.Private, fromEnv.Cert)
		}
		if want := []string{"Fixture.framework", filepath.Base(iosSharePath(app)), "App.app"}; !slices.Equal(order, want) {
			t.Errorf("signed %q, want %q", order, want)
		}
		if _, err := os.Stat(filepath.Join(log, "Fixture.framework.plist")); err == nil {
			t.Error("the framework claims entitlements")
		}
		for name, id := range map[string]string{"App.app": p.ID, filepath.Base(iosSharePath(app)): p.ID + ".share"} {
			data, err := os.ReadFile(filepath.Join(log, name+".plist"))
			if err != nil {
				t.Fatal(err)
			}
			ents, err := decodePlist(data)
			if err != nil || ents.(map[string]any)["application-identifier"] != "TEAM."+id {
				t.Errorf("%s claims %v, %v", name, ents, err)
			}
		}
		if _, err := os.Stat(filepath.Join(app, "embedded.mobileprovision")); err != nil {
			t.Error(err)
		}
	})
	t.Run("created by nsgo sign", func(t *testing.T) {
		useCacheDir(t)
		t.Setenv(appleCertEnv, "")
		cache, err := appleSigningCacheDir("")
		if err != nil {
			t.Fatal(err)
		}
		key, err := x509.MarshalPKCS8PrivateKey(createdKey)
		if err != nil {
			t.Fatal(err)
		}
		writeFiles(t, filepath.Join(cache, "certificates"), map[string]string{
			"distribution-OLD.cer": string(unrelated.Raw),
			"distribution-NEW.cer": string(created.Raw),
			"distribution-NEW.key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})),
		})
		log, _, _, err := sign(t, rcodesign, created)
		if err != nil {
			t.Fatal(err)
		}
		checkPEM(t, filepath.Join(log, "App.app.pem"), createdKey, created)
	})
	t.Run("other certificate", func(t *testing.T) {
		useCacheDir(t)
		t.Setenv(appleCertEnv, p12)
		t.Setenv(appleCertPasswordEnv, "secret123")
		log, _, app, err := sign(t, rcodesign, unrelated)
		if err == nil || !strings.Contains(err.Error(), "does not list "+appleCertEnv+"'s certificate, NSGo Test") {
			t.Errorf("sign: %v", err)
		}
		if _, err := os.Stat(filepath.Join(log, "calls")); err == nil {
			t.Error("signed with a certificate the profile does not list")
		}
		if _, err := os.Stat(filepath.Join(app, "embedded.mobileprovision")); err == nil {
			t.Error("embedded the profile in an app it did not sign")
		}
	})
	t.Run("no certificate", func(t *testing.T) {
		useCacheDir(t)
		t.Setenv(appleCertEnv, "")
		if _, _, _, err := sign(t, rcodesign, unrelated); err == nil || !strings.Contains(err.Error(), "set "+appleCertEnv+" to its .p12 file") {
			t.Errorf("sign: %v", err)
		}
	})
	t.Run("no rcodesign", func(t *testing.T) {
		useCacheDir(t)
		t.Setenv(appleCertEnv, p12)
		t.Setenv(appleCertPasswordEnv, "secret123")
		t.Setenv("PATH", t.TempDir())
		if _, _, _, err := sign(t, nil, fromEnv.Cert); err == nil || !strings.Contains(err.Error(), "needs rcodesign: install it") {
			t.Errorf("sign: %v", err)
		}
	})
}

// checkPEM fails unless the file at path holds key and cert, in the PEM form rcodesign reads.
func checkPEM(t *testing.T, path string, key *rsa.PrivateKey, cert *x509.Certificate) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	first, rest := pem.Decode(data)
	second, _ := pem.Decode(rest)
	if first == nil || second == nil || first.Type != "PRIVATE KEY" || second.Type != "CERTIFICATE" {
		t.Fatalf("%s holds no key and certificate:\n%s", filepath.Base(path), data)
	}
	if got, err := x509.ParsePKCS8PrivateKey(first.Bytes); err != nil || !key.Equal(got) {
		t.Errorf("%s holds another key, %v", filepath.Base(path), err)
	}
	if got, err := x509.ParseCertificate(second.Bytes); err != nil || !cert.Equal(got) {
		t.Errorf("%s holds another certificate, %v", filepath.Base(path), err)
	}
}

// With -sign - and no profile, an iOS device build is signed ad hoc, from the inside out, without a key, its app and share extension claiming the app group they share, for sideloaders to register.
func TestSignIOSAdHoc(t *testing.T) {
	setMacHost(t, false)
	dir := t.TempDir()
	p := &project{Name: "App", ID: "dev.example.app"}
	p.Apple.ShareTypes = []string{"public.url"}
	p.Sign.Identity = "-"
	app := filepath.Join(dir, "App.app")
	for _, bundle := range []string{filepath.Join(app, "Frameworks", "Fixture.framework"), iosSharePath(app)} {
		if err := os.MkdirAll(bundle, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	log := t.TempDir()
	t.Setenv("LOG", log)
	fakeTools(t, false, map[string]string{"rcodesign": fakeRcodesign})
	if err := signForStore(t.Context(), p, iOS, app); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(log, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Split(strings.TrimSpace(string(data)), "\n")
	var order []string
	for _, call := range calls {
		if strings.Contains(call, "--pem-file") {
			t.Errorf("signed with a key: %s", call)
		}
		order = append(order, strings.Fields(call)[0])
	}
	if want := []string{"Fixture.framework", filepath.Base(iosSharePath(app)), "App.app"}; !slices.Equal(order, want) {
		t.Errorf("signed %q, want %q", order, want)
	}
	for _, name := range []string{filepath.Base(iosSharePath(app)), "App.app"} {
		ents := readPlist(t, filepath.Join(log, name+".plist"))
		if groups, _ := ents["com.apple.security.application-groups"].([]any); !slices.Equal(groups, []any{p.appGroup()}) || len(ents) != 1 {
			t.Errorf("%s claims %v, want only the app group %s", name, ents, p.appGroup())
		}
	}
	if _, err := os.Stat(filepath.Join(app, "embedded.mobileprovision")); err == nil {
		t.Error("an ad hoc build embeds a provisioning profile")
	}

	// Without -sign -, the build stays unsigned.
	p.Sign.Identity = ""
	os.Remove(filepath.Join(log, "calls"))
	if err := signForStore(t.Context(), p, iOS, app); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(log, "calls")); err == nil {
		t.Error("an unsigned build was signed")
	}
}
