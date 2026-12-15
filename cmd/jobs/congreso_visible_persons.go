package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/sacortesro/a-que-voto/internal/ingest"
	"github.com/sacortesro/a-que-voto/internal/jobs"
	"github.com/sacortesro/a-que-voto/internal/store"
)

const (
	chamberRepresentatives = "1"
	chamberSenators        = "2"
	congressTermID         = "10"
	rowsPerPage            = "500"
	httpTimeout            = 30 * time.Second
	maxBodyBytes           = 20 << 20
)

// errEmptyList means the page has no people: the site changed, not Congress.
var errEmptyList = errors.New("congreso visible: the list of people is empty")

// scrapePersons reads the list of one chamber, a single page.
type scrapePersons struct {
	store   *store.Store
	chamber string
}

type scrapeData struct {
	BuildID string `json:"buildId"`
	Props   struct {
		PageProps personsProps `json:"pageProps"`
	} `json:"props"`
}

type personsProps struct {
	InitialList  []congressPerson `json:"ListaInicial"`
	InitialTotal int              `json:"TotalInicial"`
}

type congressPerson struct {
	PersonID   int32   `json:"persona_id"`
	FirstNames string  `json:"nombres"`
	LastNames  string  `json:"apellidos"`
	Photo      *string `json:"persona_imagen"`
	Party      *string `json:"partido"`
	PartyImage *string `json:"partido_imagen"`
	Committee  *string `json:"comision"`
	ChamberID  int     `json:"corporacion_id"`
	TermID     int     `json:"cuatrienio_id"`
	Active     int     `json:"activo"`
}

func (j scrapePersons) Name() string {
	switch j.chamber {
	case chamberRepresentatives:
		return "scrape-representatives"
	case chamberSenators:
		return "scrape-senadores"
	default:
		return "scrape-person"
	}
}

func (j scrapePersons) Run(ctx context.Context) (jobs.Result, error) {

	codeSource := "congresovisible"
	source, err := j.store.Queries().GetSourceByCode(ctx, codeSource)
	if err != nil {
		return jobs.Result{}, err
	}

	req, err := j.createRequest(ctx, source.BaseUrl+"/congresistas/", j.chamber)
	if err != nil {
		return jobs.Result{}, err
	}

	header, body, err := httpRequestPage(req)
	if err != nil {
		return jobs.Result{}, err
	}

	scrapeDocument, err := parseNextData[scrapeData](body)
	if err != nil {
		return jobs.Result{}, err
	}

	list := scrapeDocument.Props.PageProps.InitialList
	if len(list) == 0 {
		return jobs.Result{}, errEmptyList
	}

	contentSha256, err := hashPersons(list)
	if err != nil {
		return jobs.Result{}, err
	}

	persons, err := mapPersons(list)
	if err != nil {
		return jobs.Result{}, err
	}

	runID, ok := jobs.RunID(ctx)
	if !ok {
		return jobs.Result{}, jobs.ErrNoRunID
	}

	written, err := ingest.WritePersons(ctx, j.store, ingest.PersonsInput{
		SourceID:    source.ID,
		PageURL:     req.URL.String(),
		PageSHA256:  contentSha256,
		ContentType: header.Get("Content-Type"),
		FetchedAt:   time.Now(),
		FetchRunID:  uuid.NullUUID{UUID: runID, Valid: true},
		Persons:     persons,
	})
	result := jobs.Result{ItemsSeen: len(list), ItemsCreated: written.Created, ItemsUpdated: written.Updated}
	for _, r := range written.Rejected {
		result.Fail(source.ID, r.ExternalID, r.Err)
	}
	return result, err
}

func mapPersons(list []congressPerson) ([]ingest.Person, error) {
	out := make([]ingest.Person, 0, len(list))
	for _, p := range list {
		entry, err := json.Marshal(p)
		if err != nil {
			return nil, fmt.Errorf("marshal person %d: %w", p.PersonID, err)
		}
		person := ingest.Person{
			ExternalID:        strconv.Itoa(int(p.PersonID)),
			FullName:          p.FirstNames + " " + p.LastNames,
			CongresoVisibleID: p.PersonID,
			Entry:             entry,
		}
		if p.Photo != nil {
			person.PhotoURL = *p.Photo
		}
		out = append(out, person)
	}
	return out, nil
}

func (scrapePersons) createRequest(ctx context.Context, baseUrl string, chamber string) (*http.Request, error) {
	u, err := url.Parse(baseUrl)
	if err != nil {
		return nil, err
	}

	q := url.Values{}
	q.Set("page", "1")
	q.Set("rows", rowsPerPage)
	q.Set("corporacion", chamber)
	q.Set("cuatrienio", congressTermID)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AQV-scraper/0.1 aquevoto")

	return req, nil

}

// Hash of the persons list: the same people give the same stored page.
func hashPersons(list []congressPerson) ([]byte, error) {
	sorted := make([]congressPerson, len(list))
	copy(sorted, list)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].PersonID < sorted[b].PersonID })

	payload, err := json.Marshal(sorted)
	if err != nil {
		return nil, fmt.Errorf("marshal persons for hashing: %w", err)
	}

	h := sha256.New()
	h.Write(payload)
	return h.Sum(nil), nil
}

func httpRequestPage(req *http.Request) (*http.Header, []byte, error) {

	client := &http.Client{Timeout: httpTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("unexpected status %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, nil, err
	}

	return &resp.Header, body, nil
}
