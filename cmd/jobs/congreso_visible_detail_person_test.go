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

// profileSite serves profiles: an id in bad answers 500, an id in badBirth has an unreadable birth date.
func profileSite(t *testing.T, bad, badBirth []string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := path.Base(r.URL.Path)
		if slices.Contains(bad, id) {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		birth := "1970-05-04"
		if slices.Contains(badBirth, id) {
			birth = "yesterday"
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
			out = append(out, database.ListPersonsForDetailRow{ID: p.ID, NameNorm: p.NameNorm, ExternalID: fmt.Sprint(base + int32(i))})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// checked counts the people whose last try was recorded, with the given due mark.
func checked(t *testing.T, db *sql.DB, persons []database.ListPersonsForDetailRow, due bool) (n int) {
	t.Helper()
	for _, p := range persons {
		var ok bool
		if err := db.QueryRow(`SELECT EXISTS (SELECT FROM person_detail_check WHERE person_id = $1 AND due = $2)`, p.ID, due).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		if ok {
			n++
		}
	}
	return n
}

func TestListPersonsForDetail(t *testing.T) {
	db, ctx, src := dbtest.CommitSource(t, "http://unused")
	ps := commitPersons(t, ctx, db, 6)
	now := time.Now()
	err := store.New(db).Write(ctx, func(q *database.Queries) error {
		page, err := q.CreateRawDocument(ctx, database.CreateRawDocumentParams{SourceID: src.ID, Url: "http://unused/list", ContentSha256: make([]byte, 32), FetchedAt: now})
		if err != nil {
			return err
		}
		for i, p := range ps {
			_, err := q.UpsertSourceRecord(ctx, database.UpsertSourceRecordParams{
				SourceID: src.ID, EntityType: "person", ExternalID: p.ExternalID, Payload: []byte(`{}`), PayloadSha256: make([]byte, 32),
				RawDocumentID: page.ID, EntityID: uuid.NullUUID{UUID: p.ID, Valid: true}, SeenAt: now,
			})
			if err != nil {
				return err
			}
			days := []int{100, 1, 0, 2, 95, 89}[i]
			if days == 0 {
				continue // never tried
			}
			at := now.AddDate(0, 0, -days)
			if i == 3 {
				err = q.MarkPersonDetailFailed(ctx, database.MarkPersonDetailFailedParams{PersonID: p.ID, CheckedAt: at})
			} else {
				err = q.MarkPersonDetailChecked(ctx, database.MarkPersonDetailCheckedParams{PersonID: p.ID, CheckedAt: at})
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := database.New(db).ListPersonsForDetail(ctx, database.ListPersonsForDetailParams{SourceID: src.ID, StaleBefore: now.Add(-detailMaxAge), MaxPersons: 10})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.ExternalID)
	}
	if want := []string{ps[2].ExternalID, ps[0].ExternalID, ps[4].ExternalID, ps[3].ExternalID}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v: never tried, over 90 days from the oldest, then failed; nobody else", got, want)
	}
}

func TestUpdatePersonDetailKeepsManualEdits(t *testing.T) {
	db, ctx, _ := dbtest.CommitSource(t, "http://unused")
	s := store.New(db)
	job := scrapeDetailPerson{store: s}
	p := commitPersons(t, ctx, db, 1)[0]
	visit := func(birth string) (string, string) {
		t.Helper()
		if err := job.updatePersonDetail(ctx, personDetail{BirthDate: birth}, p.ID); err != nil {
			t.Fatal(err)
		}
		var b, social string
		if err := db.QueryRow(`SELECT COALESCE(birth_date::text, ''), social_media::text FROM person WHERE id = $1`, p.ID).Scan(&b, &social); err != nil {
			t.Fatal(err)
		}
		return b, social
	}
	for _, c := range []struct{ profile, want string }{
		{"", ""},                     // no date in the profile is not a failure
		{"1970-05-04", "1970-05-04"}, // filled
		{"1971-05-04", "1971-05-04"}, // corrected by the source
		{"", "1971-05-04"},           // lost by the source
	} {
		if got, _ := visit(c.profile); got != c.want {
			t.Fatalf("profile %q: birth date %q, want %q", c.profile, got, c.want)
		}
	}
	err := s.Write(ctx, func(q *database.Queries) error {
		return q.UpdatePersonDetail(ctx, database.UpdatePersonDetailParams{ID: p.ID,
			BirthDate: sql.NullTime{Time: time.Date(1960, 1, 2, 0, 0, 0, 0, time.UTC), Valid: true}, SocialMedia: []byte(`[{"platform":"x","url":"mine"}]`)})
	})
	if err != nil {
		t.Fatal(err)
	}
	if birth, social := visit("1972-05-04"); birth != "1960-01-02" || social == "[]" {
		t.Fatalf("got %q, %s: want the manual values", birth, social)
	}
}

func TestRefreshPersons(t *testing.T) {
	db, ctx, src := dbtest.CommitSource(t, "http://unused")
	job := scrapeDetailPerson{store: store.New(db)}

	t.Run("one bad profile does not stop the batch", func(t *testing.T) {
		ps := commitPersons(t, ctx, db, 4)
		src.BaseUrl = profileSite(t, []string{ps[0].ExternalID}, []string{ps[1].ExternalID}).URL
		res, err := job.refreshPersons(ctx, src, ps)
		if err != nil || res.ItemsSeen != 4 || res.ItemsUpdated != 2 || res.ItemsFailed != 2 {
			t.Fatalf("got %+v, %v, want 4 seen, 2 updated, 2 failed", res, err)
		}
		if ok, due := checked(t, db, ps, false), checked(t, db, ps, true); ok != 2 || due != 2 {
			t.Fatalf("%d checked, %d due, want 2 and 2: a failed profile is tried again on the next run", ok, due)
		}
	})

	t.Run("stops when the site is down", func(t *testing.T) {
		ps := commitPersons(t, ctx, db, maxProfileFailures+2)
		var bad []string
		for _, p := range ps {
			bad = append(bad, p.ExternalID)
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
		if n := checked(t, db, ps, false); n != 1 {
			t.Fatalf("%d checked, want 1", n)
		}
	})
}

func TestDetailPersonRejectsNegativeBatch(t *testing.T) {
	if _, err := (scrapeDetailPerson{batch: -1}).Run(context.Background()); err == nil {
		t.Fatal("want an error")
	}
}
