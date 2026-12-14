package teamroster

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	groupLogIndexFile         = "log.index"
	groupIndexMagic           = "DZGIDX01"
	groupIndexVersion         = uint32(2)
	groupIndexMaxSegmentRows  = 256
	groupIndexMaxSegmentSize  = 1 << 20
	groupIndexMaxRequestBytes = 4096
	groupIndexMaxSourceBytes  = 256
)

var errGroupLogIndexCorrupt = errors.New("group log index is corrupt")

func encodeGroupLogIndex(idx groupLogIndex) []byte {
	var body bytes.Buffer
	body.WriteString(groupIndexMagic)
	putIndexU32(&body, groupIndexVersion)
	flags := uint32(0)
	if idx.Version.Valid {
		flags |= 1
	}
	putIndexU32(&body, flags)
	putIndexU64(&body, idx.Version.Device)
	putIndexU64(&body, idx.Version.Inode)
	putIndexU64(&body, uint64(idx.Version.Size))
	putIndexU64(&body, uint64(idx.Version.Modified))
	putIndexU64(&body, uint64(idx.Version.Changed))
	putIndexU64(&body, uint64(idx.RawSize))
	putIndexU64(&body, uint64(idx.IndexedOffset))
	putIndexU64(&body, uint64(idx.AgentCount))
	putIndexU64(&body, uint64(idx.LineCount))
	body.Write(idx.TailDigest[:])
	putIndexBytes32(&body, idx.TailState)
	putIndexString32(&body, idx.Group)
	putIndexU32(&body, uint32(len(idx.Segments)))
	for _, segment := range idx.Segments {
		putIndexU64(&body, uint64(segment.Seq))
		putIndexU64(&body, uint64(segment.Offset))
		putIndexU64(&body, uint64(segment.AgentCount))
		body.Write(segment.Digest[:])
		putIndexBytes32(&body, segment.State)
	}
	putIndexU64(&body, uint64(len(idx.Offsets)))
	for _, offset := range idx.Offsets {
		putIndexU64(&body, uint64(offset))
	}
	putIndexU32(&body, uint32(len(idx.Requests)))
	for _, request := range idx.Requests {
		putIndexU64(&body, uint64(request.Seq))
		putIndexString16(&body, request.RequestID)
		putIndexString16(&body, request.Source)
	}
	sum := sha256.Sum256(body.Bytes())
	body.Write(sum[:])
	return body.Bytes()
}

func decodeGroupLogIndex(data []byte, expectedGroup string) (groupLogIndex, error) {
	if len(data) < len(groupIndexMagic)+4+sha256.Size {
		return groupLogIndex{}, errGroupLogIndexCorrupt
	}
	body := data[:len(data)-sha256.Size]
	sum := sha256.Sum256(body)
	if !bytes.Equal(sum[:], data[len(data)-sha256.Size:]) {
		return groupLogIndex{}, fmt.Errorf("%w: checksum", errGroupLogIndexCorrupt)
	}
	r := &groupIndexReader{data: body}
	idx, err := decodeGroupIndexHeader(r)
	if err != nil {
		return groupLogIndex{}, err
	}
	if idx.Segments, err = decodeGroupIndexSegments(r, idx); err != nil {
		return groupLogIndex{}, err
	}
	if idx.Offsets, err = decodeGroupIndexOffsets(r, idx); err != nil {
		return groupLogIndex{}, err
	}
	if idx.Requests, err = decodeGroupIndexRequests(r, idx); err != nil {
		return groupLogIndex{}, err
	}
	if r.err != nil {
		return groupLogIndex{}, r.err
	}
	if r.remaining() != 0 {
		return groupLogIndex{}, fmt.Errorf("%w: trailing bytes", errGroupLogIndexCorrupt)
	}
	if err := validateGroupLogIndex(idx, expectedGroup); err != nil {
		return groupLogIndex{}, err
	}
	return idx, nil
}

