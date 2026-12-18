// Package plugincenter implements the official plugin center: signed native
// artifact descriptors, dependency resolution, version locking, staged atomic
// installation with crash recovery, and safe uninstall. Ordinary community v2
// plugin packages keep their existing pluginpkg/installsource flow; official
// artifacts add a signed descriptor around the same v2 package tree.
package plugincenter

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

var (
	ErrUntrustedKey       = errors.New("plugincenter: no trusted signing key")
	ErrInvalidSignature   = errors.New("plugincenter: signature verification failed")
	ErrInvalidDescriptor  = errors.New("plugincenter: invalid artifact descriptor")
	ErrDigestMismatch     = errors.New("plugincenter: artifact digest mismatch")
	ErrIncompatible       = errors.New("plugincenter: artifact is incompatible with this host")
	ErrDependencyCycle    = errors.New("plugincenter: dependency cycle")
	ErrVersionConflict    = errors.New("plugincenter: dependency version conflict")
	ErrMissingDependency  = errors.New("plugincenter: missing dependency")
	ErrNameConflict       = errors.New("plugincenter: plugin name belongs to another source")
	ErrAlreadyInstalled   = errors.New("plugincenter: artifact is already installed")
	ErrPlanMismatch       = errors.New("plugincenter: plan id mismatch; re-plan and re-approve")
	ErrDependents         = errors.New("plugincenter: installed plugins depend on this artifact")
	ErrNotInstalled       = errors.New("plugincenter: artifact is not installed")
	ErrTransactionPending = errors.New("plugincenter: transaction pending; run recovery")
)

const (
	DescriptorSchemaVersion = 1
	DefaultHostProtocol     = "deepzora.host/v1"
)

