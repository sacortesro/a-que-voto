package ingest_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sacortesro/a-que-voto/internal/ingest"
)

func TestFingerprint(t *testing.T) {
	bill := ingest.Bill{ExternalID: 5, Title: "t", Authors: []ingest.Author{{RawName: "Ana"}}}
	payload, a, err := ingest.Fingerprint("v1", bill)
	if err != nil || len(a) != 32 || !strings.Contains(string(payload), `"Ana"`) {
		t.Fatalf("payload %s, sum len %d, err %v", payload, len(a), err)
	}
	_, again, _ := ingest.Fingerprint("v1", bill)
	_, bumped, _ := ingest.Fingerprint("v2", bill)
	bill.Title = "other"
	_, changed, _ := ingest.Fingerprint("v1", bill)
	if !bytes.Equal(a, again) {
		t.Error("same input gave different hashes")
	}
	if bytes.Equal(a, bumped) || bytes.Equal(a, changed) {
		t.Error("version bump or changed bill kept the hash")
	}
}
