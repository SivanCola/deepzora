package teamroster

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/SivanCola/deepzora/internal/fileutil"
	"github.com/SivanCola/deepzora/internal/identitylock"
)

type groupFileVersion struct {
	Valid    bool
	Device   uint64
	Inode    uint64
	Size     int64
	Modified int64
	Changed  int64
}

func (v groupFileVersion) same(other groupFileVersion) bool {
	return v.Valid && other.Valid && v == other
}

type groupIndexSegment struct {
	Seq        int64
	Offset     int64
	AgentCount int64
	Digest     [sha256.Size]byte
	State      []byte
}

type groupIndexRequest struct {
	Seq       int64
	RequestID string
	Source    string
}

// groupLogIndex is a rebuildable sidecar for one append-only group log. The
// JSONL file remains authoritative; every cached field can be reconstructed
// from it.
type groupLogIndex struct {
	Group         string
	Version       groupFileVersion
	RawSize       int64
	IndexedOffset int64
	LineCount     int64
	AgentCount    int64
	TailDigest    [sha256.Size]byte
	TailState     []byte
	Segments      []groupIndexSegment
	Offsets       []int64
	Requests      []groupIndexRequest
}

// GroupReadStats reports a group's unread state without scanning its whole
// transcript. Valid is false when the stored watermark does not match the
// current immutable prefix, in which case ReadSequence is zero and Unread is
// the full agent-authored count, matching the legacy status calculation.
type GroupReadStats struct {
	LastSequence    int64
	TotalAgentCount int64
	Valid           bool
	ReadSequence    int64
	Unread          int64
}

var (
	errGroupLogNotIndexable = errors.New("team group log is not indexable")
	errGroupLogChanged      = errors.New("team group log changed while indexing")
)

func newGroupHash(state []byte) (hash.Hash, bool) {
	h := sha256.New()
	if len(state) == 0 {
		return h, true
	}
	unmarshaler, ok := h.(encoding.BinaryUnmarshaler)
	if !ok {
		return nil, false
	}
	if err := unmarshaler.UnmarshalBinary(state); err != nil {
		return nil, false
	}
	return h, true
}

func marshalGroupHash(h hash.Hash) ([]byte, bool) {
	marshaler, ok := h.(encoding.BinaryMarshaler)
	if !ok {
		return nil, false
	}
	state, err := marshaler.MarshalBinary()
	if err != nil {
		return nil, false
	}
	return state, true
}

func hashGroupLine(h hash.Hash, line GroupLine) error {
	encoded, err := json.Marshal(line)
	if err != nil {
		return err
	}
	_, _ = h.Write(encoded)
	_, _ = h.Write([]byte{'\n'})
	return nil
}

func emptyGroupLogIndex(group string) groupLogIndex {
	state, _, _ := (groupPrefixHash{blocks: sha256.New()}).checkpoint()
	return groupLogIndex{
		Group: group, TailDigest: sha256.Sum256(nil), TailState: state,
		Segments: []groupIndexSegment{}, Offsets: []int64{}, Requests: []groupIndexRequest{},
	}
}

func currentGroupFileVersion(path string) (groupFileVersion, bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return groupFileVersion{}, false, nil
	}
	if err != nil {
		return groupFileVersion{}, false, err
	}
	version, ok := readGroupFileVersion(path)
	if !ok {
		version = groupFileVersion{Size: info.Size(), Modified: info.ModTime().UnixNano()}
	}
	return version, true, nil
}

func readGroupLogIndex(path, group string) (groupLogIndex, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 128<<20 {
		return groupLogIndex{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return groupLogIndex{}, false
	}
	index, err := decodeGroupLogIndex(data, group)
	if err != nil || !index.Version.Valid {
		return groupLogIndex{}, false
	}
	return index, true
}

func writeGroupLogIndex(path string, index groupLogIndex) error {
	// The sidecar is rebuildable from the durable JSONL log. Publish it atomically
	// without another durability barrier on append; readers rebuild it if lost.
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".log.index-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		_ = tmp.Close()
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(encodeGroupLogIndex(index)); err != nil {
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := fileutil.ReplaceFile(tmpPath, path); err != nil {
		return err
	}
	keep = true
	return nil
}

func scanGroupLog(path, group string) (groupLogIndex, error) {
	for range 3 {
		before, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return emptyGroupLogIndex(group), nil
		}
		if err != nil {
			return groupLogIndex{}, err
		}
		beforeVersion, beforeVersionOK := readGroupFileVersion(path)
		file, err := os.Open(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return groupLogIndex{}, err
		}
		opened, err := file.Stat()
		if err != nil {
			_ = file.Close()
			return groupLogIndex{}, err
		}
		if !os.SameFile(before, opened) {
			_ = file.Close()
			continue
		}
		index, scanned, err := scanOpenedGroupLog(file, path, group)
		_ = file.Close()
		if err != nil {
			return index, err
		}
		after, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return groupLogIndex{}, err
		}
		if !os.SameFile(opened, after) || after.Size() != scanned {
			continue
		}
		version, ok := readGroupFileVersion(path)
		if beforeVersionOK && ok && !beforeVersion.same(version) {
			continue
		}
		final, statErr := os.Stat(path)
		if beforeVersionOK && ok && statErr == nil && os.SameFile(after, final) &&
			final.Size() == scanned && version.Size == scanned {
			index.Version = version
		}
		index.RawSize = scanned
		return index, nil
	}
	return groupLogIndex{}, errGroupLogChanged
}

