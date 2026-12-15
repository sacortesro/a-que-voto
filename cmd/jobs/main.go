// Command jobs runs one scraper job. From a shell or GitHub Actions it runs the
// job and exits, non-zero when the job fails:
//
//	jobs run <name>
//
// On AWS Lambda it runs the job named by each event, see lambdaHandler.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/joho/godotenv"
	"github.com/sacortesro/a-que-voto/internal/config"
	"github.com/sacortesro/a-que-voto/internal/jobs"
	"github.com/sacortesro/a-que-voto/internal/scrape"
	cv "github.com/sacortesro/a-que-voto/internal/sources/congresovisible"
	"github.com/sacortesro/a-que-voto/internal/store"

	_ "github.com/lib/pq"
)

func main() {
	godotenv.Load()

	if config.OnLambda() {
		lambda.Start(lambdaHandler(runJob))
		return
	}
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

// jobRequest is the job to run. For the bills job Page and Rows pick a window counted
// from the newest: page 1 is the newest Rows bills, page 2 the ones before those. For
// scrape-detail-person Rows is how many profiles to refresh. Zero means the job's
// default; the other jobs ignore them.
type jobRequest struct {
	Job  string `json:"job"`
	Page int    `json:"page"`
	Rows int    `json:"rows"`
}

func run(args []string) error {
	if len(args) != 2 || args[0] != "run" {
		return errors.New("usage: jobs run <name>")
	}
	return runJob(context.Background(), jobRequest{
		Job:  args[1],
		Page: envInt("CV_BILLS_PAGE"),
		Rows: envInt("CV_BILLS_ROWS"),
	})
}

// runJob builds everything per call: a warm Lambda process serves many events, and
// each one needs its own window and a fresh robots.txt check.
func runJob(ctx context.Context, req jobRequest) error {
	dbURL, err := config.RequireEnv("DB_URL")
	if err != nil {
		return err
	}

	conn, err := sql.Open("postgres", dbURL)
	if err != nil {
		return fmt.Errorf("can't connect to database: %w", err)
	}
	defer conn.Close()

	s := store.New(conn)

	// Without a valid SCRAPER_CONTACT_URL the fetcher stays nil: the bills job
	// refuses to run and the persons jobs are unaffected.
	var fetcher scrape.Fetcher
	if c, err := scrape.New(scrape.Config{ContactURL: os.Getenv("SCRAPER_CONTACT_URL")}); err == nil {
		fetcher = scrape.NewRobotsFetcher(c)
	}

	registry, err := jobs.NewRegistry(
		scrapePersons{store: s, chamber: chamberRepresentatives},
		scrapePersons{store: s, chamber: chamberSenators},
		scrapeDetailPerson{store: s, batch: req.Rows, delay: requestDelay},
		&cv.BillsJob{Store: s, Fetcher: fetcher, Now: time.Now, SourceCode: "congresovisible", Page: req.Page, Rows: req.Rows},
	)
	if err != nil {
		return err
	}

	runner := jobs.NewRunner(s, registry)
	return runner.Run(ctx, req.Job)
}

// envInt reads an optional integer variable: empty is 0 (the job's default) and a non-integer
// is -1, which the job rejects with a clear error instead of running with a wrong value.
func envInt(name string) int {
	v := os.Getenv(name)
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return -1
	}
	return n
}
