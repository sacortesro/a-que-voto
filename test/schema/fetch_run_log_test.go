package schema_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

type runLogFixture struct {
	tx     *sql.Tx
	run    string
	source int
}

func newRunLog(t *testing.T, db *sql.DB) runLogFixture {
	t.Helper()
	tx := dbtest.Begin(t, db)
	f := runLogFixture{tx: tx}
	if err := tx.QueryRow(`INSERT INTO source (code, base_url, priority) VALUES ($1, 'https://x.test', 1) RETURNING id`,
		"runlog-"+uuid.NewString()).Scan(&f.source); err != nil {
		t.Fatalf("source: %v", err)
	}
	if err := tx.QueryRow(`INSERT INTO fetch_run (job, status) VALUES ('runlog.test', 'running') RETURNING id::text`).Scan(&f.run); err != nil {
		t.Fatalf("fetch_run: %v", err)
	}
	return f
}

func TestFetchRunCounters(t *testing.T) {
	db := dbtest.Open(t)

	for _, col := range []string{"items_created", "items_updated", "items_failed"} {
		t.Run(col+" negative rejected", func(t *testing.T) {
			f := newRunLog(t, db)
			_, err := f.tx.Exec(`UPDATE fetch_run SET `+col+` = -1 WHERE id = $1`, f.run)
			dbtest.AssertConstraint(t, err, "fetch_run_"+col+"_check")
		})
		t.Run(col+" zero and null accepted", func(t *testing.T) {
			f := newRunLog(t, db)
			if _, err := f.tx.Exec(`UPDATE fetch_run SET `+col+` = 0 WHERE id = $1`, f.run); err != nil {
				t.Fatalf("zero: %v", err)
			}
			if _, err := f.tx.Exec(`UPDATE fetch_run SET `+col+` = NULL WHERE id = $1`, f.run); err != nil {
				t.Fatalf("null: %v", err)
			}
		})
	}
}

func TestFetchRunError(t *testing.T) {
	db := dbtest.Open(t)

	const insert = `INSERT INTO fetch_run_error (fetch_run_id, source_id, item_ref, message) VALUES ($1, $2, $3, $4)`

	t.Run("valid error accepted, item_ref optional", func(t *testing.T) {
		f := newRunLog(t, db)
		if _, err := f.tx.Exec(insert, f.run, f.source, "person 7", "boom"); err != nil {
			t.Fatalf("with ref: %v", err)
		}
		if _, err := f.tx.Exec(insert, f.run, f.source, nil, "boom"); err != nil {
			t.Fatalf("without ref: %v", err)
		}
	})

	t.Run("run required", func(t *testing.T) {
		f := newRunLog(t, db)
		_, err := f.tx.Exec(insert, nil, f.source, "x", "boom")
		assertNotNull(t, err, "fetch_run_id")
	})

	t.Run("unknown run rejected", func(t *testing.T) {
		f := newRunLog(t, db)
		_, err := f.tx.Exec(insert, uuid.NewString(), f.source, "x", "boom")
		dbtest.AssertConstraint(t, err, "fetch_run_error_fetch_run_id_fkey")
	})

	t.Run("source required", func(t *testing.T) {
		f := newRunLog(t, db)
		_, err := f.tx.Exec(insert, f.run, nil, "x", "boom")
		assertNotNull(t, err, "source_id")
	})

	t.Run("unknown source rejected", func(t *testing.T) {
		f := newRunLog(t, db)
		_, err := f.tx.Exec(insert, f.run, 32000, "x", "boom")
		dbtest.AssertConstraint(t, err, "fetch_run_error_source_id_fkey")
	})

	t.Run("message required", func(t *testing.T) {
		f := newRunLog(t, db)
		_, err := f.tx.Exec(insert, f.run, f.source, "x", nil)
		assertNotNull(t, err, "message")
	})

	t.Run("blank message rejected", func(t *testing.T) {
		f := newRunLog(t, db)
		_, err := f.tx.Exec(insert, f.run, f.source, "x", "  ")
		dbtest.AssertConstraint(t, err, "fetch_run_error_message_check")
	})

	t.Run("update rejected", func(t *testing.T) {
		f := newRunLog(t, db)
		if _, err := f.tx.Exec(insert, f.run, f.source, "x", "boom"); err != nil {
			t.Fatal(err)
		}
		_, err := f.tx.Exec(`UPDATE fetch_run_error SET message = 'other' WHERE fetch_run_id = $1`, f.run)
		assertErrorLogAppendOnly(t, err)
	})

	t.Run("delete accepted", func(t *testing.T) {
		f := newRunLog(t, db)
		if _, err := f.tx.Exec(insert, f.run, f.source, "x", "boom"); err != nil {
			t.Fatal(err)
		}
		res, err := f.tx.Exec(`DELETE FROM fetch_run_error WHERE fetch_run_id = $1`, f.run)
		if err != nil {
			t.Fatalf("want accepted, got %v", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("deleted %d rows, want 1", n)
		}
	})
}

func assertErrorLogAppendOnly(t *testing.T, err error) {
	t.Helper()
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		t.Fatalf("want append-only rejection, got %v", err)
	}
	if pqErr.Code != "P0001" || pqErr.Message != "fetch_run_error is append-only" {
		t.Fatalf("got code %s message %q, want P0001 %q", pqErr.Code, pqErr.Message, "fetch_run_error is append-only")
	}
}

func TestFetchRunHasNoItemsChanged(t *testing.T) {
	db := dbtest.Open(t)

	count := func(column string) int {
		t.Helper()
		var n int
		err := db.QueryRow(`SELECT count(*) FROM information_schema.columns
			WHERE table_name = 'fetch_run' AND column_name = $1`, column).Scan(&n)
		if err != nil {
			t.Fatalf("query columns: %v", err)
		}
		return n
	}

	if n := count("items_changed"); n != 0 {
		t.Fatalf("fetch_run.items_changed columns = %d, want 0", n)
	}
	if n := count("items_created"); n != 1 {
		t.Fatalf("control: fetch_run.items_created columns = %d, want 1", n)
	}
}
