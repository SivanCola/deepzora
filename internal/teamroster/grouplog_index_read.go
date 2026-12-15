package teamroster

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
)

func (idx groupLogIndex) prefixState(path string, through int64) ([sha256.Size]byte, int64, error) {
	var zero [sha256.Size]byte
	if through < 0 || through > idx.LineCount {
		return zero, 0, fmt.Errorf("team group log: sequence %d outside 0..%d", through, idx.LineCount)
	}
	if through == 0 {
		return sha256.Sum256(nil), 0, nil
	}
	if through == idx.LineCount {
		return idx.TailDigest, idx.AgentCount, nil
	}
	segmentIndex := sort.Search(len(idx.Segments), func(i int) bool {
		return idx.Segments[i].Seq > through
	}) - 1
	h := sha256.New()
	var agentCount, fromSeq int64 = 0, 1
	if segmentIndex >= 0 {
		segment := idx.Segments[segmentIndex]
		if segment.Seq == through {
			return segment.Digest, segment.AgentCount, nil
		}
		restored, err := idx.resumeHash(path, segment.Seq, segment.State, segment.Digest)
		if err != nil {
			return zero, 0, err
		}
		_, _ = restored.blocks.Write(restored.suffix)
		h, agentCount, fromSeq = restored.blocks, segment.AgentCount, segment.Seq+1
	}
	lines, err := readGroupIndexLines(path, idx, fromSeq, through)
	if err != nil {
		return zero, 0, err
	}
	for _, line := range lines {
		if err := hashGroupLine(h, line); err != nil {
			return zero, 0, err
		}
		if line.From != ByUser {
			agentCount++
		}
	}
	var digest [sha256.Size]byte
	copy(digest[:], h.Sum(nil))
	return digest, agentCount, nil
}

func readGroupIndexLines(path string, idx groupLogIndex, fromSeq, toSeq int64) ([]GroupLine, error) {
	if fromSeq < 1 {
		fromSeq = 1
	}
	if toSeq > idx.LineCount {
		toSeq = idx.LineCount
	}
	if fromSeq > toSeq {
		return []GroupLine{}, nil
	}
	start := idx.Offsets[fromSeq-1]
	end := idx.IndexedOffset
	if toSeq < idx.LineCount {
		end = idx.Offsets[toSeq]
	}
	if start < 0 || end <= start || end > idx.IndexedOffset {
		return nil, fmt.Errorf("%w: invalid line range", ErrCorrupt)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := bufio.NewReaderSize(io.NewSectionReader(file, start, end-start), 64<<10)
	out := make([]GroupLine, 0, int(toSeq-fromSeq+1))
	for seq := fromSeq; seq <= toSeq; seq++ {
		for {
			raw, readErr := reader.ReadBytes('\n')
			if len(raw) > 0 && raw[len(raw)-1] == '\n' {
				trimmed := bytes.TrimSpace(raw)
				if len(trimmed) == 0 {
					continue
				}
				var line GroupLine
				if err := json.Unmarshal(trimmed, &line); err != nil {
					return nil, fmt.Errorf("%w: %s line %d: %w", ErrCorrupt, path, seq, err)
				}
				if line.Seq != seq {
					return nil, fmt.Errorf("%w: %s sequence %d contains %d", ErrCorrupt, path, seq, line.Seq)
				}
				out = append(out, line)
				break
			}
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					return nil, fmt.Errorf("%w: %s ended before sequence %d", ErrCorrupt, path, seq)
				}
				return nil, readErr
			}
		}
	}
	return out, nil
}

