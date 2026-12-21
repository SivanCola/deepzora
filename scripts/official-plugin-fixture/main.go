// Command official-plugin-fixture writes a temporary signed offline official
// plugin repository for the Electron plugin-center scenario. It uses an
// ephemeral Ed25519 minisign key and prints the public key plus descriptor
// metadata as JSON; no production key or network access is involved.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/plugincenter"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 || (len(os.Args) == 3 && os.Args[2] != "resource-only") {
		fmt.Fprintln(os.Stderr, "usage: official-plugin-fixture <output-dir> [resource-only]")
		os.Exit(2)
	}
	outDir := os.Args[1]
	resourceOnly := len(os.Args) == 3
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	pub, priv, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	pubText, err := pub.MarshalText()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	const (
		id      = "official/demo"
		name    = "official-demo"
		version = "1.0.0"
	)
	manifestFields := map[string]any{
		"apiVersion":  pluginpkg.ManifestAPIVersionV2,
		"name":        name,
		"version":     version,
		"description": "Electron official plugin center fixture",
		"contributes": map[string]any{"skills": []string{"skills"}},
	}
	if !resourceOnly {
		manifestFields["runtime"] = map[string]any{
			"command":      "${DEEPZORA_PLUGIN_ROOT}/bin/runner",
			"args":         []string{"--serve"},
			"required":     true,
			"intercepts":   []string{"tool.before"},
			"capabilities": []string{"interceptors"},
		}
	}
	manifest, err := json.Marshal(manifestFields)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	files := map[string]struct {
		body string
		mode int64
	}{
		pluginpkg.NativeManifest: {string(manifest), 0o644},
		"skills/demo/SKILL.md":   {"---\nname: demo\ndescription: demo skill\n---\nUse demo.\n", 0o644},
	}
	if !resourceOnly {
		files["bin/runner"] = struct {
			body string
			mode int64
		}{"#!/bin/sh\necho runner\n", 0o755}
	}
	names := make([]string, 0, len(files))
	for path := range files {
		names = append(names, path)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, path := range names {
		file := files[path]
		data := []byte(file.body)
		if err := tw.WriteHeader(&tar.Header{Name: path, Mode: file.mode, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if _, err := tw.Write(data); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := tw.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := gz.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bundle := buf.Bytes()
	sum := sha256.Sum256(bundle)
	bundleURL := name + "-" + version + ".tar.gz"
	desc := plugincenter.Descriptor{
		SchemaVersion: 1,
		ID:            id,
		Name:          name,
		Version:       version,
		Description:   "Electron official plugin center fixture",
		Platform:      runtime.GOOS,
		Arch:          runtime.GOARCH,
		HostProtocol:  plugincenter.DefaultHostProtocol,
		Digest:        "sha256:" + hex.EncodeToString(sum[:]),
		BundleURL:     bundleURL,
	}
	if err := plugincenter.SignDescriptor(priv, &desc); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rawDesc, err := json.Marshal(desc)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	descriptorPath := filepath.Join(outDir, name+".artifact.json")
	bundlePath := filepath.Join(outDir, bundleURL)
	if err := os.WriteFile(descriptorPath, rawDesc, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(bundlePath, bundle, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	result := map[string]any{
		"publicKey":      string(pubText),
		"repoDir":        outDir,
		"descriptorPath": descriptorPath,
		"bundlePath":     bundlePath,
		"bundleURL":      bundleURL,
		"id":             id,
		"name":           name,
		"version":        version,
		"digest":         desc.Digest,
		"platform":       runtime.GOOS,
		"arch":           runtime.GOARCH,
		"bundleBytes":    len(bundle),
		"resourceOnly":   resourceOnly,
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(encoded))
}