var (
	descriptorIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*(/[a-zA-Z0-9][a-zA-Z0-9_.-]*)*$`)
	platformToken       = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	sha256DigestPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
)

// Dependency is one install-time requirement on another official artifact.
type Dependency struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// Descriptor is the signed metadata for one platform/architecture official
// artifact. Signature is a base64 minisign signature over CanonicalBytes();
// Digest is "sha256:<hex>" over the compressed bundle file.
type Descriptor struct {
	SchemaVersion int          `json:"schemaVersion"`
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Version       string       `json:"version"`
	Description   string       `json:"description,omitempty"`
	Platform      string       `json:"platform"`
	Arch          string       `json:"arch"`
	EngineVersion string       `json:"engineVersion,omitempty"`
	HostProtocol  string       `json:"hostProtocol"`
	Digest        string       `json:"digest"`
	Signature     string       `json:"signature"`
	BundleURL     string       `json:"bundleUrl,omitempty"`
	Dependencies  []Dependency `json:"dependencies,omitempty"`
}

// CanonicalBytes returns deterministic JSON for signing/verification: field
// order is fixed by the struct and Signature is excluded.
func (d Descriptor) CanonicalBytes() ([]byte, error) {
	cp := d
	cp.Signature = ""
	return json.Marshal(cp)
}

// SignDescriptor normalizes and signs d with the private key, writing the
// base64 signature back to d.Signature.
func SignDescriptor(priv minisign.PrivateKey, d *Descriptor) error {
	if d == nil {
		return errors.New("plugincenter: nil descriptor")
	}
	if err := normalizeDescriptor(d); err != nil {
		return err
	}
	d.Signature = ""
	b, err := d.CanonicalBytes()
	if err != nil {
		return err
	}
	sig := minisign.Sign(priv, b)
	d.Signature = base64.StdEncoding.EncodeToString(sig)
	return nil
}

// VerifyDescriptor checks the descriptor shape and minisign signature against
// any trusted key. It fails closed when no key is configured.
func VerifyDescriptor(d Descriptor, keys []minisign.PublicKey) error {
	if len(keys) == 0 {
		return ErrUntrustedKey
	}
	if err := normalizeDescriptor(&d); err != nil {
		return err
	}
	if strings.TrimSpace(d.Signature) == "" {
		return fmt.Errorf("%w: missing signature", ErrInvalidSignature)
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(d.Signature))
	if err != nil || len(sig) == 0 {
		return fmt.Errorf("%w: invalid signature encoding", ErrInvalidSignature)
	}
	b, err := d.CanonicalBytes()
	if err != nil {
		return err
	}
	for _, key := range keys {
		if minisign.Verify(key, b, sig) {
			return nil
		}
	}
	return ErrInvalidSignature
}

func normalizeDescriptor(d *Descriptor) error {
	if d.SchemaVersion == 0 {
		d.SchemaVersion = DescriptorSchemaVersion
	}
	if d.SchemaVersion != DescriptorSchemaVersion {
		return fmt.Errorf("%w: unsupported schemaVersion %d", ErrInvalidDescriptor, d.SchemaVersion)
	}
	d.ID = strings.TrimSpace(d.ID)
	d.Name = strings.TrimSpace(d.Name)
	d.Version = strings.TrimSpace(d.Version)
	d.Description = strings.TrimSpace(d.Description)
	d.Platform = strings.ToLower(strings.TrimSpace(d.Platform))
	d.Arch = strings.ToLower(strings.TrimSpace(d.Arch))
	d.EngineVersion = strings.TrimSpace(d.EngineVersion)
	d.HostProtocol = strings.TrimSpace(d.HostProtocol)
	d.Digest = strings.ToLower(strings.TrimSpace(d.Digest))
	d.Signature = strings.TrimSpace(d.Signature)
	d.BundleURL = strings.TrimSpace(d.BundleURL)
	if !descriptorIDPattern.MatchString(d.ID) {
		return fmt.Errorf("%w: invalid id %q", ErrInvalidDescriptor, d.ID)
	}
	if !pluginpkg.IsValidName(d.Name) {
		return fmt.Errorf("%w: invalid plugin name %q", ErrInvalidDescriptor, d.Name)
	}
	ver, err := normalizeVersion(d.Version)
	if err != nil {
		return fmt.Errorf("%w: version: %v", ErrInvalidDescriptor, err)
	}
	d.Version = ver
	if d.Platform == "" || !platformToken.MatchString(d.Platform) {
		return fmt.Errorf("%w: invalid platform %q", ErrInvalidDescriptor, d.Platform)
	}
	if d.Arch == "" || !platformToken.MatchString(d.Arch) {
		return fmt.Errorf("%w: invalid arch %q", ErrInvalidDescriptor, d.Arch)
	}
	if d.EngineVersion != "" {
		if _, err := parseConstraint(d.EngineVersion); err != nil {
			return fmt.Errorf("%w: engineVersion: %v", ErrInvalidDescriptor, err)
		}
	}
	if d.HostProtocol == "" {
		return fmt.Errorf("%w: hostProtocol is required", ErrInvalidDescriptor)
	}
	if !sha256DigestPattern.MatchString(d.Digest) {
		return fmt.Errorf("%w: digest must be sha256:<64 hex>", ErrInvalidDescriptor)
	}
	seen := map[string]bool{}
	for i := range d.Dependencies {
		dep := &d.Dependencies[i]
		dep.ID = strings.TrimSpace(dep.ID)
		dep.Version = strings.TrimSpace(dep.Version)
		if !descriptorIDPattern.MatchString(dep.ID) {
			return fmt.Errorf("%w: invalid dependency id %q", ErrInvalidDescriptor, dep.ID)
		}
		if dep.ID == d.ID {
			return fmt.Errorf("%w: %s depends on itself", ErrDependencyCycle, d.ID)
		}
		if dep.Version != "" {
			if _, err := parseConstraint(dep.Version); err != nil {
				return fmt.Errorf("%w: dependency %s version: %v", ErrInvalidDescriptor, dep.ID, err)
			}
		}
		if seen[dep.ID] {
			return fmt.Errorf("%w: duplicate dependency %s", ErrInvalidDescriptor, dep.ID)
		}
		seen[dep.ID] = true
	}
	return nil
}

// digestBytes returns the "sha256:<hex>" digest of data.
func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// verifyBundleDigest checks data against the descriptor digest.
func verifyBundleDigest(d Descriptor, data []byte) error {
	if digestBytes(data) != strings.ToLower(strings.TrimSpace(d.Digest)) {
		return ErrDigestMismatch
	}
	return nil
}

func cloneDescriptor(d Descriptor) Descriptor {
	out := d
	if d.Dependencies != nil {
		out.Dependencies = append([]Dependency(nil), d.Dependencies...)
	}
	return out
}

// sortedDescriptors returns a deterministic copy ordered by id then semver.
func sortedDescriptors(in []Descriptor) []Descriptor {
	out := make([]Descriptor, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		cmp := compareVersions(out[i].Version, out[j].Version)
		if cmp != 0 {
			return cmp > 0
		}
		return out[i].Digest < out[j].Digest
	})
	return out
}