func (s Store) groupLinesWindow(group string, newer bool, position, through int64, limit int) ([]GroupLine, error) {
	index, path, err := s.loadGroupLogIndex(group)
	if errors.Is(err, errGroupLogNotIndexable) {
		return s.legacyGroupLinesWindow(group, newer, position, through, limit)
	}
	if err != nil {
		return nil, err
	}
	if through < 0 || through > index.LineCount {
		through = index.LineCount
	}
	var start, end int64
	if newer {
		if position < through {
			start = max(int64(1), position+1)
			end = through
			if limit > 0 && end-start+1 > int64(limit) {
				end = start + int64(limit) - 1
			}
		}
	} else {
		end = through
		if position > 0 && position-1 < end {
			end = position - 1
		}
		if limit > 0 && end-int64(limit)+1 > start {
			start = end - int64(limit) + 1
		}
	}
	if start < 1 {
		start = 1
	}
	if start > end || end < 1 {
		return []GroupLine{}, nil
	}
	return readGroupIndexLines(path, index, start, end)
}

func (s Store) legacyGroupLinesWindow(group string, newer bool, position, through int64, limit int) ([]GroupLine, error) {
	dir, err := s.groupDir(group)
	if err != nil {
		return nil, err
	}
	out := []GroupLine{}
	err = readLines(filepath.Join(dir, GroupLogFile), func(line GroupLine) {
		if through >= 0 && line.Seq > through {
			return
		}
		if newer {
			if line.Seq > position && (limit <= 0 || len(out) < limit) {
				out = append(out, line)
			}
			return
		}
		if position > 0 && line.Seq >= position {
			return
		}
		out = append(out, line)
		if limit > 0 && len(out) > limit {
			copy(out, out[len(out)-limit:])
			out = out[:limit]
		}
	})
	return out, err
}

// LinesAfterThrough returns up to limit lines after after and no later than
// through, oldest first. limit 0 or less is unbounded.
func (s Store) LinesAfterThrough(group string, after, through int64, limit int) ([]GroupLine, error) {
	return s.groupLinesWindow(group, true, after, through, limit)
}

// LinesBeforeThrough returns the last limit lines before before and no later
// than through, oldest first. limit 0 or less is unbounded.
func (s Store) LinesBeforeThrough(group string, before, through int64, limit int) ([]GroupLine, error) {
	return s.groupLinesWindow(group, false, before, through, limit)
}

// GroupLogTip captures the sequence and its matching digest in one read.
func (s Store) GroupLogTip(group string) (int64, string, error) {
	index, _, err := s.loadGroupLogIndex(group)
	if errors.Is(err, errGroupLogNotIndexable) {
		var last int64
		h := sha256.New()
		err = s.ScanLines(group, func(line GroupLine) { last = line.Seq; _ = hashGroupLine(h, line) })
		return last, hex.EncodeToString(h.Sum(nil)), err
	}
	if err != nil {
		return 0, "", err
	}
	return index.LineCount, hex.EncodeToString(index.TailDigest[:]), nil
}

func (s Store) LastSequence(group string) (int64, error) {
	seq, _, err := s.GroupLogTip(group)
	return seq, err
}

func (s Store) PrefixDigest(group string, through int64) (string, error) {
	index, path, err := s.loadGroupLogIndex(group)
	if errors.Is(err, errGroupLogNotIndexable) {
		return s.legacyPrefixDigest(group, through)
	}
	if err != nil {
		return "", err
	}
	digest, _, err := index.prefixState(path, through)
	if errors.Is(err, errGroupLogIndexCorrupt) {
		return s.legacyPrefixDigest(group, through)
	}
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(digest[:]), nil
}

func (s Store) legacyPrefixDigest(group string, through int64) (string, error) {
	h := sha256.New()
	var last int64
	err := s.ScanLines(group, func(line GroupLine) {
		last = line.Seq
		if line.Seq <= through {
			_ = hashGroupLine(h, line)
		}
	})
	if err == nil && (through < 0 || through > last) {
		return "", fmt.Errorf("team group log: sequence %d outside 0..%d", through, last)
	}
	return hex.EncodeToString(h.Sum(nil)), err
}

