package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/jobs"
	"github.com/sacortesro/a-que-voto/internal/store"
	"github.com/sqlc-dev/pqtype"
)

// scrapeDetailPerson visits the profiles of people who are new, whose entry in the list
// changed, whose last visit failed, or who were not visited for detailMaxAge. A run visits
// one batch at most; the next one continues.
type scrapeDetailPerson struct {
	store *store.Store
	batch int           // profiles per run; zero means defaultDetailBatch
	delay time.Duration // pause between two profile requests
}

type scrapeDetailData struct {
	Props struct {
		PageProps struct {
			Data personDetail `json:"data"`
		} `json:"pageProps"`
	} `json:"props"`
}

type personDetail struct {
	BirthDate   string `json:"fechaNacimiento"`
	SocialMedia []struct {
		Account     string `json:"cuenta"`
		AccountData struct {
			Name string `json:"nombre"`
		} `json:"datos_contacto"`
	} `json:"contactos"`
}

type SocialLink struct {
	Platform string `json:"platform"`
	URL      string `json:"url"`
}

const (
	// requestDelay is the minimum pause between two profile requests.
	requestDelay = 2 * time.Second
	// defaultDetailBatch takes about 5 minutes at 3 seconds per profile; Lambda allows 15.
	defaultDetailBatch = 100
	// maxProfileFailures is how many fetches may fail in a row before the run ends.
	maxProfileFailures = 5
	// detailMaxAge is when an unchanged profile is visited again: the list does not show every change.
	detailMaxAge = 90 * 24 * time.Hour
)

var errDetailBatch = errors.New("scrape-detail-person: rows must not be negative")

func (j scrapeDetailPerson) Name() string { return "scrape-detail-person" }

// waitBetweenRequests blocks for d, or returns early if ctx is cancelled.
func waitBetweenRequests(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (j scrapeDetailPerson) Run(ctx context.Context) (jobs.Result, error) {
	if j.batch < 0 {
		return jobs.Result{}, errDetailBatch
	}

	source, err := j.store.Queries().GetSourceByCode(ctx, "congresovisible")
	if err != nil {
		return jobs.Result{}, err
	}

	persons, err := j.store.Queries().ListPersonsForDetail(ctx, database.ListPersonsForDetailParams{
		SourceID:    source.ID,
		StaleBefore: time.Now().Add(-detailMaxAge),
		MaxPersons:  int32(cmp.Or(j.batch, defaultDetailBatch)),
	})
	if err != nil {
		return jobs.Result{}, err
	}

	return j.refreshPersons(ctx, source, persons)
}

func (j scrapeDetailPerson) refreshPersons(ctx context.Context, source database.Source, persons []database.ListPersonsForDetailRow) (jobs.Result, error) {
	var result jobs.Result
	fetchFailures := 0

	for i, person := range persons {

		// Pause between profiles so the site sees a slow reader, not a flood.
		if i > 0 {
			if err := waitBetweenRequests(ctx, j.delay); err != nil {
				return result, err
			}
		}
		result.ItemsSeen++

		detail, fetchErr := j.fetchDetail(ctx, source.BaseUrl, person)
		err := fetchErr
		if err == nil {
			err = j.updatePersonDetail(ctx, detail, person.ID)
		}
		// Out of time is not the profile's fault: it stays unchecked, first in line for the next run.
		if ctx.Err() != nil && err != nil {
			return result, fmt.Errorf("person %s: %w", person.ID, err)
		}

		if err != nil {
			// The failed try is recorded, or the person would come first in every batch.
			if markErr := j.markFailed(ctx, person.ID); markErr != nil {
				return result, errors.Join(err, fmt.Errorf("mark person %s failed: %w", person.ID, markErr))
			}
			log.Printf("person %s: %v", person.ID, err)
			result.Fail(source.ID, person.ID.String(), err)
		} else {
			result.ItemsUpdated++
		}

		if fetchErr == nil {
			fetchFailures = 0
		} else if fetchFailures++; fetchFailures >= maxProfileFailures {
			return result, fmt.Errorf("%d consecutive profile fetch failures, last: %w", fetchFailures, fetchErr)
		}
	}

	if result.ItemsFailed > 0 {
		result.Partial = fmt.Sprintf("%d of %d profiles failed to update", result.ItemsFailed, len(persons))
	}

	return result, nil
}

func (j scrapeDetailPerson) fetchDetail(ctx context.Context, baseURL string, person database.ListPersonsForDetailRow) (personDetail, error) {
	req, err := j.createRequest(ctx, baseURL, "/congresistas/perfil/", person)
	if err != nil {
		return personDetail{}, err
	}
	_, body, err := httpRequestPage(req)
	if err != nil {
		return personDetail{}, err
	}
	data, err := parseNextData[scrapeDetailData](body)
	if err != nil {
		return personDetail{}, err
	}
	return data.Props.PageProps.Data, nil
}

func (j scrapeDetailPerson) markFailed(ctx context.Context, id uuid.UUID) error {
	return j.store.Write(ctx, func(q *database.Queries) error {
		return q.MarkPersonDetailFailed(ctx, database.MarkPersonDetailFailedParams{PersonID: id, CheckedAt: time.Now()})
	})
}

// updatePersonDetail saves the profile and marks it checked. A birth date or social media
// edited by hand since the last visit stays as it is.
func (j scrapeDetailPerson) updatePersonDetail(ctx context.Context, detail personDetail, id uuid.UUID) error {
	var birth sql.NullTime // a profile may have no birth date
	if detail.BirthDate != "" {
		t, err := time.Parse(time.DateOnly, detail.BirthDate)
		if err != nil {
			return err
		}
		birth = sql.NullTime{Time: t, Valid: true}
	}

	social, err := json.Marshal(socialMediaToSocialLink(detail))
	if err != nil {
		return err
	}

	return j.store.Write(ctx, func(q *database.Queries) error {
		stored, err := q.GetPersonDetail(ctx, id)
		if err != nil {
			return err
		}
		if !birth.Valid {
			birth = stored.SeenBirthDate // a date the profile lost is kept
		}
		upd := database.UpdatePersonDetailParams{ID: id, BirthDate: stored.BirthDate, SocialMedia: stored.SocialMedia}
		if stored.BirthDateOwned {
			upd.BirthDate = birth
		}
		if stored.SocialMediaOwned {
			upd.SocialMedia = social
		}
		if err := q.UpdatePersonDetail(ctx, upd); err != nil {
			return err
		}
		return q.MarkPersonDetailChecked(ctx, database.MarkPersonDetailCheckedParams{
			PersonID: id, CheckedAt: time.Now(), BirthDate: birth,
			SocialMedia: pqtype.NullRawMessage{RawMessage: social, Valid: true},
		})
	})
}

func (scrapeDetailPerson) createRequest(ctx context.Context, baseUrl string, complementUrl string, person database.ListPersonsForDetailRow) (*http.Request, error) {

	nameSlug := strings.ReplaceAll(person.NameNorm.String, " ", "-")

	u, err := url.Parse(baseUrl)
	if err != nil {
		return nil, err
	}

	u = u.JoinPath(complementUrl, nameSlug, person.ExternalID)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AQV-scraper/0.1 aquevoto")

	return req, nil

}

func socialMediaToSocialLink(detail personDetail) []SocialLink {

	links := make([]SocialLink, 0, len(detail.SocialMedia))

	for _, s := range detail.SocialMedia {

		links = append(links, SocialLink{Platform: s.AccountData.Name, URL: s.Account})

	}

	return links

}
