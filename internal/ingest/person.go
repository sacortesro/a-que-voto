package ingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/names"
	"github.com/sacortesro/a-que-voto/internal/store"
)

var (
	// ErrAmbiguousPerson means several people have the entry's name; someone must pick or merge them.
	ErrAmbiguousPerson = errors.New("several people have this name")
	// ErrInvalidPerson means an entry has no id or no name.
	ErrInvalidPerson = errors.New("person without id or name")
)

// personVersion is part of the hash that skips unchanged entries: bump it to rewrite them all.
const personVersion = "person/1"

// Person is one person as a source lists them. It is stored as the source_record payload.
type Person struct {
	ExternalID string // the source's own id
	FullName   string
	PhotoURL   string
	// CongresoVisibleID is copied to person.id_congreso_visible; only that source sets it.
	CongresoVisibleID int32 `json:",omitempty"`
	// Entry is the rest of what the source lists, kept to notice when it changes.
	Entry json.RawMessage `json:",omitempty"`
}

// PersonsInput is one fetched list of people.
type PersonsInput struct {
	SourceID    int16
	PageURL     string
	PageSHA256  []byte
	ContentType string
	FetchedAt   time.Time
	FetchRunID  uuid.NullUUID
	Persons     []Person
}

// PersonError is an entry that was left out.
type PersonError struct {
	ExternalID string
	Err        error
}

// PersonsResult counts what WritePersons did; entries that did not change are in no count.
type PersonsResult struct {
	Created, Updated int
	Rejected         []PersonError
}

// WritePersons saves the page and its people in one transaction: all of them or none, so a
// failed run never leaves people behind. Rejected entries are the exception: the rest is saved.
//
// A person is found by the source's id. Without a link, one person with exactly the same name
// is linked, several are rejected, and none means a new person. A source changes a name or a
// photo only while the stored value is the one it gave before, so manual edits stay.
func WritePersons(ctx context.Context, s *store.Store, in PersonsInput) (PersonsResult, error) {
	var res PersonsResult
	err := s.Write(ctx, func(q *database.Queries) error {
		raw, err := rawDocument(ctx, q, Input{
			SourceID: in.SourceID, PageURL: in.PageURL, PageSHA256: in.PageSHA256,
			ContentType: in.ContentType, FetchedAt: in.FetchedAt, FetchRunID: in.FetchRunID,
		})
		if err != nil {
			return err
		}
		for _, p := range in.Persons {
			out, err := writePerson(ctx, q, in, raw, p)
			switch {
			case errors.Is(err, ErrAmbiguousPerson), errors.Is(err, ErrInvalidPerson):
				res.Rejected = append(res.Rejected, PersonError{ExternalID: p.ExternalID, Err: err})
			case err != nil:
				return fmt.Errorf("person %s: %w", p.ExternalID, err)
			case out == Created:
				res.Created++
			case out == Updated:
				res.Updated++
			}
		}
		return nil
	})
	if err != nil {
		return PersonsResult{}, err
	}
	return res, nil
}

