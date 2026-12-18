package session

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SivanCola/deepzora/internal/historywork"
)

const maxMetadataReads = 2048

type sessionMetadataRead struct {
	fingerprint [32]byte
	info        SessionInfo
	revision    *summaryRevision
	identity    summaryFileVersion
	generation  string
}

type sessionMetadataReads struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	lru     list.List
}

// Entries are immutable once published. Never hold the lock during file I/O.
func (c *sessionMetadataReads) get(id string) *sessionMetadataRead {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.entries[id]; element != nil {
		c.lru.MoveToFront(element)
		return element.Value.(*sessionMetadataRead)
	}
	return nil
}

func (c *sessionMetadataReads) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.entries[id]; element != nil {
		c.lru.Remove(element)
		delete(c.entries, id)
	}
}

func (c *sessionMetadataReads) put(id string, value *sessionMetadataRead) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.entries[id]; element != nil {
		element.Value = value
		c.lru.MoveToFront(element)
		return
	}
	if c.entries == nil {
		c.entries = make(map[string]*list.Element)
	}
	if c.lru.Len() >= maxMetadataReads {
		oldest := c.lru.Remove(c.lru.Back()).(*sessionMetadataRead)
		delete(c.entries, oldest.info.SessionID)
	}
	c.entries[id] = c.lru.PushFront(value)
}

func (p *FilesystemPersistence) summary(ctx context.Context, id string) (SessionInfo, error) {
	return p.cachedSessionInfo(ctx, id, true)
}

// Both readers share one bounded index. Stat always fingerprints the actual
// bytes. A passive list may reuse a display summary while all its sources
// have the same file identity and change version, including external writes.
func (p *FilesystemPersistence) cachedSessionInfo(ctx context.Context, id string, summary bool) (SessionInfo, error) {
	if err := ctx.Err(); err != nil {
		return SessionInfo{}, err
	}
	id = strings.TrimSpace(id)
	entry := p.metadataReads.get(id)
	if summary && entry != nil && entry.revision.current(p.Root) {
		return entry.info, ctx.Err()
	}
	input, key, err := p.readSessionMetadata(ctx, id, summary)
	if err != nil {
		return SessionInfo{}, err
	}
	var info SessionInfo
	if entry != nil && entry.fingerprint == key {
		info = entry.info
		if input.sources == nil {
			return info, nil
		}
	} else {
		info, err = input.info(id)
		if err != nil {
			return info, err
		}
	}
	// Bind a successful read only to sources stable throughout the read.
	// Pending metadata remains eligible for repair on every query.
	if !input.hasHeader || !input.sources.current(p.Root) {
		input.sources = nil
	}
	p.metadataReads.put(id, &sessionMetadataRead{fingerprint: key, info: info, revision: input.sources})
	return info, nil
}

type sessionMetadataInput struct {
	sources         *summaryRevision
	dir             string
	manifest        Manifest
	header, catalog []byte
	hasHeader       bool
	revision        logRevision
}

func (p *FilesystemPersistence) readSessionMetadata(ctx context.Context, id string, summary bool) (sessionMetadataInput, [32]byte, error) {
	var input sessionMetadataInput
	var zero [32]byte
	dir, err := p.sessionDir(id, true)
	if err != nil {
		return input, zero, err
	}
	input.dir = dir
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "root:%s\x00", dir)
	var manifest Manifest
	// Derive cache identity from the confined directory, as the store writer does.
	// Keep protocol input out of filesystem paths after sessionDir resolves it.
	cacheDir := filepath.Join(filepath.Dir(dir), ".query-cache", filepath.Base(dir))
	paths := [3]string{filepath.Join(dir, "manifest.json"), filepath.Join(dir, sessionHeaderName), catalogMetadataPath(cacheDir)}
	if summary {
		input.sources = newSummaryRevision(p.Root, [summarySourceCount]string{
			summaryDirectory: dir, summaryManifest: paths[0], summaryHeader: paths[1],
			summaryCatalog: paths[2], summaryLog: filepath.Join(dir, currentLogName),
		})
	}
	for index, path := range paths {
		body, readErr := readListingMetadata(ctx, path)
		if index == 0 {
			if readErr != nil {
				if os.IsNotExist(readErr) {
					readErr = fmt.Errorf("%w: %s", ErrSessionNotFound, id)
				}
				return input, zero, readErr
			}
			if err := json.Unmarshal(body, &manifest); err != nil {
				return input, zero, err
			}
			if !currentStoredManifest(manifest) {
				return input, zero, ErrUnsupportedVersion
			}
			if manifest.SessionID != id {
				return input, zero, fmt.Errorf("%w: manifest belongs to another session", ErrDamagedStore)
			}
			input.manifest = manifest
		} else if index == 1 {
			if readErr != nil && !os.IsNotExist(readErr) {
				return input, zero, readErr
			}
			input.header, input.hasHeader = body, readErr == nil
		} else if readErr == nil {
			input.catalog = body
		} else if !os.IsNotExist(readErr) {
			// A transient I/O failure is not a version of the catalog.
			input.sources = nil
		}
		// Distinguish absent/unreadable fields from a readable empty file.
		_, _ = fmt.Fprintf(h, "%d:%v:", index, readErr)
		_ = binary.Write(h, binary.LittleEndian, uint64(len(body)))
		_, _ = h.Write(body)
	}
	stat, err := os.Stat(logPathForManifest(dir, manifest))
	if err != nil && !os.IsNotExist(err) {
		return input, zero, err
	}
	if stat != nil {
		_, _ = fmt.Fprintf(h, "log:%d:%d", stat.Size(), stat.ModTime().UnixNano())
		input.revision = logRevision{Size: stat.Size(), ModTimeNS: stat.ModTime().UnixNano(), Exists: true}
	}
	copy(zero[:], h.Sum(nil))
	return input, zero, nil
}

// Listing metadata is optional display information. An oversized sidecar must
// not turn discovery into an unbounded read; its caller keeps the source as an
// unknown/degraded entry and explicit session recovery uses its native reader.
func readListingMetadata(ctx context.Context, path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(&historywork.Reader{Context: ctx, Source: f}, historywork.ReadChunk+1))
	if err == nil && len(body) > historywork.ReadChunk {
		return nil, fmt.Errorf("listing metadata exceeds read budget")
	}
	return body, err
}

func (in sessionMetadataInput) info(id string) (SessionInfo, error) {
	m := in.manifest
	info := SessionInfo{SessionID: id, Codec: m.Codec, Kind: m.Kind, CreatedAt: m.CreatedAt, UpdatedAt: m.CreatedAt, MetadataStatus: MetadataPending, Path: in.dir}
	if in.revision.Exists && in.revision.ModTimeNS > info.UpdatedAt.UnixNano() {
		info.UpdatedAt = time.Unix(0, in.revision.ModTimeNS)
	}
	if in.hasHeader {
		header, _, err := decodeSessionHeader(in.header, id)
		if err != nil {
			return SessionInfo{}, err
		}
		info.CWD, info.ParentSessionID, info.Origin = header.CWD, header.ParentSessionID, header.Origin
	}
	if metadata, err := decodeCatalogMetadata(in.catalog, m, in.revision); err == nil {
		info.Title, info.TitleSequence = metadata.Title, metadata.TitleSequence
		info.ModelRef, info.ModelIdentity = metadata.ModelRef, metadata.ModelIdentity
		info.Turns, info.Preview, info.MetadataStatus = metadata.Turns, metadata.Preview, MetadataReady
		info.EventSequence, info.ResultSequence = metadata.Sequence, metadata.ResultSequence
	}
	return info, nil
}
