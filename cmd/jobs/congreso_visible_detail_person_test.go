package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/store"
	"github.com/sacortesro/a-que-voto/test/dbtest"
)

// profileSite serves profiles: an id in bad answers 500, an id in noBirth has no birth date.
func profileSite(t *testing.T, bad, noBirth []int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id int32
		fmt.Sscan(path.Base(r.URL.Path), &id)
		if slices.Contains(bad, id) {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		birth := "1970-05-04"
		if slices.Contains(noBirth, id) {
			birth = ""
		}
		fmt.Fprintf(w, `<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"data":{"fechaNacimiento":%q,"contactos":[]}}}}</script>`, birth)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// commitPersons commits n people with consecutive Congreso Visible ids, in id order.
func commitPersons(t *testing.T, ctx context.Context, db *sql.DB, n int) []database.ListPersonsForDetailRow {
	t.Helper()
	base := int32(2_010_000_000) + int32(uuid.New().ID()%1_000_000)
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM person WHERE id_congreso_visible BETWEEN $1 AND $2`, base, base+int32(n)); err != nil {
			t.Error(err)
		}
	})
	var out []database.ListPersonsForDetailRow
	err := store.New(db).Write(ctx, func(q *database.Queries) error {
		for i := range n {
			p, err := q.CreatePerson(ctx, database.CreatePersonParams{
				FullName:          fmt.Sprintf("Prueba %d", i),
				SocialMedia:       []byte(`[]`),
				IDCongresoVisible: sql.NullInt32{Int32: base + int32(i), Valid: true},
			})
			if err != nil {
				return err
			}
			out = append(out, database.ListPersonsForDetailRow{ID: p.ID, NameNorm: p.NameNorm, IDCongresoVisible: p.IDCongresoVisible})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checked(t *testing.T, db *sql.DB, persons []database.ListPersonsForDetailRow) (n int) {
	t.Helper()
	for _, p := range persons {
		var ok bool
		if err := db.QueryRow(`SELECT EXISTS (SELECT FROM person_detail_check WHERE person_id = $1)`, p.ID).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		if ok {
			n++
		}
	}
	return n
}

func TestListPersonsForDetailOrder(t *testing.T) {
	tx := dbtest.Begin(t, dbtest.Open(t))
	ctx, q := context.Background(), database.New(tx)
	// Only this test's people are candidates; the rollback restores the others.
	if _, err := tx.Exec(`UPDATE person SET id_congreso_visible = NULL WHERE id_congreso_visible IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for id, age := range map[int32]time.Duration{1: time.Hour, 2: 48 * time.Hour, 3: 0, 4: 24 * time.Hour} {
		p, err := q.CreatePerson(ctx, database.CreatePersonParams{FullName: fmt.Sprint("P", id), SocialMedia: []byte(`[]`), IDCongresoVisible: sql.NullInt32{Int32: id, Valid: true}})
		if err != nil {
			t.Fatal(err)
		}
		if age == 0 {
			continue // never tried
		}
		for _, at := range []time.Time{now.Add(-99 * time.Hour), now.Add(-age)} { // the second mark replaces the first
			if err := q.MarkPersonDetailChecked(ctx, database.MarkPersonDetailCheckedParams{PersonID: p.ID, CheckedAt: at}); err != nil {
				t.Fatal(err)
			}
		}
	}
	rows, err := q.ListPersonsForDetail(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []int32
	for _, r := range rows {
		got = append(got, r.IDCongresoVisible.Int32)
	}
	if want := []int32{3, 2, 4}; !slices.Equal(got, want) {
		t.Fatalf("batch = %v, want %v: never tried first, then the oldest", got, want)
	}
}

func TestRefreshPersons(t *testing.T) {
	db, ctx, src := dbtest.CommitSource(t, "http://unused")
	job := scrapeDetailPerson{store: store.New(db)}
	id := func(p database.ListPersonsForDetailRow) int32 { return p.IDCongresoVisible.Int32 }

	t.Run("one bad profile does not stop the batch", func(t *testing.T) {
		ps := commitPersons(t, ctx, db, 4)
		src.BaseUrl = profileSite(t, []int32{id(ps[0])}, []int32{id(ps[1])}).URL
		res, err := job.refreshPersons(ctx, src, ps)
		if err != nil || res.ItemsSeen != 4 || res.ItemsUpdated != 2 || res.ItemsFailed != 2 {
			t.Fatalf("got %+v, %v, want 4 seen, 2 updated, 2 failed", res, err)
		}
		if n := checked(t, db, ps); n != 4 {
			t.Fatalf("%d checked, want 4: a failed profile must not stay first in line", n)
		}
	})

	t.Run("stops when the site is down", func(t *testing.T) {
		ps := commitPersons(t, ctx, db, maxProfileFailures+2)
		var bad []int32
		for _, p := range ps {
			bad = append(bad, id(p))
		}
		src.BaseUrl = profileSite(t, bad, nil).URL
		res, err := job.refreshPersons(ctx, src, ps)
		if err == nil || res.ItemsSeen != maxProfileFailures {
			t.Fatalf("got %+v, %v, want an error after %d profiles", res, err, maxProfileFailures)
		}
	})

	t.Run("a cancelled run leaves the rest unchecked", func(t *testing.T) {
		ps := commitPersons(t, ctx, db, 3)
		src.BaseUrl = profileSite(t, nil, nil).URL
		slow := job
		slow.delay = time.Minute
		short, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		res, err := slow.refreshPersons(short, src, ps)
		if err == nil || res.ItemsUpdated != 1 || res.ItemsFailed != 0 {
			t.Fatalf("got %+v, %v, want 1 updated and the context's error", res, err)
		}
		if n := checked(t, db, ps); n != 1 {
			t.Fatalf("%d checked, want 1", n)
		}
	})
}

func TestDetailPersonRejectsNegativeBatch(t *testing.T) {
	if _, err := (scrapeDetailPerson{batch: -1}).Run(context.Background()); err == nil {
		t.Fatal("want an error")
	}
}