func writePerson(ctx context.Context, q *database.Queries, in PersonsInput, raw uuid.UUID, p Person) (Outcome, error) {
	p.FullName = strings.Join(strings.Fields(p.FullName), " ")
	if p.ExternalID == "" || p.FullName == "" {
		return "", ErrInvalidPerson
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("marshal person: %w", err)
	}
	sum := sha256.Sum256(append([]byte(personVersion), payload...))

	record, err := q.GetSourceRecord(ctx, database.GetSourceRecordParams{SourceID: in.SourceID, EntityType: "person", ExternalID: p.ExternalID})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("source record: %w", err)
	}
	var prev Person // what the source said before; zero when this is its first time
	if err == nil {
		if err := json.Unmarshal(record.Payload, &prev); err != nil {
			return "", fmt.Errorf("stored payload: %w", err)
		}
	}

	stored, err := linkedPerson(ctx, q, record.EntityID)
	if err != nil {
		return "", err
	}
	linked := stored != nil
	if !linked {
		prev = Person{} // the link is gone: this source wrote nothing on whoever is found next
		if stored, err = personByName(ctx, q, in.SourceID, p); err != nil {
			return "", err
		}
	}

	out := Updated
	var id uuid.UUID
	if stored == nil {
		out = Created
		created, err := q.CreatePerson(ctx, database.CreatePersonParams{
			FullName: p.FullName, PhotoUrl: nullStr(p.PhotoURL), SocialMedia: json.RawMessage(`[]`),
			IDCongresoVisible: sql.NullInt32{Int32: p.CongresoVisibleID, Valid: p.CongresoVisibleID != 0},
		})
		if err != nil {
			return "", fmt.Errorf("create: %w", err)
		}
		id = created.ID
	} else {
		id = stored.ID
		changed := !bytes.Equal(record.PayloadSha256, sum[:])
		if err := q.UpdatePersonFromSource(ctx, mergePerson(*stored, prev, p)); err != nil {
			return "", fmt.Errorf("update: %w", err)
		}
		if linked && !changed && record.EntityID.UUID == id {
			return Skipped, nil
		}
		// A record without Entry came from the migration: there is nothing to compare it with.
		if changed && prev.Entry != nil {
			if err := q.SetPersonDetailDue(ctx, id); err != nil {
				return "", fmt.Errorf("set detail due: %w", err)
			}
		}
	}

	if _, err := q.UpsertSourceRecord(ctx, database.UpsertSourceRecordParams{
		SourceID: in.SourceID, EntityType: "person", ExternalID: p.ExternalID, Payload: payload, PayloadSha256: sum[:],
		RawDocumentID: raw, EntityID: uuid.NullUUID{UUID: id, Valid: true}, SeenAt: in.FetchedAt,
	}); err != nil {
		return "", fmt.Errorf("source record: %w", err)
	}
	return out, nil
}

// linkedPerson is the person a source record points to, or the one they were merged into;
// nil when there is none or they were deleted.
func linkedPerson(ctx context.Context, q *database.Queries, id uuid.NullUUID) (*database.Person, error) {
	for seen := map[uuid.UUID]bool{}; id.Valid; {
		if seen[id.UUID] {
			return nil, fmt.Errorf("person %s is merged in a circle", id.UUID)
		}
		seen[id.UUID] = true
		p, err := q.GetPersonForWrite(ctx, id.UUID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("linked person: %w", err)
		}
		if !p.MergedIntoID.Valid {
			return &p, nil
		}
		id = p.MergedIntoID
	}
	return nil, nil
}

func personByName(ctx context.Context, q *database.Queries, sourceID int16, p Person) (*database.Person, error) {
	found, err := q.FindPersonsByName(ctx, database.FindPersonsByNameParams{Name: names.Normalize(p.FullName), SourceID: sourceID, ExternalID: p.ExternalID})
	if err != nil {
		return nil, fmt.Errorf("find by name: %w", err)
	}
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return &found[0], nil
	}
	ids := make([]string, len(found))
	for i, f := range found {
		ids[i] = f.ID.String()
	}
	return nil, fmt.Errorf("%w: %q is %s", ErrAmbiguousPerson, p.FullName, strings.Join(ids, ", "))
}

// mergePerson takes next's name and photo where the stored value is still prev's.
func mergePerson(stored database.Person, prev, next Person) database.UpdatePersonFromSourceParams {
	upd := database.UpdatePersonFromSourceParams{ID: stored.ID, FullName: stored.FullName, PhotoUrl: stored.PhotoUrl, IDCongresoVisible: stored.IDCongresoVisible}
	if stored.FullName == prev.FullName {
		upd.FullName = next.FullName
	}
	if next.PhotoURL != "" && stored.PhotoUrl.String == prev.PhotoURL {
		upd.PhotoUrl = nullStr(next.PhotoURL)
	}
	if next.CongresoVisibleID != 0 {
		upd.IDCongresoVisible = sql.NullInt32{Int32: next.CongresoVisibleID, Valid: true}
	}
	return upd
}
