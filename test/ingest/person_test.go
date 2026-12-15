package ingest_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/ingest"
	"github.com/sacortesro/a-que-voto/internal/store"
)

type people struct {
	*env
	tag string // makes this test's names unique
}

func setupPeople(t *testing.T) people {
	e := people{env: setup(t), tag: "T" + uuid.NewString()[:8]}
	t.Cleanup(func() {
		if _, err := e.db.Exec(`DELETE FROM person WHERE full_name LIKE '%' || $1`, e.tag); err != nil {
			t.Error(err)
		}
	})
	return e
}

func (e people) person(id int, first string) ingest.Person {
	return ingest.Person{ExternalID: fmt.Sprint(id), FullName: first + " " + e.tag, PhotoURL: "old.jpg", Entry: json.RawMessage(`{"party":"A"}`)}
}

func (e people) write(list ...ingest.Person) (ingest.PersonsResult, error) {
	b, _ := json.Marshal(list)
	sum := sha256.Sum256(b)
	return ingest.WritePersons(e.ctx, store.New(e.db), ingest.PersonsInput{
		SourceID: e.source, PageURL: "https://example.test/people", PageSHA256: sum[:],
		FetchedAt: time.Now(), FetchRunID: uuid.NullUUID{UUID: e.run, Valid: true}, Persons: list,
	})
}

func (e people) want(t *testing.T, created, updated, rejected, total int, list ...ingest.Person) ingest.PersonsResult {
	t.Helper()
	res, err := e.write(list...)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != created || res.Updated != updated || len(res.Rejected) != rejected {
		t.Fatalf("got %+v, want %d created, %d updated, %d rejected", res, created, updated, rejected)
	}
	if n := e.count(t, `SELECT count(*) FROM person WHERE full_name LIKE '%' || $1`, e.tag); n != total {
		t.Fatalf("%d people stored, want %d", n, total)
	}
	return res
}

func (e people) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`SELECT set_config('app.actor_id', (SELECT id::text FROM actor WHERE name = 'system:migration'), true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func (e people) stored(t *testing.T, id int) (name, photo string, due bool) {
	t.Helper()
	err := e.db.QueryRow(`SELECT p.full_name, COALESCE(p.photo_url, ''), COALESCE(c.due, false)
		FROM source_record sr JOIN person p ON p.id = sr.entity_id LEFT JOIN person_detail_check c ON c.person_id = p.id
		WHERE sr.source_id = $1 AND sr.external_id = $2`, e.source, fmt.Sprint(id)).Scan(&name, &photo, &due)
	if err != nil {
		t.Fatal(err)
	}
	return name, photo, due
}

func TestWritePersonsRerun(t *testing.T) {
	e := setupPeople(t)
	ana, luis, eva := e.person(1, "Ana"), e.person(2, "Luis"), e.person(3, "Eva")
	e.want(t, 2, 0, 0, 2, ana, luis)
	e.want(t, 0, 0, 0, 2, ana, luis)
	e.want(t, 1, 0, 0, 3, ana, luis, eva)
	e.want(t, 0, 0, 0, 3, ana, luis) // the page is an earlier version again; nobody is removed
}

func TestWritePersonsAllOrNone(t *testing.T) {
	e := setupPeople(t)
	ana, bad := e.person(1, "Ana"), e.person(2, "Luis")
	bad.PhotoURL = "\x00"
	if _, err := e.write(ana, bad); err == nil {
		t.Fatal("want an error")
	}
	if n := e.count(t, `SELECT count(*) FROM raw_document WHERE source_id = $1`, e.source); n != 0 {
		t.Fatal("the page was stored without its people")
	}
	e.want(t, 2, 0, 0, 2, ana, e.person(2, "Luis"))
}

func TestWritePersonsMatchesByName(t *testing.T) {
	e := setupPeople(t)
	const add = `INSERT INTO person (full_name) VALUES ($1)`
	e.exec(t, add, "José  Peña "+e.tag) // typed by hand: other accents and spaces
	e.exec(t, add, "Ana "+e.tag)
	e.exec(t, add, "Ana "+e.tag)

	jose := e.person(1, "JOSE PEÑA")
	e.want(t, 0, 1, 0, 3, jose)
	if name, photo, _ := e.stored(t, 1); name != "José  Peña "+e.tag || photo != "old.jpg" {
		t.Fatalf("stored %q, %q: the typed name stays and the missing photo is filled", name, photo)
	}

	// Two people are called Ana: neither is picked, and the rest of the list is saved.
	res := e.want(t, 1, 0, 2, 4, e.person(2, "Ana"), e.person(3, "Luis"), ingest.Person{ExternalID: "4"})
	if !errors.Is(res.Rejected[0].Err, ingest.ErrAmbiguousPerson) || !errors.Is(res.Rejected[1].Err, ingest.ErrInvalidPerson) {
		t.Fatalf("rejected %+v", res.Rejected)
	}

	// The source itself says these are two people with one name.
	e.want(t, 1, 0, 0, 5, e.person(5, "Luis"))
}

func TestWritePersonsKeepsManualEdits(t *testing.T) {
	e := setupPeople(t)
	ana, luis := e.person(1, "Ana"), e.person(2, "Luis")
	e.want(t, 2, 0, 0, 2, ana, luis)
	e.exec(t, `INSERT INTO person_detail_check (person_id, checked_at) SELECT id, now() FROM person WHERE full_name LIKE '%' || $1`, e.tag)
	e.exec(t, `UPDATE person SET full_name = $1 WHERE full_name = $2`, "Ana María "+e.tag, ana.FullName)

	ana.FullName, ana.PhotoURL = "Anna "+e.tag, "new.jpg"
	e.want(t, 0, 1, 0, 2, ana, luis)
	if name, photo, due := e.stored(t, 1); name != "Ana María "+e.tag || photo != "new.jpg" || !due {
		t.Fatalf("stored %q, %q, due %v: want the manual name, the new photo and a profile visit", name, photo, due)
	}
	if _, _, due := e.stored(t, 2); due {
		t.Fatal("an unchanged person must not be visited")
	}

	luis.FullName = "Luis Alberto " + e.tag
	e.want(t, 0, 1, 0, 2, ana, luis)
	if name, _, _ := e.stored(t, 2); name != luis.FullName {
		t.Fatalf("name %q: a name nobody edited follows the source", name)
	}
}

func TestWritePersonsFollowsMerge(t *testing.T) {
	e := setupPeople(t)
	ana := e.person(1, "Ana")
	e.want(t, 1, 0, 0, 1, ana)
	e.exec(t, `INSERT INTO person (full_name) VALUES ($1)`, "Anita "+e.tag)
	e.exec(t, `UPDATE person SET merged_into_id = (SELECT id FROM person WHERE full_name = $1) WHERE full_name = $2`, "Anita "+e.tag, ana.FullName)
	e.want(t, 0, 1, 0, 2, ana)
	if name, _, _ := e.stored(t, 1); name != "Anita "+e.tag {
		t.Fatalf("linked to %q, want the person they were merged into", name)
	}
	e.want(t, 0, 0, 0, 2, ana)
}
