// Command build-official-modules packages the declarative official module
// resources under official/modules into signed plugincenter artifacts.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/plugincenter"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

type moduleSpec struct {
	ID            string                    `json:"id"`
	Name          string                    `json:"name"`
	Version       string                    `json:"version"`
	Description   string                    `json:"description"`
	EngineVersion string                    `json:"engineVersion,omitempty"`
	Dependencies  []plugincenter.Dependency `json:"dependencies,omitempty"`
}

func main() {
	var source, out, platform, arch, privateKeyPath, publicKeyOut, indexOut string
	flag.StringVar(&source, "source", "official/modules", "directory of module definitions")
	flag.StringVar(&out, "out", "", "output repository directory")
	flag.StringVar(&platform, "platform", runtime.GOOS, "descriptor platform")
	flag.StringVar(&arch, "arch", runtime.GOARCH, "descriptor architecture")
	flag.StringVar(&privateKeyPath, "private-key", "", "optional unencrypted minisign secret key file; ephemeral key is generated when empty")
	flag.StringVar(&publicKeyOut, "public-key-out", "", "path to write the minisign public key text")
	flag.StringVar(&indexOut, "index-out", "", "optional path to write the HTTP repository descriptor index JSON")
	flag.Parse()
	if strings.TrimSpace(out) == "" {
		fmt.Fprintln(os.Stderr, "usage: build-official-modules --out <dir> [--source official/modules] [--platform os] [--arch arch] [--private-key key.file] [--public-key-out key.pub]")
		os.Exit(2)
	}
	pub, priv, err := loadOrGenerateKey(privateKeyPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if publicKeyOut != "" {
		if err := os.MkdirAll(filepath.Dir(publicKeyOut), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(publicKeyOut, []byte(pub.String()+"\n"), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	descriptors, err := buildOfficialModules(source, out, platform, arch, priv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, desc := range descriptors {
		fmt.Printf("%s %s digest=%s bundle=%s\n", desc.ID, desc.Version, desc.Digest, desc.BundleURL)
	}
	if strings.TrimSpace(indexOut) != "" {
		if err := writeOfficialIndex(indexOut, descriptors); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func buildOfficialModules(source, out, platform, arch string, priv minisign.PrivateKey) ([]plugincenter.Descriptor, error) {
	entries, err := os.ReadDir(source)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	descriptors := make([]plugincenter.Descriptor, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(source, entry.Name())
		specBytes, err := os.ReadFile(filepath.Join(dir, "module.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var spec moduleSpec
		if err := json.Unmarshal(specBytes, &spec); err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		bundle, err := buildBundle(dir, spec)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		sum := sha256.Sum256(bundle)
		bundleName := fmt.Sprintf("%s-%s-%s-%s.tar.gz", spec.Name, spec.Version, strings.ToLower(platform), strings.ToLower(arch))
		if err := os.WriteFile(filepath.Join(out, bundleName), bundle, 0o644); err != nil {
			return nil, err
		}
		desc := plugincenter.Descriptor{
			SchemaVersion: plugincenter.DescriptorSchemaVersion,
			ID:            spec.ID,
			Name:          spec.Name,
			Version:       spec.Version,
			Description:   spec.Description,
			Platform:      platform,
			Arch:          arch,
			EngineVersion: spec.EngineVersion,
			HostProtocol:  plugincenter.DefaultHostProtocol,
			Digest:        "sha256:" + hex.EncodeToString(sum[:]),
			BundleURL:     bundleName,
			Dependencies:  spec.Dependencies,
		}
		if err := plugincenter.SignDescriptor(priv, &desc); err != nil {
			return nil, err
		}
		descBytes, err := json.MarshalIndent(desc, "", "  ")
		if err != nil {
			return nil, err
		}
		descBytes = append(descBytes, '\n')
		descName := strings.ReplaceAll(spec.ID, "/", "_") + ".artifact.json"
		if strings.HasPrefix(spec.ID, "official/") {
			descName = spec.Name + ".artifact.json"
		}
		if err := os.WriteFile(filepath.Join(out, descName), descBytes, 0o644); err != nil {
			return nil, err
		}
		descriptors = append(descriptors, desc)
	}
	if len(descriptors) == 0 {
		return nil, fmt.Errorf("no module definitions found")
	}
	return descriptors, nil
}

type officialRepositoryIndex struct {
	SchemaVersion int                       `json:"schemaVersion"`
	Artifacts     []plugincenter.Descriptor `json:"artifacts"`
}

// writeOfficialIndex writes the deterministic descriptor index consumed by
// plugincenter.HTTPRepository. Bundle URLs stay relative to the index URL.
func writeOfficialIndex(path string, descriptors []plugincenter.Descriptor) error {
	index := officialRepositoryIndex{SchemaVersion: 1, Artifacts: append([]plugincenter.Descriptor(nil), descriptors...)}
	sort.Slice(index.Artifacts, func(i, j int) bool {
		a, b := index.Artifacts[i], index.Artifacts[j]
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		return a.Arch < b.Arch
	})
	seen := map[string]bool{}
	for _, desc := range index.Artifacts {
		key := desc.ID + "\x00" + desc.Version + "\x00" + desc.Platform + "\x00" + desc.Arch
		if seen[key] {
			return fmt.Errorf("plugincenter: duplicate artifact %s@%s for %s/%s", desc.ID, desc.Version, desc.Platform, desc.Arch)
		}
		seen[key] = true
	}
	encoded, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o644)
}

func loadOrGenerateKey(path string) (minisign.PublicKey, minisign.PrivateKey, error) {
	if strings.TrimSpace(path) != "" {
		priv, err := minisign.PrivateKeyFromFile("", path)
		if err != nil {
			return minisign.PublicKey{}, minisign.PrivateKey{}, err
		}
		pub, ok := priv.Public().(minisign.PublicKey)
		if !ok {
			return minisign.PublicKey{}, minisign.PrivateKey{}, fmt.Errorf("private key did not expose a minisign public key")
		}
		return pub, priv, nil
	}
	pub, priv, err := minisign.GenerateEdDSAKey(rand.Reader)
	return pub, priv, err
}

func buildBundle(dir string, spec moduleSpec) ([]byte, error) {
	if spec.ID == "" || spec.Name == "" || spec.Version == "" {
		return nil, fmt.Errorf("module.json requires id, name, version")
	}
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "module.json" {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = body
		return nil
	})
	if err != nil {
		return nil, err
	}
	manifest := map[string]any{
		"apiVersion":  pluginpkg.ManifestAPIVersionV2,
		"name":        spec.Name,
		"version":     spec.Version,
		"description": spec.Description,
	}
	if hasDir(files, "skills/") {
		manifest["contributes"] = map[string]any{"skills": []string{"skills"}}
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	files[pluginpkg.NativeManifest] = append(manifestBytes, '\n')
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	gz.Header.ModTime = time.Unix(0, 0).UTC()
	gz.Header.OS = 255
	tw := tar.NewWriter(gz)
	for _, name := range names {
		body := files[name]
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), ModTime: time.Unix(0, 0).UTC(), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(body); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func hasDir(files map[string][]byte, prefix string) bool {
	for name := range files {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

var _ io.Writer = (*bytes.Buffer)(nil)
