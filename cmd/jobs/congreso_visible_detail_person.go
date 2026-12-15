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
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/jobs"
	"github.com/sacortesro/a-que-voto/internal/store"
)

// scrapeDetailPerson refreshes the profiles that were tried longest ago, one batch
// per run. Repeated runs go through everyone, so no run needs to fit them all.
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

	persons, err := j.store.Queries().ListPersonsForDetail(ctx, int32(cmp.Or(j.batch, defaultDetailBatch)))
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
			_, err = j.updatePersonDetail(ctx, detail, person.ID)
		}
		// Out of time is not the profile's fault: it stays unchecked, first in line for the next run.
		if ctx.Err() != nil && err != nil {
			return result, fmt.Errorf("person %s: %w", person.ID, err)
		}

		// A failed profile is checked too, or it would come first in every batch.
		if markErr := j.markChecked(ctx, person.ID); markErr != nil {
			return result, errors.Join(err, fmt.Errorf("mark person %s checked: %w", person.ID, markErr))
		}

		if err != nil {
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

func (j scrapeDetailPerson) markChecked(ctx context.Context, id uuid.UUID) error {
	return j.store.Write(ctx, func(q *database.Queries) error {
		return q.MarkPersonDetailChecked(ctx, database.MarkPersonDetailCheckedParams{PersonID: id, CheckedAt: time.Now()})
	})
}

func (j scrapeDetailPerson) updatePersonDetail(ctx context.Context, detail personDetail, id uuid.UUID) (database.Person, error) {

	birth, err := time.Parse("2006-01-02", detail.BirthDate)
	if err != nil {
		return database.Person{}, err
	}

	socialMedia, err := json.Marshal(socialMediaToSocialLink(detail))
	if err != nil {
		return database.Person{}, err
	}

	var person database.Person
	err = j.store.Write(ctx, func(q *database.Queries) error {
		var err error
		person, err = q.UpdatePersonDetail(ctx, database.UpdatePersonDetailParams{
			BirthDate:   sql.NullTime{Time: birth, Valid: true},
			SocialMedia: socialMedia,
			ID:          id,
		})
		return err
	})

	if err != nil {
		return person, err
	}
	return person, nil
}

func (scrapeDetailPerson) createRequest(ctx context.Context, baseUrl string, complementUrl string, person database.ListPersonsForDetailRow) (*http.Request, error) {

	nameSlug := strings.ReplaceAll(person.NameNorm.String, " ", "-")
	idStr := strconv.Itoa(int(person.IDCongresoVisible.Int32))

	u, err := url.Parse(baseUrl)
	if err != nil {
		return nil, err
	}

	u = u.JoinPath(complementUrl, nameSlug, idStr)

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
