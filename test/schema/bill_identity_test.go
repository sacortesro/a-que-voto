package schema_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/lib/pq"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

// Expected constraint names for migration 21 (bill identity).
const (
	chamberNumberUQ    = "bill_chamber_number_uq"
	senateNumberUQ     = "bill_senate_number_uq"
	hasNumberCheck     = "bill_has_number_check"
	chamberFormatCheck = "bill_chamber_number_format_check"
	senateFormatCheck  = "bill_senate_number_format_check"
)

// insertTerm creates a term and returns its id.
func insertTerm(t *testing.T, tx *sql.Tx, label, start, end string) int16 {
	t.Helper()
	var id int16
	err := tx.QueryRow(`INSERT INTO term (label, start_date, end_date) VALUES ($1, $2, $3) RETURNING id`,
		label, start, end).Scan(&id)
	if err != nil {
		t.Fatalf("create term %s: %v", label, err)
	}
	return id
}

// insertBill inserts a minimal valid bill with the given identity columns.
func insertBill(tx *sql.Tx, chamber, senate sql.NullString, termID sql.NullInt16) error {
	raw, err := anyRawDocument(tx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO bill (title, chamber_number, senate_number, kind, initiative,
			current_stage, current_result, term_id, raw_document_id)
		VALUES ('t', $1, $2, 'ley', 'legislativa', 'radicado', 'PENDIENTE', $3, $4)`,
		chamber, senate, termID, raw)
	return err
}

// anyRawDocument creates a source and raw document, so bills have provenance.
func anyRawDocument(tx *sql.Tx) (string, error) {
	var raw string
	err := tx.QueryRow(`WITH s AS (
			INSERT INTO source (code, base_url, priority)
			VALUES ('raw-' || uuidv7()::text, 'https://example.test', 1) RETURNING id)
		INSERT INTO raw_document (source_id, url, content_sha256, fetched_at)
		SELECT id, 'https://example.test/x', decode(repeat('ab', 32), 'hex'), now() FROM s
		RETURNING id::text`).Scan(&raw)
	return raw, err
}

func ns(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
func nt(id int16) sql.NullInt16  { return sql.NullInt16{Int16: id, Valid: true} }

func TestBillIdentity(t *testing.T) {
	db := dbtest.Open(t)

	t.Run("rejects duplicate chamber_number in same term", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		term := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
		if err := insertBill(tx, ns("123/2026C"), ns(""), nt(term)); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		err := insertBill(tx, ns("123/2026C"), ns(""), nt(term))
		dbtest.AssertConstraint(t, err, chamberNumberUQ)
	})

	t.Run("rejects duplicate senate_number in same term", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		term := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
		if err := insertBill(tx, ns(""), ns("123/2026S"), nt(term)); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		err := insertBill(tx, ns(""), ns("123/2026S"), nt(term))
		dbtest.AssertConstraint(t, err, senateNumberUQ)
	})

	t.Run("accepts same chamber_number in another term", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		t1 := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
		t2 := insertTerm(t, tx, "t-b", "2104-01-01", "2107-12-31")
		if err := insertBill(tx, ns("123/2026C"), ns(""), nt(t1)); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		if err := insertBill(tx, ns("123/2026C"), ns(""), nt(t2)); err != nil {
			t.Fatalf("same number in another term: %v", err)
		}
	})

	t.Run("accepts chamber and senate numbers in same term", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		term := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
		if err := insertBill(tx, ns("123/2026C"), ns(""), nt(term)); err != nil {
			t.Fatalf("chamber bill: %v", err)
		}
		if err := insertBill(tx, ns(""), ns("123/2026S"), nt(term)); err != nil {
			t.Fatalf("senate bill: %v", err)
		}
	})

	t.Run("rejects a bill with neither number", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		term := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
		err := insertBill(tx, ns(""), ns(""), nt(term))
		dbtest.AssertConstraint(t, err, hasNumberCheck)
	})

	t.Run("rejects NULL term_id", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		err := insertBill(tx, ns("123/2026C"), ns(""), sql.NullInt16{})
		if err == nil {
			t.Fatal("want rejection of NULL term_id, got no error")
		}
		// lib/pq leaves Constraint empty for not-null violations; match code + column.
		var pqErr *pq.Error
		if !errors.As(err, &pqErr) || pqErr.Code != "23502" || pqErr.Column != "term_id" {
			t.Fatalf("want not-null violation on term_id, got %v", err)
		}
	})

	formats := []struct {
		name    string
		chamber string
		senate  string
		want    string // constraint expected to reject; "" means accepted
	}{
		{"chamber_number 123/2026C accepted", "123/2026C", "", ""},
		{"senate_number 123/2026S accepted", "", "123/2026S", ""},
		{"chamber_number with S suffix rejected", "123/2026S", "", chamberFormatCheck},
		{"senate_number with C suffix rejected", "", "123/2026C", senateFormatCheck},
		{"chamber_number without year rejected", "123", "", chamberFormatCheck},
		{"senate_number without year rejected", "", "123", senateFormatCheck},
		{"chamber_number with leading zero rejected", "045/2026C", "", chamberFormatCheck},
		{"senate_number with leading zero rejected", "", "045/2026S", senateFormatCheck},
		{"chamber_number 45/2026C accepted", "45/2026C", "", ""},
		{"senate_number 45/2026S accepted", "", "45/2026S", ""},
	}
	for _, tt := range formats {
		t.Run(tt.name, func(t *testing.T) {
			tx := dbtest.Begin(t, db)
			term := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
			err := insertBill(tx, ns(tt.chamber), ns(tt.senate), nt(term))
			if tt.want == "" {
				if err != nil {
					t.Fatalf("want accepted, got %v", err)
				}
				return
			}
			dbtest.AssertConstraint(t, err, tt.want)
		})
	}

	// A zero-padded alias must not slip in next to the canonical number.
	t.Run("rejects 045/2026S alongside 45/2026S in same term", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		term := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
		if err := insertBill(tx, ns(""), ns("45/2026S"), nt(term)); err != nil {
			t.Fatalf("canonical insert: %v", err)
		}
		err := insertBill(tx, ns(""), ns("045/2026S"), nt(term))
		dbtest.AssertConstraint(t, err, senateFormatCheck)
	})
}
