package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"vynza-backend/internal/config"
	"vynza-backend/internal/handler"
	"vynza-backend/internal/middleware"
	"vynza-backend/internal/model"
	"vynza-backend/internal/repository"
)

func main() {
	cfg := config.Load()
	if os.Getenv("RENDER") == "true" && (cfg.DBDriver != "postgres" || os.Getenv("JWT_SECRET") == "") {
		log.Fatal("Render requires DATABASE_URL and JWT_SECRET")
	}

	db, err := repository.NewDB(cfg.DBDriver, cfg.DBUrl)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec("SELECT song_id, holder, evidence, expires_at, revoked, updated_at FROM song_licenses LIMIT 0"); err != nil {
		log.Fatal("License registry unavailable. Check server permissions and migration 003_licenses.")
	}

	addr := fmt.Sprintf("%s:%s", os.Getenv("VYNZA_BIND"), cfg.Port)
	handler := routes(cfg, db)
	if dir := os.Getenv("VYNZA_WEB_DIR"); dir != "" {
		web, err := webFiles(dir, handler)
		if err != nil {
			log.Fatal(err)
		}
		handler = web
	}
	log.Printf("[VYNZA BACKEND] Server listening on %s", addr)
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		defer close(done)
		timeout, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := server.Shutdown(timeout); err != nil {
			log.Printf("Shutdown: %v", err)
		}
	}()
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("Server terminated: %v", err)
	}
	<-done
}

