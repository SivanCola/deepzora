package sessionui

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/SivanCola/deepzora/internal/sqlitepurge"
)

// PreparePurgeRecovery reclaims legacy free pages and returns only identities.
// Older builds could leave submissions behind after removing the composer.
func (s *Store) PreparePurgeRecovery(ctx context.Context, keys []string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) || len(keys) == 0 {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if err := s.open(); err != nil {
		return nil, err
	}
	if err := sqlitepurge.CompactLegacy(ctx, s.db, nil); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `WITH inputs(kind,key) AS (
 SELECT kind,key FROM records WHERE kind IN ('composer','submission')
 UNION ALL SELECT kind,key FROM conflicts WHERE kind IN ('composer','submission')
 )
 SELECT value FROM json_each(?) INTERSECT
 SELECT CASE WHEN kind='submission' THEN substr(key,1,instr(key,'/')-1) ELSE key END FROM inputs`, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, rows.Err()
}
