package plugincenter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxArtifactBytes = 128 << 20

// Repository provides signed descriptors and their artifact bundles. Bundle
// bytes are always verified against the signed digest before use.
type Repository interface {
	Versions(ctx context.Context, id string) ([]Descriptor, error)
	Fetch(ctx context.Context, desc Descriptor) ([]byte, error)
}

// StaticRepository is an in-memory repository used by tests and embedding hosts.
type StaticRepository struct {
	Descriptors []Descriptor
	Bundles     map[string][]byte // keyed by "sha256:<hex>" digest
}

func (r StaticRepository) Versions(ctx context.Context, id string) ([]Descriptor, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	var out []Descriptor
	for _, d := range r.Descriptors {
		if d.ID == id {
			out = append(out, cloneDescriptor(d))
		}
	}
	return sortedDescriptors(out), nil
}

func (r StaticRepository) Fetch(ctx context.Context, desc Descriptor) ([]byte, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	data, ok := r.Bundles[strings.ToLower(strings.TrimSpace(desc.Digest))]
	if !ok {
		return nil, fmt.Errorf("plugincenter: bundle for %s@%s is unavailable", desc.ID, desc.Version)
	}
	return append([]byte(nil), data...), nil
}

// LoadDescriptor parses and validates one descriptor JSON document.
func LoadDescriptor(data []byte) (Descriptor, error) {
	var desc Descriptor
	if err := json.Unmarshal(data, &desc); err != nil {
		return Descriptor{}, fmt.Errorf("%w: %w", ErrInvalidDescriptor, err)
	}
	if err := normalizeDescriptor(&desc); err != nil {
		return Descriptor{}, err
	}
	return desc, nil
}

// OfflineRepository reads a directory of descriptor files (*.artifact.json or
// *.json) plus their local bundle files (BundleURL relative to the directory).
// It never invokes Git or the network.
type OfflineRepository struct {
	Dir         string
	Descriptors []Descriptor
}

func OpenOfflineRepository(dir string) (*OfflineRepository, error) {
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("plugincenter: offline repository %q is not a directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	repo := &OfflineRepository{Dir: dir}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".lock.json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var desc Descriptor
		if err := json.Unmarshal(raw, &desc); err != nil {
			continue
		}
		if desc.SchemaVersion == 0 && desc.ID == "" {
			continue
		}
		// A repository may also carry the HTTP descriptor index next to the
		// individual descriptor files; it is not itself an artifact descriptor.
		var index indexDocument
		if json.Unmarshal(raw, &index) == nil && index.SchemaVersion == 1 && index.Artifacts != nil {
			continue
		}
		if err := normalizeDescriptor(&desc); err != nil {
			return nil, fmt.Errorf("plugincenter: %s: %w", name, err)
		}
		repo.Descriptors = append(repo.Descriptors, desc)
	}
	repo.Descriptors = sortedDescriptors(repo.Descriptors)
	return repo, nil
}

func (r *OfflineRepository) Versions(ctx context.Context, id string) ([]Descriptor, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	var out []Descriptor
	for _, d := range r.Descriptors {
		if d.ID == id {
			out = append(out, cloneDescriptor(d))
		}
	}
	return sortedDescriptors(out), nil
}

func (r *OfflineRepository) Fetch(ctx context.Context, desc Descriptor) ([]byte, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	rel := strings.TrimSpace(desc.BundleURL)
	if rel == "" {
		return nil, fmt.Errorf("plugincenter: descriptor %s@%s has no bundleUrl for offline import", desc.ID, desc.Version)
	}
	if filepath.IsAbs(rel) {
		return nil, fmt.Errorf("plugincenter: offline bundle path must be relative: %s", rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("plugincenter: offline bundle path escapes repository: %s", rel)
	}
	path := filepath.Join(r.Dir, clean)
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("plugincenter: offline bundle is not a regular file: %s", rel)
	}
	if info.Size() > maxArtifactBytes {
		return nil, fmt.Errorf("plugincenter: artifact too large (%d bytes)", info.Size())
	}
	return os.ReadFile(path)
}