func scanOpenedGroupLog(file *os.File, path, group string) (groupLogIndex, int64, error) {
	index := emptyGroupLogIndex(group)
	h := groupPrefixHash{blocks: sha256.New()}
	reader := bufio.NewReaderSize(file, 64<<10)
	var offset, lastNewlineEnd, physicalLine int64
	var segmentLines, segmentBytes int64
	for {
		start := offset
		chunk, readErr := reader.ReadBytes('\n')
		offset += int64(len(chunk))
		if len(chunk) > 0 && chunk[len(chunk)-1] == '\n' {
			lastNewlineEnd = offset
			physicalLine++
			trimmed := bytes.TrimSpace(chunk)
			if len(trimmed) > 0 {
				var line GroupLine
				if err := json.Unmarshal(trimmed, &line); err != nil {
					return index, offset, fmt.Errorf("%w: %s line %d: %w", ErrCorrupt, path, physicalLine, err)
				}
				expected := int64(len(index.Offsets) + 1)
				if line.Seq != expected || len(line.RequestID) > groupIndexMaxRequestBytes || len(line.Source) > groupIndexMaxSourceBytes {
					return index, offset, errGroupLogNotIndexable
				}
				index.Offsets = append(index.Offsets, start)
				if line.From != ByUser {
					index.AgentCount++
				}
				if line.RequestID != "" {
					index.Requests = append(index.Requests, groupIndexRequest{
						Seq: line.Seq, RequestID: line.RequestID, Source: line.Source,
					})
				}
				encoded, err := json.Marshal(line)
				if err != nil {
					return index, offset, err
				}
				h.add(encoded)
				segmentLines++
				segmentBytes += int64(len(chunk))
				if segmentLines >= groupIndexMaxSegmentRows || segmentBytes >= groupIndexMaxSegmentSize {
					state, digest, err := h.checkpoint()
					if err != nil {
						return index, offset, err
					}
					index.Segments = append(index.Segments, groupIndexSegment{
						Seq: line.Seq, Offset: offset, AgentCount: index.AgentCount, Digest: digest, State: state,
					})
					segmentLines, segmentBytes = 0, 0
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return index, offset, readErr
		}
	}
	state, digest, err := h.checkpoint()
	if err != nil {
		return index, offset, err
	}
	index.TailState, index.TailDigest = state, digest
	index.LineCount = int64(len(index.Offsets))
	index.IndexedOffset = lastNewlineEnd
	return index, offset, nil
}

func (s Store) loadGroupLogIndex(group string) (groupLogIndex, string, error) {
	dir, err := s.groupDir(group)
	if err != nil {
		return groupLogIndex{}, "", err
	}
	path := filepath.Join(dir, GroupLogFile)
	version, exists, err := currentGroupFileVersion(path)
	if err != nil {
		return groupLogIndex{}, path, err
	}
	if !exists {
		return emptyGroupLogIndex(group), path, nil
	}
	if cached, ok := readGroupLogIndex(filepath.Join(dir, groupLogIndexFile), group); ok && cached.Version.same(version) {
		return cached, path, nil
	}
	// Do not queue readers behind a writer just to refresh a disposable cache.
	if release, err := identitylock.TryAcquire(path + ".lock"); err == nil {
		defer release()
		idx, err := s.loadGroupLogIndexLocked(group, dir, path)
		return idx, path, err
	}
	idx, err := scanGroupLog(path, group)
	if errors.Is(err, errGroupLogChanged) {
		err = errGroupLogNotIndexable
	}
	return idx, path, err
}

func (s Store) loadGroupLogIndexLocked(group, dir, path string) (groupLogIndex, error) {
	indexPath := filepath.Join(dir, groupLogIndexFile)
	version, exists, err := currentGroupFileVersion(path)
	if err != nil {
		return groupLogIndex{}, err
	}
	if !exists {
		return emptyGroupLogIndex(group), nil
	}
	if cached, ok := readGroupLogIndex(indexPath, group); ok && cached.Version.same(version) {
		return cached, nil
	}
	scanned, err := scanGroupLog(path, group)
	if err != nil {
		return groupLogIndex{}, err
	}
	if scanned.Version.Valid {
		_ = writeGroupLogIndex(indexPath, scanned)
	}
	return scanned, nil
}

func findIndexedRequest(path string, index groupLogIndex, requestID, digest string) (GroupLine, bool, error) {
	for _, request := range slices.Backward(index.Requests) {
		if request.RequestID != requestID {
			continue
		}
		lines, err := readGroupIndexLines(path, index, request.Seq, request.Seq)
		if err != nil {
			return GroupLine{}, false, err
		}
		if len(lines) != 1 || lines[0].RequestID != requestID {
			continue
		}
		if lines[0].RequestDigest != digest {
			return GroupLine{}, false, ErrRequestReused
		}
		return lines[0], true, nil
	}
	return GroupLine{}, false, nil
}

func appendIndexedGroupLine(dir, path string, index groupLogIndex, line *GroupLine) (bool, error) {
	if line.RequestID != "" {
		existing, found, err := findIndexedRequest(path, index, line.RequestID, line.RequestDigest)
		if err != nil {
			return false, err
		}
		if found {
			*line = existing
			return false, nil
		}
	}
	line.Seq = index.LineCount + 1
	if line.At.IsZero() {
		line.At = time.Now().UTC()
	}
	encoded, err := json.Marshal(*line)
	if err != nil {
		return false, err
	}
	end := index.IndexedOffset + int64(len(encoded)) + 1
	if err := extendGroupLogIndex(path, &index, line, encoded, end); err != nil {
		if errors.Is(err, errGroupLogIndexCorrupt) || errors.Is(err, errGroupLogNotIndexable) {
			return appendLegacyGroupLine(path, line)
		}
		return false, err
	}
	newInfo, err := writeIndexedGroupLine(path, index, encoded)
	if err != nil {
		return false, err
	}
	index.IndexedOffset = end
	index.RawSize = newInfo.Size()
	current, statErr := os.Stat(path)
	if newInfo.Size() != end || statErr != nil || !os.SameFile(newInfo, current) {
		return true, nil
	}
	if version, ok := readGroupFileVersion(path); ok && version.Size == end {
		index.Version = version
		_ = writeGroupLogIndex(filepath.Join(dir, groupLogIndexFile), index)
	}
	return true, nil
}

func writeIndexedGroupLine(path string, index groupLogIndex, encoded []byte) (os.FileInfo, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	closed := false
	defer func() {
		if !closed {
			_ = file.Close()
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() != index.RawSize {
		return nil, errGroupLogChanged
	}
	if index.Version.Valid {
		current, ok := readGroupFileVersion(path)
		if !ok || !current.same(index.Version) {
			return nil, errGroupLogChanged
		}
	}
	// Only the log itself can authorize removal of a torn final record.
	if err := cutTornTail(file); err != nil {
		return nil, err
	}
	offset, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	if offset != index.IndexedOffset {
		return nil, errGroupLogChanged
	}
	if _, err := file.Write(append(encoded, '\n')); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	newInfo, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	closed = true
	return newInfo, nil
}

func extendGroupLogIndex(path string, index *groupLogIndex, line *GroupLine, encoded []byte, end int64) error {
	h, err := index.resumeHash(path, index.LineCount, index.TailState, index.TailDigest)
	if err != nil {
		return err
	}
	h.add(encoded)
	state, digest, err := h.checkpoint()
	if err != nil {
		return err
	}
	index.Offsets = append(index.Offsets, index.IndexedOffset)
	index.LineCount++
	if line.From != ByUser {
		index.AgentCount++
	}
	if line.RequestID != "" {
		index.Requests = append(index.Requests, groupIndexRequest{
			Seq: line.Seq, RequestID: line.RequestID, Source: line.Source,
		})
	}
	index.TailDigest = digest
	index.TailState = state
	lastSeq, lastOffset := int64(0), int64(0)
	if count := len(index.Segments); count > 0 {
		lastSeq, lastOffset = index.Segments[count-1].Seq, index.Segments[count-1].Offset
	}
	if index.LineCount-lastSeq >= groupIndexMaxSegmentRows || end-lastOffset >= groupIndexMaxSegmentSize {
		index.Segments = append(index.Segments, groupIndexSegment{
			Seq: index.LineCount, Offset: end, AgentCount: index.AgentCount,
			Digest: index.TailDigest, State: append([]byte(nil), state...),
		})
	}
	return nil
}
