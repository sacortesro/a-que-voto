package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/aws/aws-lambda-go/lambdaurl"
	"github.com/joho/godotenv"
	"github.com/sacortesro/a-que-voto/cmd/app/controllers"
	"github.com/sacortesro/a-que-voto/cmd/app/routers"
	"github.com/sacortesro/a-que-voto/internal/actors"
	"github.com/sacortesro/a-que-voto/internal/config"
	"github.com/sacortesro/a-que-voto/internal/store"

	_ "github.com/lib/pq"
)

func main() {
	godotenv.Load()

	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dbURL, err := config.DatabaseURL(context.Background())
	if err != nil {
		return err
	}

	conn, err := sql.Open("postgres", dbURL)
	if err != nil {
		return fmt.Errorf("can't connect to database: %w", err)
	}
	defer conn.Close()

	s := store.New(conn)
	router := routers.GetRouter(controllers.NewAPIConfig(s), actors.Token(s.Queries()))

	// Needs a Function URL with InvokeMode RESPONSE_STREAM. Lambda's own timeout
	// replaces the server timeouts below.
	if config.OnLambda() {
		lambdaurl.Start(lambdaHandler(router))
		return nil
	}

	port, err := config.RequireEnv("PORT")
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           router,
		Addr:              ":" + port,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("Server starting on port %v", port)
	return srv.ListenAndServe()
}
