package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"vynza-backend/internal/middleware"
	"vynza-backend/internal/repository"
)

type monitoredResponse struct {
	http.ResponseWriter
	status int
}

func (w *monitoredResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *monitoredResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func monitor(mux *http.ServeMux, db *repository.DB, admin func(http.Handler) http.Handler) http.Handler {
	var requests, failures, active, duration atomic.Int64
	mux.HandleFunc("GET /api/v1/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		if _, err := db.ExecContext(ctx, "SELECT song_id FROM song_licenses LIMIT 0"); err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		w.WriteHeader(204)
	})
	mux.Handle("GET /api/v1/admin/metrics", admin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, "vynza_requests_total %d\nvynza_errors_5xx_total %d\nvynza_in_flight %d\nvynza_request_duration_seconds_sum %f\nvynza_db_in_use %d\n",
			requests.Load(), failures.Load(), active.Load(), float64(duration.Load())/1e9, db.Stats().InUse)
	})))
	next := middleware.CORS(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		active.Add(1)
		out := &monitoredResponse{ResponseWriter: w}
		defer func() {
			active.Add(-1)
			requests.Add(1)
			duration.Add(time.Since(start).Nanoseconds())
			if out.status >= 500 {
				failures.Add(1)
			}
		}()
		next.ServeHTTP(out, r)
	})
}

// Load only the deployed shell and its hashed bundles, compressing once at startup.
func webFiles(dir string, api http.Handler) (http.Handler, error) {
	mux := http.NewServeMux()
	mux.Handle("/", api)
	entries, err := os.ReadDir(filepath.Join(dir, "assets"))
	if err != nil {
		return nil, err
	}
	names := []string{"index.html", "sw.js"}
	for _, entry := range entries {
		if entry.Type().IsRegular() && (strings.HasSuffix(entry.Name(), ".js") || strings.HasSuffix(entry.Name(), ".css")) {
			names = append(names, "assets/"+entry.Name())
		}
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var compressed bytes.Buffer
		writer := gzip.NewWriter(&compressed)
		if _, err := writer.Write(raw); err != nil {
			return nil, err
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		serve := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Vary", "Accept-Encoding")
			w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(name)))
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-cache")
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			for _, encoding := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
				if strings.EqualFold(strings.TrimSpace(encoding), "gzip") {
					w.Header().Set("Content-Encoding", "gzip")
					w.Write(compressed.Bytes())
					return
				}
			}
			w.Write(raw)
		}
		mux.HandleFunc("GET /"+name, serve)
		if name == "index.html" {
			mux.HandleFunc("GET /{$}", serve)
		}
	}
	return mux, nil
}
