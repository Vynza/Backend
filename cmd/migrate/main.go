// Apply only explicitly selected migrations.
package main

import (
	"context"
	"database/sql"
	"github.com/joho/godotenv"
	"github.com/lib/pq"
	"log"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "002_playback" && os.Args[1] != "003_licenses") {
		log.Fatal("Expected 002_playback or 003_licenses")
	}
	_ = godotenv.Load()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("Missing DATABASE_URL")
	}
	script, err := os.ReadFile("migrations/" + os.Args[1] + ".sql")
	if err != nil {
		log.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal("Database configuration unavailable")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	if _, err = db.ExecContext(ctx, string(script)); err != nil {
		if pg, ok := err.(*pq.Error); ok {
			log.Fatal("Migration failed: ", pg.Code.Name())
		}
		log.Fatal("Migration failed. Check connectivity and schema before retrying.")
	}
	log.Print(os.Args[1] + " committed")
}
