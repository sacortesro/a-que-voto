package schema_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/lib/pq"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

// Expected constraint names for migrations 23 and 24 (bill provenance).
const (
	stageEventRawSourceFK = "bill_stage_event_raw_document_source_fkey"
	stageEventSourceUQ    = "bill_stage_event_source_uq"
	documentReferenceUQ   = "bill_document_reference_uq"
)

// provenance holds the rows every provenance test needs.
type provenance struct {
	tx       *sql.Tx
	term     int16
	sourceA  int16
	sourceB  int16
	rawA     string // raw_document of sourceA
	rawB     string // raw_document of sourceB
	bill     string
	otherBil string
	person   string
	mandate  string
}

func newSource(t *testing.T, tx *sql.Tx, code string) int16 {
	t.Helper()
	var id int16
	err := tx.QueryRow(`INSERT INTO source (code, base_url, priority) VALUES ($1, 'https://example.test', 1) RETURNING id`,
		code).Scan(&id)
	if err != nil {
		t.Fatalf("create source %s: %v", code, err)
	}
	return id
}

func newRaw(t *testing.T, tx *sql.Tx, sourceID int16, url string) string {
	t.Helper()
	var id string
	err := tx.QueryRow(`INSERT INTO raw_document (source_id, url, content_sha256, fetched_at)
		VALUES ($1, $2, decode(repeat('ab', 32), 'hex'), now()) RETURNING id::text`, sourceID, url).Scan(&id)
	if err != nil {
		t.Fatalf("create raw_document %s: %v", url, err)
	}
	return id
}

func newBill(t *testing.T, tx *sql.Tx, term int16, number, raw string) string {
	t.Helper()
	var id string
	err := tx.QueryRow(`INSERT INTO bill (title, chamber_number, kind, initiative,
			current_stage, current_result, term_id, raw_document_id)
		VALUES ('t', $1, 'ley', 'legislativa', 'radicado', 'PENDIENTE', $2, $3) RETURNING id::text`,
		number, term, raw).Scan(&id)
	if err != nil {
		t.Fatalf("create bill %s: %v", number, err)
	}
	return id
}

func newProvenance(t *testing.T, db *sql.DB) provenance {
	t.Helper()
	tx := dbtest.Begin(t, db)
	p := provenance{tx: tx}
	p.term = insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
	p.sourceA = newSource(t, tx, "prov-a")
	p.sourceB = newSource(t, tx, "prov-b")
	p.rawA = newRaw(t, tx, p.sourceA, "https://example.test/a")
	p.rawB = newRaw(t, tx, p.sourceB, "https://example.test/b")
	p.bill = newBill(t, tx, p.term, "1/2026C", p.rawA)
	p.otherBil = newBill(t, tx, p.term, "2/2026C", p.rawA)
	if err := tx.QueryRow(`INSERT INTO person (full_name) VALUES ('Ana Prueba') RETURNING id::text`).Scan(&p.person); err != nil {
		t.Fatalf("create person: %v", err)
	}
	err := tx.QueryRow(`INSERT INTO mandate (person_id, term_id, chamber, start_date, status)
		VALUES ($1, $2, 'camara', '2100-01-01', 'activo') RETURNING id::text`, p.person, p.term).Scan(&p.mandate)
	if err != nil {
		t.Fatalf("create mandate: %v", err)
	}
	return p
}

// assertNotNull checks a NOT NULL violation. lib/pq leaves Constraint empty
// for these, so the code and column are asserted instead.
func assertNotNull(t *testing.T, err error, column string) {
	t.Helper()
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		t.Fatalf("want not-null violation on %q, got %v", column, err)
	}
	if pqErr.Code != "23502" || pqErr.Column != column {
		t.Fatalf("got code %s column %q, want 23502 column %q (err: %v)", pqErr.Code, pqErr.Column, column, err)
	}
}

