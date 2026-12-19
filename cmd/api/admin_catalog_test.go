package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"vynza-backend/internal/config"
	"vynza-backend/internal/model"
	"vynza-backend/internal/repository"
)

func TestAdminCatalogUpload(t *testing.T) {
	password := rand.Text()
	t.Setenv("VYNZA_SEED_ADMIN_PASSWORD", password)
	path := filepath.Join(t.TempDir(), "catalog.db")
	db, err := repository.NewDB("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			db.Close()
		}
	}()
	cfg := &config.Config{JWTSecret: rand.Text(), UploadAudio: t.TempDir(), UploadCovers: t.TempDir()}
	router := routes(cfg, db)
	request := func(method, path, token, contentType string, body io.Reader, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Content-Type", contentType)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if method == "GET" && strings.HasSuffix(path, "/stream") {
			req.Header.Set("Range", "bytes=0-3")
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s status %d, want %d: %s", method, path, res.Code, status, res.Body)
		}
		return res
	}
	auth := func(email, password string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"email": email, "password": password})
		res := request("POST", "/api/v1/auth/login", "", "application/json", bytes.NewReader(body), 200)
		var login struct{ Token string }
		if err := json.Unmarshal(res.Body.Bytes(), &login); err != nil || login.Token == "" {
			t.Fatal("could not read test session")
		}
		return login.Token
	}
	admin := auth("admin@vynza.com", password)
	userData, _ := json.Marshal(map[string]string{"email": "phase6@example.invalid", "username": "Listener", "password": password})
	request("POST", "/api/v1/auth/register", "", "application/json", bytes.NewReader(userData), 201)
	listener := auth("phase6@example.invalid", password)
	request("GET", "/api/v1/ready", "", "", nil, 204)
	request("GET", "/api/v1/admin/metrics", listener, "", nil, 403)

	upload := func(token, album, cover string, status int) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		multi := multipart.NewWriter(&body)
		for field, value := range map[string]string{
			"title": "Integration tone", "artist_id": "1", "album_id": album, "duration": "8", "genre": "Ambient",
		} {
			if err := multi.WriteField(field, value); err != nil {
				t.Fatal(err)
			}
		}
		audio, err := multi.CreateFormFile("audio", "sample.wav")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(audio, "RIFFXXXXWAVEfmt "); err != nil {
			t.Fatal(err)
		}
		art, err := multi.CreateFormFile("cover", "sample.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(art, cover); err != nil {
			t.Fatal(err)
		}
		if err := multi.Close(); err != nil {
			t.Fatal(err)
		}
		return request("POST", "/api/v1/admin/songs", token, multi.FormDataContentType(), &body, status)
	}

	png := "\x89PNG\r\n\x1a\nfixture"
	upload(listener, "1", png, 403)
	upload(admin, "99999", png, 400)
	upload(admin, "1", "<html>invalid file</html>", 400)
	for _, dir := range []string{cfg.UploadAudio, cfg.UploadCovers} {
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 0 {
			t.Fatalf("failed upload left files in %q: %v %v", dir, files, err)
		}
	}
	res := upload(admin, "1", png, 201)
	var song model.Song
	if err := json.Unmarshal(res.Body.Bytes(), &song); err != nil || song.ID <= 0 {
		t.Fatalf("invalid track: %s", res.Body)
	}
	track := "/api/v1/songs/" + strconv.FormatInt(song.ID, 10)
	cfg.RequireLicense = true
	if strings.Contains(request("GET", "/api/v1/songs", "", "", nil, 200).Body.String(), "Integration tone") {
		t.Fatal("pending song published")
	}
	licensePath := "/api/v1/admin/licenses/" + strconv.FormatInt(song.ID, 10)
	grant := `{"holder":"Test studio","evidence":"test-only","expires_at":4102444800}`
	request("GET", song.AudioURL, "", "", nil, 404)
	request("GET", track+"/stream", "", "", nil, 404)
	request("GET", "/api/v1/admin/licenses", listener, "", nil, 403)
	request("PUT", licensePath, listener, "application/json", strings.NewReader(grant), 403)
	request("PUT", licensePath, admin, "application/json", strings.NewReader("{}"), 400)
	request("PUT", licensePath, admin, "application/json", strings.NewReader(grant), 204)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = repository.NewDB("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	router = routes(cfg, db)
	detail := request("GET", track, "", "", nil, 200).Body.String()
	if strings.Contains(detail, song.AudioURL) || !strings.Contains(detail, track+"/stream") {
		t.Fatal("unexpected audio source after restart")
	}
	request("GET", track+"/stream", "", "", nil, 206)
	request("DELETE", licensePath, admin, "", nil, 204)
	request("GET", track+"/stream", "", "", nil, 404)
	if !strings.Contains(request("GET", "/api/v1/admin/licenses", admin, "", nil, 200).Body.String(), "revoked") {
		t.Fatal("missing revocation")
	}
	request("PUT", licensePath, admin, "application/json", strings.NewReader(grant), 204)
	if _, err := db.Exec("UPDATE song_licenses SET expires_at=1"); err != nil {
		t.Fatal(err)
	}
	request("GET", track+"/stream", "", "", nil, 404)
	request("PUT", licensePath, admin, "application/json", strings.NewReader(grant), 204)
	if got := request("GET", track+"/stream", "", "", nil, 206).Body.String(); got != "RIFF" {
		t.Fatalf("unexpected stream bytes %q", got)
	}
	if got := request("GET", song.CoverURL, "", "", nil, 200).Body.String(); got != png {
		t.Fatalf("unexpected cover bytes %q", got)
	}

	request("PUT", "/api/v1/admin/artists/1", listener, "application/json", strings.NewReader("{}"), 403)
	request("PUT", "/api/v1/admin/artists/1", admin, "application/json", strings.NewReader(`{"name":"Fixture Artist","bio":"","image_url":""}`), 200)
	request("PUT", "/api/v1/admin/albums/1", admin, "application/json", strings.NewReader(`{"title":"Fixture Album","cover_url":"","release_date":"2026-01-01"}`), 200)
	found := request("GET", "/api/v1/songs?search=Fixture+Album", "", "", nil, 200)
	if !strings.Contains(found.Body.String(), "Integration tone") || !strings.Contains(found.Body.String(), "Fixture Artist") {
		t.Fatal(found.Body)
	}
	request("DELETE", "/api/v1/admin/songs/"+strconv.FormatInt(song.ID, 10), admin, "", nil, 200)
	var remaining int
	if err := db.QueryRow("SELECT COUNT(*) FROM song_licenses WHERE song_id=?", song.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("license cleanup failed", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.UploadAudio, filepath.Base(song.AudioURL))); !os.IsNotExist(err) {
		t.Fatal("deleted audio still exists")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/v1/ready", "", "", nil, 503)
	metrics := request("GET", "/api/v1/admin/metrics", admin, "", nil, 200)
	if !strings.Contains(metrics.Body.String(), "vynza_errors_5xx_total 1\n") {
		t.Fatal(metrics.Body.String())
	}
}