func decodeGroupIndexHeader(r *groupIndexReader) (groupLogIndex, error) {
	var idx groupLogIndex
	if string(r.take(len(groupIndexMagic))) != groupIndexMagic {
		return groupLogIndex{}, fmt.Errorf("%w: magic", errGroupLogIndexCorrupt)
	}
	if r.u32() != groupIndexVersion {
		return groupLogIndex{}, fmt.Errorf("%w: version", errGroupLogIndexCorrupt)
	}
	flags := r.u32()
	if flags&^uint32(1) != 0 {
		return groupLogIndex{}, fmt.Errorf("%w: flags", errGroupLogIndexCorrupt)
	}
	idx.Version.Valid = flags&1 != 0
	idx.Version.Device = r.u64()
	idx.Version.Inode = r.u64()
	idx.Version.Size = int64(r.u64())
	idx.Version.Modified = int64(r.u64())
	idx.Version.Changed = int64(r.u64())
	idx.RawSize = int64(r.u64())
	idx.IndexedOffset = int64(r.u64())
	idx.AgentCount = int64(r.u64())
	idx.LineCount = int64(r.u64())
	copy(idx.TailDigest[:], r.take(sha256.Size))
	idx.TailState = r.bytes32(4096)
	idx.Group = r.string32(256)
	if r.err != nil {
		return groupLogIndex{}, r.err
	}
	return idx, nil
}

func decodeGroupIndexSegments(r *groupIndexReader, idx groupLogIndex) ([]groupIndexSegment, error) {
	segmentCount := int(r.u32())
	if r.err != nil {
		return nil, r.err
	}
	if segmentCount < 0 || segmentCount > r.remaining()/60 {
		return nil, fmt.Errorf("%w: segment count", errGroupLogIndexCorrupt)
	}
	segments := make([]groupIndexSegment, 0, segmentCount)
	prevSeq, prevOffset, prevAgents := int64(0), int64(0), int64(0)
	for range segmentCount {
		segment := groupIndexSegment{
			Seq: int64(r.u64()), Offset: int64(r.u64()), AgentCount: int64(r.u64()),
		}
		copy(segment.Digest[:], r.take(sha256.Size))
		segment.State = r.bytes32(4096)
		if r.err != nil {
			return nil, r.err
		}
		if segment.Seq <= prevSeq || segment.Seq > idx.LineCount ||
			segment.Offset <= prevOffset || segment.Offset > idx.IndexedOffset ||
			segment.AgentCount < prevAgents || segment.AgentCount > idx.AgentCount {
			return nil, fmt.Errorf("%w: segment order", errGroupLogIndexCorrupt)
		}
		if !validGroupHashState(segment.State) {
			return nil, fmt.Errorf("%w: segment digest", errGroupLogIndexCorrupt)
		}
		prevSeq, prevOffset, prevAgents = segment.Seq, segment.Offset, segment.AgentCount
		segments = append(segments, segment)
	}
	return segments, nil
}

func decodeGroupIndexOffsets(r *groupIndexReader, idx groupLogIndex) ([]int64, error) {
	offsetCount := r.u64()
	if r.err != nil || offsetCount != uint64(idx.LineCount) || offsetCount > uint64(r.remaining()/8) {
		return nil, fmt.Errorf("%w: offset count", errGroupLogIndexCorrupt)
	}
	offsets := make([]int64, 0, int(offsetCount))
	prevOffset := int64(-1)
	for range int(offsetCount) {
		offset := int64(r.u64())
		if r.err != nil {
			return nil, r.err
		}
		if offset < 0 || offset <= prevOffset || offset >= idx.IndexedOffset {
			return nil, fmt.Errorf("%w: line offset", errGroupLogIndexCorrupt)
		}
		prevOffset = offset
		offsets = append(offsets, offset)
	}
	return offsets, nil
}