func TestBillProvenanceRequired(t *testing.T) {
	db := dbtest.Open(t)

	t.Run("bill without raw_document rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill (title, chamber_number, kind, initiative,
				current_stage, current_result, term_id)
			VALUES ('t', '9/2026C', 'ley', 'legislativa', 'radicado', 'PENDIENTE', $1)`, p.term)
		assertNotNull(t, err, "raw_document_id")
	})

	t.Run("bill_author without raw_document rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_author (bill_id, person_id, raw_name, raw_name_norm) VALUES ($1, $2, 'Ana Prueba', 'ana prueba')`, p.bill, p.person)
		assertNotNull(t, err, "raw_document_id")
	})

	t.Run("bill_author with raw_document accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_author (bill_id, person_id, raw_name, raw_name_norm, raw_document_id)
			VALUES ($1, $2, 'Ana Prueba', 'ana prueba', $3)`,
			p.bill, p.person, p.rawA)
		if err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})

	t.Run("bill_rapporteur without raw_document rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_rapporteur (bill_id, mandate_id, stage) VALUES ($1, $2, 'radicado')`,
			p.bill, p.mandate)
		assertNotNull(t, err, "raw_document_id")
	})

	t.Run("bill_rapporteur with raw_document accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_rapporteur (bill_id, mandate_id, stage, raw_document_id)
			VALUES ($1, $2, 'radicado', $3)`, p.bill, p.mandate, p.rawA)
		if err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})

	t.Run("bill_relation without raw_document rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_relation (bill_id, related_bill_id, kind)
			VALUES ($1, $2, 'acumulado')`, p.bill, p.otherBil)
		assertNotNull(t, err, "raw_document_id")
	})

	t.Run("bill_relation with raw_document accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_relation (bill_id, related_bill_id, kind, raw_document_id)
			VALUES ($1, $2, 'acumulado', $3)`, p.bill, p.otherBil, p.rawA)
		if err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})

	t.Run("source_record without raw_document rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO source_record (source_id, entity_type, external_id, payload,
				payload_sha256, first_seen_at, last_seen_at)
			VALUES ($1, 'bill', 'x', '{}', decode(repeat('cd', 32), 'hex'), now(), now())`, p.sourceA)
		assertNotNull(t, err, "raw_document_id")
	})

	t.Run("source_record raw_document from another source rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO source_record (source_id, entity_type, external_id, payload,
				payload_sha256, raw_document_id, first_seen_at, last_seen_at)
			VALUES ($1, 'bill', 'x', '{}', decode(repeat('cd', 32), 'hex'), $2, now(), now())`, p.sourceA, p.rawB)
		dbtest.AssertConstraint(t, err, "source_record_raw_document_source_fkey")
	})

	t.Run("source_record with matching raw_document accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO source_record (source_id, entity_type, external_id, payload,
				payload_sha256, raw_document_id, first_seen_at, last_seen_at)
			VALUES ($1, 'bill', 'x', '{}', decode(repeat('cd', 32), 'hex'), $2, now(), now())`, p.sourceA, p.rawA)
		if err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})

	for _, col := range []string{"source_id", "url", "fetched_at"} {
		t.Run("raw_document without "+col+" rejected", func(t *testing.T) {
			p := newProvenance(t, db)
			args := map[string]any{"source_id": p.sourceA, "url": "https://example.test/n", "fetched_at": time.Now()}
			args[col] = nil
			_, err := p.tx.Exec(`INSERT INTO raw_document (source_id, url, content_sha256, fetched_at)
				VALUES ($1, $2, decode(repeat('ef', 32), 'hex'), $3)`,
				args["source_id"], args["url"], args["fetched_at"])
			assertNotNull(t, err, col)
		})
	}
}

