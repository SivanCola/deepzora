package plugincenter

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
	"github.com/SivanCola/deepzora/internal/secrets"
)

const (
	maxArtifactFiles  = 10000
	maxExtractedBytes = 256 << 20
)

// extractBundle unpacks a verified tar.gz artifact into a fresh destination
// directory. Path traversal, links, devices, duplicate entries, and oversized
// bundles fail closed.
func extractBundle(data []byte, dest string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("plugincenter: open bundle: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	files := 0
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("plugincenter: read bundle: %w", err)
		}
		name := strings.TrimSpace(hdr.Name)
		if name == "" || name == "." {
			continue
		}
		name = strings.ReplaceAll(name, "\\", "/")
		if strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
			return fmt.Errorf("plugincenter: absolute bundle path %q", hdr.Name)
		}
		clean := filepath.Clean(filepath.FromSlash(name))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("plugincenter: bundle path escapes root: %q", hdr.Name)
		}
		if seen[clean] {
			return fmt.Errorf("plugincenter: duplicate bundle entry %q", hdr.Name)
		}
		seen[clean] = true
		target := filepath.Join(dest, clean)
		if !strings.HasPrefix(target, filepath.Clean(dest)+string(filepath.Separator)) && target != filepath.Clean(dest) {
			return fmt.Errorf("plugincenter: bundle path escapes root: %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			files++
			if files > maxArtifactFiles {
				return errors.New("plugincenter: artifact has too many files")
			}
			total += hdr.Size
			if hdr.Size < 0 || total > maxExtractedBytes {
				return errors.New("plugincenter: artifact expands beyond size limit")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			if _, err := io.CopyN(f, tr, hdr.Size); err != nil {
				_ = f.Close()
				return fmt.Errorf("plugincenter: extract %s: %w", hdr.Name, err)
			}
			closeErr := f.Close()
			if closeErr != nil {
				return closeErr
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			if err := os.Chmod(target, mode); err != nil {
				return err
			}
		default:
			return fmt.Errorf("plugincenter: unsupported bundle entry type %q for %q", hdr.Typeflag, hdr.Name)
		}
	}
	return nil
}

// extractAndValidate verifies the bundle digest, extracts into dest, and
// validates the contained v2 plugin package against the signed descriptor.
func extractAndValidate(data []byte, desc Descriptor, dest string) (pluginpkg.Package, []string, error) {
	if err := verifyBundleDigest(desc, data); err != nil {
		return pluginpkg.Package{}, nil, err
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return pluginpkg.Package{}, nil, err
	}
	if err := extractBundle(data, dest); err != nil {
		return pluginpkg.Package{}, nil, err
	}
	pkg, warnings, err := pluginpkg.ParseDir(dest)
	if err != nil {
		return pluginpkg.Package{}, warnings, fmt.Errorf("plugincenter: invalid plugin package: %w", err)
	}
	if pkg.ManifestKind != "deepzora" || pkg.Manifest.APIVersion != pluginpkg.ManifestAPIVersionV2 {
		return pluginpkg.Package{}, warnings, fmt.Errorf("plugincenter: official artifacts require %s v2 manifest", pluginpkg.NativeManifest)
	}
	if pkg.Manifest.Name != desc.Name {
		return pluginpkg.Package{}, warnings, fmt.Errorf("plugincenter: manifest name %q does not match descriptor name %q", pkg.Manifest.Name, desc.Name)
	}
	if pkg.Manifest.Version != desc.Version {
		return pluginpkg.Package{}, warnings, fmt.Errorf("plugincenter: manifest version %q does not match descriptor version %q", pkg.Manifest.Version, desc.Version)
	}
	return pkg, warnings, nil
}

func executionSummary(p pluginpkg.Package) []string {
	var lines []string
	for _, h := range p.Inventory().Hooks {
		if h.Command != "" {
			lines = append(lines, "hook "+h.Event+": "+secrets.RedactCredentials(h.Command))
		}
	}
	for n, m := range p.Manifest.MCPServers {
		lines = append(lines, "MCP "+n+": "+secrets.RedactCredentials(strings.TrimSpace(m.Command+" "+strings.Join(m.Args, " ")+" "+m.URL)))
	}
	if p.Manifest.Runtime != nil {
		lines = append(lines, "runtime: "+secrets.RedactCredentials(pluginpkg.RuntimeCommandLine(p.Manifest.Runtime)))
	}
	sort.Strings(lines)
	return lines
}
