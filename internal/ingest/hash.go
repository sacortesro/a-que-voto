package ingest

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// Fingerprint returns the JSON payload stored for a bill and the hash that decides whether
// a rerun can be skipped: sha256(version + payload). Bumping the mapper version forces a rewrite.
func Fingerprint(version string, b Bill) (payload, sum []byte, err error) {
	payload, err = json.Marshal(b)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal bill: %w", err)
	}
	h := sha256.Sum256(append([]byte(version), payload...))
	return payload, h[:], nil
}
