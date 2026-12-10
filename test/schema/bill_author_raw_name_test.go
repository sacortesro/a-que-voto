package schema_test

import (
	"errors"
	"testing"

	"github.com/lib/pq"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

// Expected constraint names for migration 25 (bill author raw name).
// Normalization is the backend's job: the database only stores raw_name_norm.
const (
	authorRawNameCheck     = "bill_author_raw_name_check"
	authorRawNameNormCheck = "bill_author_raw_name_norm_check"
	authorRawNameUQ        = "bill_author_raw_name_uq"
	authorPersonUQ         = "bill_author_person_uq"
)

func TestBillAuthorRawName(t *testing.T) {
	db := dbtest.Open(t)

	const insertUnlinked = `INSERT INTO bill_author (bill_id, raw_name, raw_name_norm, role, raw_document_id)
		VALUES ($1, $2, $3, $4, $5)`
	const insertLinked = `INSERT INTO bill_author (bill_id, person_id, raw_name, raw_name_norm, role, raw_document_id)
		VALUES ($1, $2, $3, $4, $5, $6)`

	t.Run("raw_name without person accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(insertUnlinked, p.bill, "Juan Pérez", "juan perez", "autor", p.rawA)
		if err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})

	t.Run("person without raw_name rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_author (bill_id, person_id, raw_name_norm, raw_document_id)
			VALUES ($1, $2, 'ana prueba', $3)`, p.bill, p.person, p.rawA)
		assertNotNull(t, err, "raw_name")
	})

	t.Run("person without raw_name_norm rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(`INSERT INTO bill_author (bill_id, person_id, raw_name, raw_document_id)
			VALUES ($1, $2, 'Ana Prueba', $3)`, p.bill, p.person, p.rawA)
		assertNotNull(t, err, "raw_name_norm")
	})

	t.Run("blank raw_name rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(insertUnlinked, p.bill, "   ", "x", "autor", p.rawA)
		dbtest.AssertConstraint(t, err, authorRawNameCheck)
	})

	t.Run("blank raw_name_norm rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(insertUnlinked, p.bill, "Juan", "   ", "autor", p.rawA)
		dbtest.AssertConstraint(t, err, authorRawNameNormCheck)
	})

	t.Run("tab and newline only raw_name rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(insertUnlinked, p.bill, "\t\n \r", "x", "autor", p.rawA)
		dbtest.AssertConstraint(t, err, authorRawNameCheck)
	})

	t.Run("tab and newline only raw_name_norm rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		_, err := p.tx.Exec(insertUnlinked, p.bill, "Juan", "\t\n \r", "autor", p.rawA)
		dbtest.AssertConstraint(t, err, authorRawNameNormCheck)
	})

	t.Run("same norm same bill and role rejected even if raw_name differs", func(t *testing.T) {
		p := newProvenance(t, db)
		if _, err := p.tx.Exec(insertUnlinked, p.bill, "Juan Pérez", "juan perez", "autor", p.rawA); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		_, err := p.tx.Exec(insertUnlinked, p.bill, "JUAN PEREZ", "juan perez", "autor", p.rawA)
		dbtest.AssertConstraint(t, err, authorRawNameUQ)
	})

	t.Run("same norm different role accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		if _, err := p.tx.Exec(insertUnlinked, p.bill, "Juan Pérez", "juan perez", "autor", p.rawA); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		if _, err := p.tx.Exec(insertUnlinked, p.bill, "Juan Pérez", "juan perez", "coautor", p.rawA); err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})

	t.Run("same person twice same bill and role rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		if _, err := p.tx.Exec(insertLinked, p.bill, p.person, "Ana Prueba", "ana prueba", "autor", p.rawA); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		_, err := p.tx.Exec(insertLinked, p.bill, p.person, "A. Prueba", "a prueba", "autor", p.rawA)
		dbtest.AssertConstraint(t, err, authorPersonUQ)
	})

	t.Run("two unlinked authors with different norms accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		if _, err := p.tx.Exec(insertUnlinked, p.bill, "Juan Pérez", "juan perez", "autor", p.rawA); err != nil {
			t.Fatalf("first insert: %v", err)
		}
		if _, err := p.tx.Exec(insertUnlinked, p.bill, "Luis Gómez", "luis gomez", "autor", p.rawA); err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})
}

// assertAppendOnly checks the error forbid_update raises on bill_author.
func assertAppendOnly(t *testing.T, err error) {
	t.Helper()
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		t.Fatalf("want append-only rejection, got %v", err)
	}
	if pqErr.Code != "P0001" || pqErr.Message != "bill_author is append-only" {
		t.Fatalf("got code %s message %q, want P0001 %q", pqErr.Code, pqErr.Message, "bill_author is append-only")
	}
}

// TestBillAuthorLinking documents how an unlinked author gets its person:
// bill_author is append-only, so linking is delete + insert, never update.
func TestBillAuthorLinking(t *testing.T) {
	db := dbtest.Open(t)

	insertUnlinked := func(t *testing.T, p provenance) string {
		t.Helper()
		var id string
		err := p.tx.QueryRow(`INSERT INTO bill_author (bill_id, raw_name, raw_name_norm, role, raw_document_id)
			VALUES ($1, 'Ana Prueba', 'ana prueba', 'autor', $2) RETURNING id`, p.bill, p.rawA).Scan(&id)
		if err != nil {
			t.Fatalf("insert unlinked: %v", err)
		}
		return id
	}

	t.Run("linking by update rejected", func(t *testing.T) {
		p := newProvenance(t, db)
		id := insertUnlinked(t, p)
		_, err := p.tx.Exec(`UPDATE bill_author SET person_id = $1 WHERE id = $2`, p.person, id)
		assertAppendOnly(t, err)
	})

	t.Run("linking by delete then insert accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		id := insertUnlinked(t, p)
		if _, err := p.tx.Exec(`DELETE FROM bill_author WHERE id = $1`, id); err != nil {
			t.Fatalf("delete unlinked: %v", err)
		}
		_, err := p.tx.Exec(`INSERT INTO bill_author (bill_id, person_id, raw_name, raw_name_norm, role, raw_document_id)
			VALUES ($1, $2, 'Ana Prueba', 'ana prueba', 'autor', $3)`, p.bill, p.person, p.rawA)
		if err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
	})
}
