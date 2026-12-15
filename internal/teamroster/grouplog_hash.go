package teamroster

import (
	"crypto/sha256"
	"encoding/json"
	"hash"
)

// SHA-256 binary state includes plaintext from the unfinished block. Persist
// only complete blocks and the length of the suffix to reread from JSONL.
type groupPrefixHash struct {
	blocks hash.Hash
	suffix []byte
}

func (h *groupPrefixHash) add(encoded []byte) {
	row := append(encoded, '\n')
	n := (len(h.suffix) + len(row)) % sha256.BlockSize
	if n > len(row) {
		h.suffix = append(h.suffix, row...)
		return
	}
	_, _ = h.blocks.Write(h.suffix)
	_, _ = h.blocks.Write(row[:len(row)-n])
	h.suffix = row[len(row)-n:]
}

func (h groupPrefixHash) checkpoint() ([]byte, [sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	state, ok := marshalGroupHash(h.blocks)
	if !ok {
		return nil, digest, errGroupLogNotIndexable
	}
	full, ok := newGroupHash(state)
	if !ok {
		return nil, digest, errGroupLogNotIndexable
	}
	_, _ = full.Write(h.suffix)
	copy(digest[:], full.Sum(nil))
	return append(state, byte(len(h.suffix))), digest, nil
}

func validGroupHashState(state []byte) bool {
	if len(state) < 2 || state[len(state)-1] >= sha256.BlockSize {
		return false
	}
	_, ok := newGroupHash(state[:len(state)-1])
	return ok
}

func (idx groupLogIndex) resumeHash(path string, seq int64, state []byte, want [sha256.Size]byte) (groupPrefixHash, error) {
	var h groupPrefixHash
	if !validGroupHashState(state) {
		return h, errGroupLogIndexCorrupt
	}
	h.blocks, _ = newGroupHash(state[:len(state)-1])
	n := int(state[len(state)-1])
	for n > 0 && seq > 0 {
		lines, err := readGroupIndexLines(path, idx, seq, seq)
		if err != nil {
			return h, err
		}
		row, err := json.Marshal(lines[0])
		if err != nil {
			return h, err
		}
		row = append(row, '\n')
		take := min(len(row), n)
		h.suffix = append(row[len(row)-take:], h.suffix...)
		n -= take
		seq--
	}
	_, got, err := h.checkpoint()
	if err != nil || n != 0 || got != want {
		return h, errGroupLogIndexCorrupt
	}
	return h, nil
}
