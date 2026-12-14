package dbtest

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/auth"
	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/store"
)

// CommitSource commits a source with a unique code, for tests whose code under test opens its own
// transactions. The context carries a fresh actor. The cleanup deletes everything ingested from the
// source, plus the runs and the actor of a job named like the source code.
func CommitSource(t testing.TB, baseURL string) (*sql.DB, context.Context, database.Source) {
	t.Helper()
	db := Open(t)
	bg := context.Background()
	code := "test-" + uuid.NewString()
	actor, err := database.New(db).UpsertActor(bg, database.UpsertActorParams{Kind: "system", Name: code})
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithActor(bg, auth.Actor{ID: actor.ID, Kind: "system", Name: actor.Name})
	var src database.Source
	err = store.New(db).Write(ctx, func(q *database.Queries) (err error) {
		src, err = q.CreateSource(ctx, database.CreateSourceParams{Code: code, BaseUrl: baseURL, Priority: 9})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range []struct {
			query string
			args  []any
		}{
			{`DELETE FROM bill WHERE raw_document_id IN (SELECT id FROM raw_document WHERE source_id = $1)`, []any{src.ID}},
			{`DELETE FROM source_record WHERE source_id = $1`, []any{src.ID}},
			{`DELETE FROM raw_document WHERE source_id = $1`, []any{src.ID}},
			{`DELETE FROM fetch_run_error WHERE source_id = $1`, []any{src.ID}},
			{`DELETE FROM fetch_run WHERE source_id = $1 OR job = $2`, []any{src.ID, code}},
			{`DELETE FROM source WHERE id = $1`, []any{src.ID}},
			{`DELETE FROM actor WHERE name IN ($1, 'job:' || $1)`, []any{code}},
		} {
			if _, err := db.Exec(c.query, c.args...); err != nil {
				t.Error(err)
			}
		}
	})
	return db, ctx, src
}
