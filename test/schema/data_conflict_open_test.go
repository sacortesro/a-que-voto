package schema_test

import (
	"database/sql"
	"testing"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

const dataConflictOpenUQ = "data_conflict_open_uq"

func TestDataConflictOpen(t *testing.T) {
	db := dbtest.Open(t)

	const insert = `INSERT INTO data_conflict (entity_type, entity_id, field, candidate_values, status)
		VALUES ('bill', $1, 'title', '{"a":"x","b":"y"}', $2)`

	newTx := func(t *testing.T) (*sql.Tx, string) {
		return dbtest.Begin(t, db), uuid.NewString()
	}

	t.Run("second open for same key rejected", func(t *testing.T) {
		tx, id := newTx(t)
		if _, err := tx.Exec(insert, id, "open"); err != nil {
			t.Fatalf("first open: %v", err)
		}
		_, err := tx.Exec(insert, id, "open")
		dbtest.AssertConstraint(t, err, dataConflictOpenUQ)
	})

	t.Run("open accepted after resolved", func(t *testing.T) {
		tx, id := newTx(t)
		if _, err := tx.Exec(insert, id, "resolved"); err != nil {
			t.Fatalf("resolved: %v", err)
		}
		if _, err := tx.Exec(insert, id, "open"); err != nil {
			t.Fatalf("open after resolved: %v", err)
		}
	})

	t.Run("two resolved accepted", func(t *testing.T) {
		tx, id := newTx(t)
		for i := 0; i < 2; i++ {
			if _, err := tx.Exec(insert, id, "resolved"); err != nil {
				t.Fatalf("resolved #%d: %v", i+1, err)
			}
		}
	})

	t.Run("ignored does not block open", func(t *testing.T) {
		tx, id := newTx(t)
		if _, err := tx.Exec(insert, id, "ignored"); err != nil {
			t.Fatalf("ignored: %v", err)
		}
		if _, err := tx.Exec(insert, id, "open"); err != nil {
			t.Fatalf("open after ignored: %v", err)
		}
	})

	t.Run("different field does not conflict", func(t *testing.T) {
		tx, id := newTx(t)
		if _, err := tx.Exec(insert, id, "open"); err != nil {
			t.Fatalf("first: %v", err)
		}
		_, err := tx.Exec(`INSERT INTO data_conflict (entity_type, entity_id, field, candidate_values)
			VALUES ('bill', $1, 'status', '{}')`, id)
		if err != nil {
			t.Fatalf("other field: %v", err)
		}
	})
}