// SingleFileRepository wraps one descriptor and one local bundle file for
// direct offline import of a downloaded artifact pair.
type SingleFileRepository struct {
	Descriptor Descriptor
	BundlePath string
}

func (r SingleFileRepository) Versions(ctx context.Context, id string) ([]Descriptor, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if r.Descriptor.ID != id {
		return nil, nil
	}
	return []Descriptor{cloneDescriptor(r.Descriptor)}, nil
}

func (r SingleFileRepository) Fetch(ctx context.Context, desc Descriptor) ([]byte, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if desc.Digest != r.Descriptor.Digest {
		return nil, ErrDigestMismatch
	}
	info, err := os.Stat(r.BundlePath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxArtifactBytes {
		return nil, fmt.Errorf("plugincenter: invalid bundle file %s", r.BundlePath)
	}
	return os.ReadFile(r.BundlePath)
}

type indexDocument struct {
	SchemaVersion int          `json:"schemaVersion"`
	Artifacts     []Descriptor `json:"artifacts"`
}

// HTTPRepository fetches a signed descriptor index and artifact bundles over
// HTTPS (loopback HTTP is allowed for local mirrors/tests). It never uses Git.
type HTTPRepository struct {
	IndexURL string
	Client   *http.Client

	once  sync.Once
	index []Descriptor
	err   error
}

func (r *HTTPRepository) httpClient() *http.Client {
	if r.Client != nil {
		return r.Client
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (r *HTTPRepository) load(ctx context.Context) ([]Descriptor, error) {
	r.once.Do(func() {
		if err := validateArtifactURL(r.IndexURL); err != nil {
			r.err = err
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.IndexURL, nil)
		if err != nil {
			r.err = err
			return
		}
		resp, err := r.httpClient().Do(req)
		if err != nil {
			r.err = err
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			r.err = fmt.Errorf("plugincenter: index HTTP %s", resp.Status)
			return
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
		if err != nil {
			r.err = err
			return
		}
		if len(data) > 4<<20 {
			r.err = errors.New("plugincenter: descriptor index too large")
			return
		}
		var doc indexDocument
		if err := json.Unmarshal(data, &doc); err != nil {
			r.err = fmt.Errorf("plugincenter: parse descriptor index: %w", err)
			return
		}
		if doc.SchemaVersion != 1 || doc.Artifacts == nil {
			r.err = errors.New("plugincenter: unsupported descriptor index")
			return
		}
		for i := range doc.Artifacts {
			if err := normalizeDescriptor(&doc.Artifacts[i]); err != nil {
				r.err = fmt.Errorf("plugincenter: index artifact %d: %w", i, err)
				return
			}
		}
		r.index = sortedDescriptors(doc.Artifacts)
	})
	return r.index, r.err
}

func (r *HTTPRepository) Versions(ctx context.Context, id string) ([]Descriptor, error) {
	all, err := r.load(ctx)
	if err != nil {
		return nil, err
	}
	var out []Descriptor
	for _, d := range all {
		if d.ID == id {
			out = append(out, cloneDescriptor(d))
		}
	}
	return sortedDescriptors(out), nil
}

func (r *HTTPRepository) Fetch(ctx context.Context, desc Descriptor) ([]byte, error) {
	base, err := url.Parse(r.IndexURL)
	if err != nil {
		return nil, err
	}
	ref, err := url.Parse(strings.TrimSpace(desc.BundleURL))
	if err != nil {
		return nil, fmt.Errorf("plugincenter: invalid bundle url: %w", err)
	}
	target := base.ResolveReference(ref)
	if err := validateArtifactURL(target.String()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plugincenter: bundle HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArtifactBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxArtifactBytes {
		return nil, errors.New("plugincenter: artifact bundle too large")
	}
	return data, nil
}

func validateArtifactURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("plugincenter: invalid artifact URL %q", raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		return nil
	}
	return fmt.Errorf("plugincenter: artifact URL must use https: %s", raw)
}
