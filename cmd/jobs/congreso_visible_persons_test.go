package main

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/sacortesro/a-que-voto/internal/actors"
	"github.com/sacortesro/a-que-voto/internal/auth"
	"github.com/sacortesro/a-que-voto/internal/store"
	"github.com/sacortesro/a-que-voto/test/dbtest"
)

func TestCreateScrapedPersonsCountsCreatedSoFar(t *testing.T) {
	db := dbtest.Open(t)
	s := store.New(db)

	ctx := context.Background()
	actor, err := actors.Ensure(ctx, s.Queries(), actors.KindJob, "job:test."+uuid.NewString()[:8])
	if err != nil {
		t.Fatal(err)
	}
	ctx = auth.WithActor(ctx, actor)

	base := int32(2_000_000_000) + int32(uuid.New().ID()%1_000_000)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM person WHERE id_congreso_visible BETWEEN $1 AND $2`, base, base+10)
	})

	person := func(offset int32, first string) congressPerson {
		return congressPerson{PersonID: base + offset, FirstNames: first, LastNames: "Prueba"}
	}

	t.Run("all created", func(t *testing.T) {
		doc := &scrapeData{}
		doc.Props.PageProps.InitialList = []congressPerson{person(1, "Ana"), person(2, "Luis")}
		n, err := scrapePersons{store: s}.createScrapedPersons(ctx, doc)
		if err != nil || n != 2 {
			t.Fatalf("got %d, %v, want 2, nil", n, err)
		}
	})

	t.Run("failure keeps count so far", func(t *testing.T) {
		doc := &scrapeData{}
		doc.Props.PageProps.InitialList = []congressPerson{person(3, "Eva"), person(4, "Bad\x00Name"), person(5, "Ivo")}
		n, err := scrapePersons{store: s}.createScrapedPersons(ctx, doc)
		if err == nil {
			t.Fatal("want error from invalid name")
		}
		if n != 1 {
			t.Fatalf("created so far = %d, want 1", n)
		}
	})
}
