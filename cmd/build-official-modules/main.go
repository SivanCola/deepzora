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
	var source, out, platform, arch, privateKeyPath, publicKeyOut string
	flag.StringVar(&source, "source", "official/modules", "directory of module definitions")
	flag.StringVar(&out, "out", "", "output repository directory")
	flag.StringVar(&platform, "platform", runtime.GOOS, "descriptor platform")
	flag.StringVar(&arch, "arch", runtime.GOARCH, "descriptor architecture")
	flag.StringVar(&privateKeyPath, "private-key", "", "optional unencrypted minisign secret key file; ephemeral key is generated when empty")
	flag.StringVar(&publicKeyOut, "public-key-out", "", "path to write the minisign public key text")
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
	entries, err := os.ReadDir(source)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	built := 0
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
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var spec moduleSpec
		if err := json.Unmarshal(specBytes, &spec); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", dir, err)
			os.Exit(1)
		}
		bundle, err := buildBundle(dir, spec)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", dir, err)
			os.Exit(1)
		}
		sum := sha256.Sum256(bundle)
		bundleName := fmt.Sprintf("%s-%s-%s-%s.tar.gz", spec.Name, spec.Version, strings.ToLower(platform), strings.ToLower(arch))
		if err := os.WriteFile(filepath.Join(out, bundleName), bundle, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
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
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		descBytes, err := json.MarshalIndent(desc, "", "  ")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		descBytes = append(descBytes, '\n')
		descName := strings.ReplaceAll(spec.ID, "/", "_") + ".artifact.json"
		if strings.HasPrefix(spec.ID, "official/") {
			descName = spec.Name + ".artifact.json"
		}
		if err := os.WriteFile(filepath.Join(out, descName), descBytes, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s %s digest=%s bundle=%s\n", desc.ID, desc.Version, desc.Digest, bundleName)
		built++
	}
	if built == 0 {
		fmt.Fprintln(os.Stderr, "no module definitions found")
		os.Exit(1)
	}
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