func (s Store) GroupReadStats(group string, readSequence int64, readDigest string) (GroupReadStats, error) {
	index, path, err := s.loadGroupLogIndex(group)
	if errors.Is(err, errGroupLogNotIndexable) {
		return s.legacyGroupReadStats(group, readSequence, readDigest)
	}
	if err != nil {
		return GroupReadStats{}, err
	}
	stats := GroupReadStats{
		LastSequence: index.LineCount, TotalAgentCount: index.AgentCount,
		Unread: index.AgentCount,
	}
	if readSequence == 0 {
		stats.Valid, stats.ReadSequence = true, 0
		return stats, nil
	}
	if readSequence < 0 || readSequence > index.LineCount {
		return stats, nil
	}
	digest, agentCount, err := index.prefixState(path, readSequence)
	if errors.Is(err, errGroupLogIndexCorrupt) {
		return s.legacyGroupReadStats(group, readSequence, readDigest)
	}
	if err != nil {
		return GroupReadStats{}, err
	}
	if hex.EncodeToString(digest[:]) == readDigest {
		stats.Valid, stats.ReadSequence = true, readSequence
		stats.Unread = index.AgentCount - agentCount
	}
	return stats, nil
}

func (s Store) legacyGroupReadStats(group string, readSequence int64, readDigest string) (GroupReadStats, error) {
	h := sha256.New()
	var stats GroupReadStats
	valid := readSequence == 0
	var unread int64
	err := s.ScanLines(group, func(line GroupLine) {
		stats.LastSequence = line.Seq
		if line.Seq <= readSequence {
			_ = hashGroupLine(h, line)
		}
		if line.Seq == readSequence {
			valid = hex.EncodeToString(h.Sum(nil)) == readDigest
		}
		if line.From != ByUser {
			stats.TotalAgentCount++
			if line.Seq > readSequence {
				unread++
			}
		}
	})
	if err != nil {
		return GroupReadStats{}, err
	}
	stats.Unread = stats.TotalAgentCount
	if valid {
		stats.Valid, stats.ReadSequence, stats.Unread = true, readSequence, unread
	}
	return stats, nil
}

// RequestLine returns the latest stored line with requestID for idempotent
// replay checks. A matching id with a different digest is rejected by
// AppendLine rather than resolved here.
func (s Store) RequestLine(group, requestID string) (GroupLine, bool, error) {
	if requestID == "" {
		return GroupLine{}, false, nil
	}
	index, path, err := s.loadGroupLogIndex(group)
	if errors.Is(err, errGroupLogNotIndexable) {
		var found GroupLine
		var ok bool
		err = s.ScanLines(group, func(line GroupLine) {
			if line.RequestID == requestID {
				found, ok = line, true
			}
		})
		return found, ok, err
	}
	if err != nil {
		return GroupLine{}, false, err
	}
	for _, request := range slices.Backward(index.Requests) {
		if request.RequestID != requestID {
			continue
		}
		lines, err := readGroupIndexLines(path, index, request.Seq, request.Seq)
		if err != nil {
			return GroupLine{}, false, err
		}
		if len(lines) == 1 && lines[0].RequestID == requestID {
			return lines[0], true, nil
		}
	}
	return GroupLine{}, false, nil
}

// ScheduledPost returns the first scheduled group post for requestID.
func (s Store) ScheduledPost(group, requestID string) (GroupLine, bool, error) {
	if requestID == "" {
		return GroupLine{}, false, nil
	}
	index, path, err := s.loadGroupLogIndex(group)
	if errors.Is(err, errGroupLogNotIndexable) {
		var found GroupLine
		var ok bool
		err = s.ScanLines(group, func(line GroupLine) {
			if ok || line.Kind != LinePost || line.Source != "scheduler" || line.RequestID != requestID {
				return
			}
			found, ok = line, true
		})
		return found, ok, err
	}
	if err != nil {
		return GroupLine{}, false, err
	}
	for _, request := range index.Requests {
		if request.RequestID != requestID || request.Source != "scheduler" {
			continue
		}
		lines, err := readGroupIndexLines(path, index, request.Seq, request.Seq)
		if err != nil {
			return GroupLine{}, false, err
		}
		if len(lines) == 1 && lines[0].Kind == LinePost && lines[0].Source == "scheduler" && lines[0].RequestID == requestID {
			return lines[0], true, nil
		}
	}
	return GroupLine{}, false, nil
}
