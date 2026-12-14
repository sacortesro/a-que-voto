// Command jobs runs one scraper job and exits. It is started by the scheduler
// (GitHub Actions today), so it must exit non-zero when the job fails.
//
//	jobs run <name>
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

	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) != 2 || args[0] != "run" {
		return errors.New("usage: jobs run <name>")
	}
	name := args[1]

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

	// CV_BILLS_PAGE / CV_BILLS_ROWS pick the bills window, counted from the newest:
	// page 1 is the newest CV_BILLS_ROWS bills, page 2 the ones before those.
	registry, err := jobs.NewRegistry(
		scrapePersons{store: s, chamber: chamberRepresentatives},
		scrapePersons{store: s, chamber: chamberSenators},
		scrapeDetailPerson{store: s},
		&cv.BillsJob{Store: s, Fetcher: fetcher, Now: time.Now, SourceCode: "congresovisible", Page: envInt("CV_BILLS_PAGE"), Rows: envInt("CV_BILLS_ROWS")},
	)
	if err != nil {
		return err
	}

	runner := jobs.NewRunner(s, registry)
	return runner.Run(context.Background(), name)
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
