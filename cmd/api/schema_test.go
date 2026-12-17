package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"github.com/joho/godotenv"
	"net/http/httptest"
	"os"
	"testing"
	"time"
	"vynza-backend/internal/config"
	"vynza-backend/internal/repository"
)

// Opt-in check for deployments. Never log the DSN or driver errors containing it.
func TestDeploymentSchema(t *testing.T) {
	if os.Getenv("VYNZA_CHECK_SCHEMA") != "1" {
		t.Skip("opt-in")
	}
	_ = godotenv.Load("../../.env")
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Fatal("DATABASE_URL missing")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal("invalid connection configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if db.PingContext(ctx) != nil {
		t.Fatal("PostgreSQL unreachable or authentication failed")
	}
	for _, table := range []string{"users", "songs", "artists", "albums", "playlists", "playlist_songs", "favorites", "listening_history", "playback_state"} {
		var exists bool
		if db.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", "public."+table).Scan(&exists) != nil || !exists {
			t.Errorf("Missing table or insufficient access: %s", table)
		}
	}
	var lyrics bool
	if db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='songs' AND column_name='lyrics')").Scan(&lyrics) != nil || !lyrics {
		t.Error("Missing songs.lyrics")
	}

	var restricted bool
	if db.QueryRowContext(ctx, `SELECT relrowsecurity AND NOT has_table_privilege('anon','public.playback_state','SELECT')
 AND NOT has_table_privilege('authenticated','public.playback_state','SELECT')
 FROM pg_class WHERE oid='public.playback_state'::regclass`).Scan(&restricted) != nil || !restricted {
		t.Error("Playback table access configuration missing")
	}
	h := routes(&config.Config{JWTSecret: rand.Text()}, &repository.DB{DB: db, Driver: "postgres"})
	for _, path := range []string{"songs?search=vynza-check-empty&genre=testing", "albums", "artists", "discovery"} {
		r := httptest.NewRequest("GET", "/api/v1/"+path, nil).WithContext(ctx)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
}