func routes(cfg *config.Config, db *repository.DB) http.Handler {
	h := handler.New(cfg, db)

	mux := http.NewServeMux()
	adminAuth := middleware.Auth(cfg.JWTSecret, model.RoleAdmin)

	profiles := filepath.Join(filepath.Dir(cfg.UploadAudio), "profiles")
	mux.Handle("/uploads/profiles/", http.StripPrefix("/uploads/profiles/", http.FileServer(http.Dir(profiles))))
	mux.Handle("GET /api/v1/admin/licenses", adminAuth(http.HandlerFunc(h.Licenses)))
	mux.Handle("PUT /api/v1/admin/licenses/{id}", adminAuth(http.HandlerFunc(h.SetLicense)))
	mux.Handle("DELETE /api/v1/admin/licenses/{id}", adminAuth(http.HandlerFunc(h.RevokeLicense)))
	if cfg.UploadCovers != "" {
		mux.Handle("/uploads/covers/", http.StripPrefix("/uploads/covers/", http.FileServer(http.Dir(cfg.UploadCovers))))
	}

	// API Router
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok","app":"VYNZA Backend API","version":"1.0.0"}`))
	})

	// Auth routes
	mux.Handle("POST /api/v1/auth/register", middleware.AuthLimit(http.HandlerFunc(h.Register)))
	mux.Handle("POST /api/v1/auth/login", middleware.AuthLimit(http.HandlerFunc(h.Login)))
	mux.Handle("/api/v1/auth/me", middleware.Auth(cfg.JWTSecret, model.RoleUser)(http.HandlerFunc(h.Me)))

	// Catalog routes (public)
	mux.HandleFunc("GET /api/v1/artists/{id}", h.ArtistDetail)
	mux.HandleFunc("GET /api/v1/albums/{id}", h.AlbumDetail)
	mux.HandleFunc("/api/v1/artists", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			h.GetArtists(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/albums", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			h.GetAlbums(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/songs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			h.GetSongs(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})

	mux.Handle("POST /api/v1/songs/import", adminAuth(http.HandlerFunc(h.ImportPersonalSong)))
	mux.Handle("POST /api/v1/songs/scan-local", adminAuth(http.HandlerFunc(h.ScanLocalFolder)))

	mux.HandleFunc("/api/v1/songs/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		// expected: ["api", "v1", "songs", "{id}"] or ["api", "v1", "songs", "{id}", "stream"]
		if len(parts) >= 4 {
			id, err := strconv.ParseInt(parts[3], 10, 64)
			if err != nil {
				http.Error(w, `{"error":"invalid song id"}`, http.StatusBadRequest)
				return
			}

			if len(parts) == 4 {
				if r.Method == http.MethodGet {
					h.GetSongByID(w, r, id)
				} else if r.Method == http.MethodDelete {
					adminAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.AdminDeleteSong(w, r, id) })).ServeHTTP(w, r)
				} else {
					http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
				}
				return
			}

			if len(parts) == 5 && parts[4] == "stream" {
				if r.Method == http.MethodGet {
					h.StreamSong(w, r, id)
				}
				return
			}
		}
		http.NotFound(w, r)
	})

	// User Playlists & Favorites (protected by User auth)
	userAuth := middleware.Auth(cfg.JWTSecret, model.RoleUser)

	mux.Handle("GET /api/v1/discovery", middleware.OptionalAuth(cfg.JWTSecret)(http.HandlerFunc(h.Discovery)))
	mux.Handle("PUT /api/v1/profile", userAuth(http.HandlerFunc(h.UpdateProfile)))
	mux.Handle("/api/v1/playback", userAuth(http.HandlerFunc(h.Playback)))
	mux.Handle("/api/v1/history", userAuth(http.HandlerFunc(h.History)))
	mux.Handle("/api/v1/playlists", userAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			h.GetPlaylists(w, r)
		} else if r.Method == http.MethodPost {
			h.CreatePlaylist(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})))

	mux.Handle("/api/v1/playlists/", userAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) >= 4 {
			pID, err := strconv.ParseInt(parts[3], 10, 64)
			if err != nil {
				http.Error(w, `{"error":"invalid playlist id"}`, http.StatusBadRequest)
				return
			}

			if !h.OwnsPlaylist(r, pID) {
				http.NotFound(w, r)
				return
			}
			if len(parts) == 4 && r.Method == http.MethodGet {
				h.GetPlaylistDetails(w, r, pID)
				return
			}

			if len(parts) == 5 && parts[4] == "songs" && r.Method == http.MethodPost {
				h.AddSongToPlaylist(w, r, pID)
				return
			}

			if len(parts) == 6 && parts[4] == "songs" && r.Method == http.MethodDelete {
				sID, _ := strconv.ParseInt(parts[5], 10, 64)
				h.RemoveSongFromPlaylist(w, r, pID, sID)
				return
			}
		}
		http.NotFound(w, r)
	})))

	mux.Handle("/api/v1/favorites", userAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			h.GetFavorites(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})))

	mux.Handle("/api/v1/favorites/", userAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) == 4 {
			sID, err := strconv.ParseInt(parts[3], 10, 64)
			if err != nil {
				http.Error(w, `{"error":"invalid song id"}`, http.StatusBadRequest)
				return
			}
			if r.Method == http.MethodPost {
				h.AddFavorite(w, r, sID)
				return
			} else if r.Method == http.MethodDelete {
				h.RemoveFavorite(w, r, sID)
				return
			}
		}
		http.NotFound(w, r)
	})))

	// Admin routes (protected by Admin auth)

	mux.Handle("/api/v1/admin/stats", adminAuth(http.HandlerFunc(h.GetAdminStats)))
	mux.Handle("/api/v1/admin/users", adminAuth(http.HandlerFunc(h.GetAdminUsers)))
	mux.Handle("/api/v1/admin/import", adminAuth(http.HandlerFunc(h.AdminImportArtist)))

	mux.Handle("/api/v1/admin/artists", adminAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			h.AdminCreateArtist(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})))

	mux.Handle("/api/v1/admin/albums", adminAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			h.AdminCreateAlbum(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})))

	mux.Handle("PUT /api/v1/admin/artists/{id}", adminAuth(http.HandlerFunc(h.UpdateArtist)))
	mux.Handle("PUT /api/v1/admin/albums/{id}", adminAuth(http.HandlerFunc(h.UpdateAlbum)))

	mux.Handle("/api/v1/admin/songs", adminAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			h.AdminCreateSong(w, r)
		} else {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})))

	mux.Handle("/api/v1/admin/songs/", adminAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) == 5 && parts[3] == "songs" {
			id, err := strconv.ParseInt(parts[4], 10, 64)
			if err != nil {
				http.Error(w, `{"error":"invalid song id"}`, http.StatusBadRequest)
				return
			}
			if r.Method == http.MethodPut {
				h.UpdateSong(w, r, id)
				return
			}
			if r.Method == http.MethodDelete {
				h.AdminDeleteSong(w, r, id)
				return
			}
		}
		http.NotFound(w, r)
	})))

	return monitor(mux, db, adminAuth)
}