func decodeGroupIndexRequests(r *groupIndexReader, idx groupLogIndex) ([]groupIndexRequest, error) {
	requestCount := int(r.u32())
	if r.err != nil {
		return nil, r.err
	}
	if requestCount < 0 || requestCount > r.remaining()/12 {
		return nil, fmt.Errorf("%w: request count", errGroupLogIndexCorrupt)
	}
	requests := make([]groupIndexRequest, 0, requestCount)
	prevReqSeq := int64(0)
	for range requestCount {
		request := groupIndexRequest{
			Seq: int64(r.u64()), RequestID: r.string16(groupIndexMaxRequestBytes), Source: r.string16(groupIndexMaxSourceBytes),
		}
		if r.err != nil {
			return nil, r.err
		}
		if request.Seq <= prevReqSeq || request.Seq > idx.LineCount || request.RequestID == "" {
			return nil, fmt.Errorf("%w: request order", errGroupLogIndexCorrupt)
		}
		prevReqSeq = request.Seq
		requests = append(requests, request)
	}
	return requests, nil
}

func validateGroupLogIndex(idx groupLogIndex, expectedGroup string) error {
	if idx.Group != expectedGroup || idx.RawSize < 0 || idx.IndexedOffset < 0 ||
		idx.IndexedOffset > idx.RawSize || idx.LineCount < 0 || idx.AgentCount < 0 ||
		idx.AgentCount > idx.LineCount || idx.LineCount > idx.IndexedOffset ||
		(idx.Version.Valid && idx.Version.Size != idx.RawSize) {
		return fmt.Errorf("%w: bounds", errGroupLogIndexCorrupt)
	}
	if !validGroupHashState(idx.TailState) {
		return fmt.Errorf("%w: tail digest", errGroupLogIndexCorrupt)
	}
	return nil
}

type groupIndexReader struct {
	data []byte
	pos  int
	err  error
}

func (r *groupIndexReader) remaining() int {
	if r.pos > len(r.data) {
		return 0
	}
	return len(r.data) - r.pos
}

func (r *groupIndexReader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > r.remaining() {
		r.err = fmt.Errorf("%w: truncated", errGroupLogIndexCorrupt)
		return nil
	}
	value := r.data[r.pos : r.pos+n]
	r.pos += n
	return value
}

func (r *groupIndexReader) u32() uint32 {
	value := r.take(4)
	if r.err != nil {
		return 0
	}
	return binary.LittleEndian.Uint32(value)
}

func (r *groupIndexReader) u64() uint64 {
	value := r.take(8)
	if r.err != nil {
		return 0
	}
	return binary.LittleEndian.Uint64(value)
}

func (r *groupIndexReader) bytes32(limit int) []byte {
	length := int(r.u32())
	if r.err != nil || length < 0 || length > limit {
		if r.err == nil {
			r.err = fmt.Errorf("%w: field length", errGroupLogIndexCorrupt)
		}
		return nil
	}
	value := r.take(length)
	if r.err != nil {
		return nil
	}
	return append([]byte(nil), value...)
}

func (r *groupIndexReader) string32(limit int) string {
	return string(r.bytes32(limit))
}

func (r *groupIndexReader) string16(limit int) string {
	length := int(r.u16())
	if r.err != nil || length < 0 || length > limit {
		if r.err == nil {
			r.err = fmt.Errorf("%w: string length", errGroupLogIndexCorrupt)
		}
		return ""
	}
	return string(r.take(length))
}

func (r *groupIndexReader) u16() uint16 {
	value := r.take(2)
	if r.err != nil {
		return 0
	}
	return binary.LittleEndian.Uint16(value)
}

func putIndexU32(buf *bytes.Buffer, value uint32) {
	var raw [4]byte
	binary.LittleEndian.PutUint32(raw[:], value)
	buf.Write(raw[:])
}

func putIndexU64(buf *bytes.Buffer, value uint64) {
	var raw [8]byte
	binary.LittleEndian.PutUint64(raw[:], value)
	buf.Write(raw[:])
}

func putIndexBytes32(buf *bytes.Buffer, value []byte) {
	putIndexU32(buf, uint32(len(value)))
	buf.Write(value)
}

func putIndexString32(buf *bytes.Buffer, value string) {
	putIndexU32(buf, uint32(len(value)))
	buf.WriteString(value)
}

func putIndexString16(buf *bytes.Buffer, value string) {
	var raw [2]byte
	binary.LittleEndian.PutUint16(raw[:], uint16(len(value)))
	buf.Write(raw[:])
	buf.WriteString(value)
}
