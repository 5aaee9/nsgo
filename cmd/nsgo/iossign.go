package main

// Signing device builds. A Mac signs with codesign and its keychain's identities; elsewhere rcodesign signs with the key of the provisioning profile's certificate, read from NSGO_APPLE_CERTIFICATE or from what nsgo sign created.

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
)

// signDeviceBundle signs an app, extension or framework for devices with identity, claiming the entitlements in the file ents unless ents is empty. The code inside the bundle is signed before it.
func signDeviceBundle(ctx context.Context, bundle, identity, ents string) error {
	if withXcode(ctx) {
		args := []string{"--force", "--sign", identity}
		if ents != "" {
			args = append(args, "--entitlements", ents, "--generate-entitlement-der")
		}
		return run(ctx, "codesign", append(args, bundle)...)
	}
	key, err := appleSigningKey([]string{identity})
	if err != nil {
		return err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key.Private)
	if err != nil {
		return err
	}
	// The key goes over stdin, so that it is never on disk or in the process list.
	id := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: key.Cert.Raw})...)
	// Naming a configuration file keeps the user's own from changing the signature.
	args := []string{"sign", "--config-file", os.DevNull, "--pem-file", "/dev/stdin", "--timestamp-url", "none", "--shallow"}
	if ents != "" {
		args = append(args, "--entitlements-xml-file", ents)
	}
	args = append(args, bundle)
	out, err := execute(ctx, processCommand{name: "rcodesign", args: args, stdin: bytes.NewReader(id), output: captureCombined})
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("signing an iOS app without a Mac needs rcodesign: install it from https://github.com/indygreg/apple-platform-rs/releases")
	}
	if err != nil {
		return fmt.Errorf("rcodesign %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return nil
}

// appleSigningKey finds the key of one of the certificates whose SHA-1s are given: NSGO_APPLE_CERTIFICATE's when it is set, else one nsgo sign created and keeps in its cache.
func appleSigningKey(certs []string) (*apk.Key, error) {
	if p12 := strings.TrimSpace(os.Getenv(appleCertEnv)); p12 != "" {
		key, err := loadApplePKCS12(p12, os.Getenv(appleCertPasswordEnv))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", appleCertEnv, err)
		}
		if !slices.Contains(certs, certSHA1Hex(key.Cert.Raw)) {
			return nil, fmt.Errorf("the provisioning profile does not list %s's certificate, %s", appleCertEnv, key.Cert.Subject.CommonName)
		}
		return key, nil
	}
	dir, err := appleSigningCacheDir("")
	if err != nil {
		return nil, err
	}
	created, _ := filepath.Glob(filepath.Join(dir, "certificates", "*.cer"))
	for _, path := range created {
		der, err := os.ReadFile(path)
		if err != nil || !slices.Contains(certs, certSHA1Hex(der)) {
			continue
		}
		return readCreatedCertificate(der, strings.TrimSuffix(path, ".cer")+".key")
	}
	return nil, fmt.Errorf("signing an iOS app without a Mac needs the key of a certificate in the provisioning profile: set %s to its .p12 file and %s to the password", appleCertEnv, appleCertPasswordEnv)
}

// readCreatedCertificate reads the key createCertificateFromCSR saved for the certificate der.
func readCreatedCertificate(der []byte, keyPath string) (*apk.Key, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("%s holds no PEM key", keyPath)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", keyPath, err)
	}
	private, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s holds %T, not an RSA key", keyPath, parsed)
	}
	return &apk.Key{Private: private, Cert: cert}, nil
}
