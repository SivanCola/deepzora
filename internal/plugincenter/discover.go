package plugincenter

import (
	"context"
	"errors"
	"strings"
)

// Lister is implemented by repositories that can enumerate their descriptors
// for discovery UIs. Repository itself stays unchanged so third-party/testing
// repositories remain source-compatible.
type Lister interface {
	List(ctx context.Context) ([]Descriptor, error)
}

// ListDescriptors enumerates every descriptor a repository can expose.
func ListDescriptors(ctx context.Context, repo Repository) ([]Descriptor, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lister, ok := repo.(Lister)
	if !ok || lister == nil {
		return nil, errors.New("plugincenter: repository does not support listing")
	}
	return lister.List(ctx)
}

// OpenRepository opens the CLI/desktop source syntax: an http(s) index URL or
// an offline directory containing descriptor files and relative bundles.
func OpenRepository(source string) (Repository, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, errors.New("plugincenter: repository source is required")
	}
	if strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://") {
		return &HTTPRepository{IndexURL: source}, nil
	}
	return OpenOfflineRepository(source)
}

// Discover lists and verifies every descriptor in a repository against this
// center's trusted keys. It never writes installation state.
func (c *Center) Discover(ctx context.Context, repo Repository) ([]Descriptor, error) {
	if c == nil {
		return nil, errors.New("plugincenter: nil center")
	}
	if len(c.keys) == 0 {
		return nil, ErrUntrustedKey
	}
	descs, err := ListDescriptors(ctx, repo)
	if err != nil {
		return nil, err
	}
	out := make([]Descriptor, 0, len(descs))
	for _, desc := range descs {
		if err := VerifyDescriptor(desc, c.keys); err != nil {
			return nil, err
		}
		out = append(out, cloneDescriptor(desc))
	}
	return out, nil
}

// StaticRepository implements Lister.
func (r StaticRepository) List(ctx context.Context) ([]Descriptor, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return sortedDescriptors(r.Descriptors), nil
}

// OfflineRepository implements Lister.
func (r *OfflineRepository) List(ctx context.Context) ([]Descriptor, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return sortedDescriptors(r.Descriptors), nil
}

// SingleFileRepository implements Lister.
func (r SingleFileRepository) List(ctx context.Context) ([]Descriptor, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return []Descriptor{cloneDescriptor(r.Descriptor)}, nil
}

// HTTPRepository implements Lister.
func (r *HTTPRepository) List(ctx context.Context) ([]Descriptor, error) {
	all, err := r.load(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Descriptor, 0, len(all))
	for _, d := range all {
		out = append(out, cloneDescriptor(d))
	}
	return out, nil
}