func TestBillStageEventProvenance(t *testing.T) {
	db := dbtest.Open(t)

	insertEvent := func(p provenance, source, raw any, occurred any) error {
		_, err := p.tx.Exec(`INSERT INTO bill_stage_event (bill_id, stage, result, occurred_at, source_id, raw_document_id)
			VALUES ($1, 'radicado', 'PENDIENTE', $2, $3, $4)`, p.bill, occurred, source, raw)
		return err
	}

	t.Run("without raw_document rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		assertNotNull(t, insertEvent(p, p.sourceA, nil, "2100-02-01"), "raw_document_id")
	})

	t.Run("without source rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		assertNotNull(t, insertEvent(p, nil, p.rawA, "2100-02-01"), "source_id")
	})

	t.Run("source different from raw_document source rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		dbtest.AssertConstraint(t, insertEvent(p, p.sourceB, p.rawA, "2100-02-01"), stageEventRawSourceFK)
	})

	t.Run("matching source and raw_document accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		if err := insertEvent(p, p.sourceA, p.rawA, "2100-02-01"); err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})

	t.Run("same event from two sources accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		if err := insertEvent(p, p.sourceA, p.rawA, "2100-02-01"); err != nil {
			t.Fatalf("first source: %v", err)
		}
		if err := insertEvent(p, p.sourceB, p.rawB, "2100-02-01"); err != nil {
			t.Fatalf("second source: %v", err)
		}
	})

	t.Run("same event twice from one source rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		if err := insertEvent(p, p.sourceA, p.rawA, "2100-02-01"); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		dbtest.AssertConstraint(t, insertEvent(p, p.sourceA, p.rawA, "2100-02-01"), stageEventSourceUQ)
	})

	t.Run("undated event rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		assertNotNull(t, insertEvent(p, p.sourceA, p.rawA, nil), "occurred_at")
	})

	t.Run("dated event accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		if err := insertEvent(p, p.sourceA, p.rawA, "2100-03-01"); err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})
}

func TestBillDocumentReference(t *testing.T) {
	db := dbtest.Open(t)

	insertDoc := func(p provenance, kind string, url, raw any) error {
		_, err := p.tx.Exec(`INSERT INTO bill_document (bill_id, kind, url, raw_document_id)
			VALUES ($1, $2, $3, $4)`, p.bill, kind, url, raw)
		return err
	}

	t.Run("without url rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		assertNotNull(t, insertDoc(p, "texto_radicado", nil, p.rawA), "url")
	})

	t.Run("without raw_document rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		assertNotNull(t, insertDoc(p, "texto_radicado", "https://example.test/d.pdf", nil), "raw_document_id")
	})

	t.Run("duplicate bill kind url rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		if err := insertDoc(p, "texto_radicado", "https://example.test/d.pdf", p.rawA); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		dbtest.AssertConstraint(t, insertDoc(p, "texto_radicado", "https://example.test/d.pdf", p.rawA), documentReferenceUQ)
	})

	t.Run("same url other kind accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		if err := insertDoc(p, "texto_radicado", "https://example.test/d.pdf", p.rawA); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		if err := insertDoc(p, "acta", "https://example.test/d.pdf", p.rawA); err != nil {
			t.Fatalf("other kind: %v", err)
		}
	})
}

// RF-06: every provenance column is NOT NULL in the catalog.
func TestProvenanceColumnsNotNull(t *testing.T) {
	db := dbtest.Open(t)

	nullable := func(table, column string) string {
		var v string
		err := db.QueryRow(`SELECT is_nullable FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, column).Scan(&v)
		if err != nil {
			t.Fatalf("%s.%s: %v", table, column, err)
		}
		return v
	}

	// Control: the query reports YES for a column known to be nullable.
	if got := nullable("raw_document", "content_type"); got != "YES" {
		t.Fatalf("control raw_document.content_type is_nullable = %q, want YES", got)
	}

	for _, table := range []string{"bill", "bill_author", "bill_rapporteur", "bill_relation",
		"bill_stage_event", "bill_document", "source_record"} {
		t.Run(table+".raw_document_id", func(t *testing.T) {
			if got := nullable(table, "raw_document_id"); got != "NO" {
				t.Fatalf("is_nullable = %q, want NO", got)
			}
		})
	}
	t.Run("bill_stage_event.source_id", func(t *testing.T) {
		if got := nullable("bill_stage_event", "source_id"); got != "NO" {
			t.Fatalf("is_nullable = %q, want NO", got)
		}
	})
}
