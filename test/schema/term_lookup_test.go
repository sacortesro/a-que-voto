package schema_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/test/dbtest"
)

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestGetTermByDate(t *testing.T) {
	db := dbtest.Open(t)
	q := database.New(db)
	ctx := context.Background()

	for _, tc := range []struct{ name, date string }{
		{"first day", "2026-07-20"},
		{"middle", "2026-12-03"},
		{"last day", "2030-07-19"},
	} {
		t.Run("inside: "+tc.name, func(t *testing.T) {
			got, err := q.GetTermByDate(ctx, day(tc.date))
			if err != nil || got.Label != "2026 - 2030" {
				t.Fatalf("got %q, %v, want 2026 - 2030", got.Label, err)
			}
		})
	}
	for _, date := range []string{"2026-07-19", "2030-07-20", "2019-01-01"} {
		t.Run("outside: "+date, func(t *testing.T) {
			if _, err := q.GetTermByDate(ctx, day(date)); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("err = %v, want sql.ErrNoRows", err)
			}
		})
	}
}

func TestGetLegislatureByDate(t *testing.T) {
	db := dbtest.Open(t)
	q := database.New(db)
	ctx := context.Background()

	for _, tc := range []struct{ date, label string }{
		{"2026-07-20", "2026 - 2027"},
		{"2027-07-19", "2026 - 2027"},
		{"2027-07-20", "2027 - 2028"},
		{"2030-07-19", "2029 - 2030"},
	} {
		t.Run(tc.date, func(t *testing.T) {
			got, err := q.GetLegislatureByDate(ctx, day(tc.date))
			if err != nil || got.Label != tc.label {
				t.Fatalf("got %q, %v, want %s", got.Label, err, tc.label)
			}
		})
	}
	for _, date := range []string{"2026-07-19", "2030-07-20"} {
		t.Run("outside: "+date, func(t *testing.T) {
			if _, err := q.GetLegislatureByDate(ctx, day(date)); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("err = %v, want sql.ErrNoRows", err)
			}
		})
	}
}

func TestGetSourceRecordHash(t *testing.T) {
	db := dbtest.Open(t)
	ctx := context.Background()

	t.Run("missing is sql.ErrNoRows", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := database.New(p.tx).GetSourceRecordHash(ctx, database.GetSourceRecordHashParams{
			SourceID: p.sourceA, EntityType: "bill", ExternalID: "nope"})
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("err = %v, want sql.ErrNoRows", err)
		}
	})

	t.Run("present returns hash and entity id, scoped by source", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)
		sum := sha256.Sum256([]byte("payload"))
		entity := uuid.New()
		_, err := q.UpsertSourceRecord(ctx, database.UpsertSourceRecordParams{
			SourceID: p.sourceA, EntityType: "bill", ExternalID: "ext-1",
			Payload: json.RawMessage(`{}`), PayloadSha256: sum[:],
			RawDocumentID: uuid.MustParse(p.rawA), SeenAt: time.Now(),
			EntityID: uuid.NullUUID{UUID: entity, Valid: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := q.GetSourceRecordHash(ctx, database.GetSourceRecordHashParams{
			SourceID: p.sourceA, EntityType: "bill", ExternalID: "ext-1"})
		if err != nil || !bytes.Equal(got.PayloadSha256, sum[:]) || got.EntityID.UUID != entity {
			t.Fatalf("got %x %v, %v", got.PayloadSha256, got.EntityID, err)
		}
		_, err = q.GetSourceRecordHash(ctx, database.GetSourceRecordHashParams{
			SourceID: p.sourceB, EntityType: "bill", ExternalID: "ext-1"})
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("other source err = %v, want sql.ErrNoRows", err)
		}
	})
}
