package main

import (
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"vynza-backend/internal/config"
	"vynza-backend/internal/repository"
)

func TestListenerFlow(t *testing.T) {
	password := rand.Text()
	t.Setenv("VYNZA_SEED_ADMIN_PASSWORD", password)
	db, err := repository.NewDB("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	variant := filepath.Join(dir, "variants", "160")
	if err = os.MkdirAll(variant, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(variant, "sample.mp3.mp3"), []byte("alternate"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "sample.mp3"), []byte("abcdefgh"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE songs SET audio_url='sample.mp3' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	h := routes(&config.Config{JWTSecret: rand.Text(), UploadAudio: dir}, db)
	token := ""
	request := func(method, path, body string, status int) string {
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if path == "songs/1/stream" {
			r.Header.Set("Range", "bytes=2-4")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s returned %d, expected %d", method, path, w.Code, status)
		}
		return w.Body.String()
	}
	if !strings.Contains(request("GET", "artists/1", "", 200), "Neon Horizon") {
		t.Fatal("artist detail")
	}
	if !strings.Contains(request("GET", "albums/1", "", 200), "Electric Sunset") {
		t.Fatal("album detail")
	}
	request("GET", "albums/999", "", 404)
	request("DELETE", "songs/1", "", 401)
	request("POST", "songs/import", "", 401)
	request("GET", "history", "", 401)
	if request("GET", "songs/1/stream?quality=160", "", 200) != "alternate" {
		t.Fatal("quality")
	}
	request("GET", "songs/1/stream?quality=320", "", 404)
	if request("GET", "songs/1/stream", "", 206) != "cde" {
		t.Fatal("range")
	}
	if !strings.Contains(request("GET", "songs?search=Horizon", "", 200), "Electric Sunset") {
		t.Fatal("album search")
	}
	body := `{"email":"test@example.org","username":"test","password":"` + rand.Text() + `"}`
	request("POST", "auth/register", body, 201)
	var result struct{ Token string }
	if err = json.Unmarshal([]byte(request("POST", "auth/login", body, 200)), &result); err != nil || result.Token == "" {
		t.Fatal("login")
	}
	token = result.Token
	request("GET", "auth/me", "", 200)
	request("PUT", "profile", `{"role":"admin"}`, 400)
	request("PUT", "profile", `{"username":"new","avatar_url":"javascript:bad"}`, 400)
	if !strings.Contains(request("PUT", "profile", `{"username":"updated","avatar_url":""}`, 200), "updated") {
		t.Fatal("profile")
	}
	request("GET", "playback", "", 204)
	state := `{"song_id":1,"position":3.5,"queue":[2,3],"revision":0}`
	request("PUT", "playback", state, 200)
	var second struct{ Token string }
	if err = json.Unmarshal([]byte(request("POST", "auth/login", body, 200)), &second); err != nil || second.Token == "" {
		t.Fatal("second login")
	}
	token = second.Token
	if saved := request("GET", "playback", "", 200); !strings.Contains(saved, `"queue":[2,3]`) || !strings.Contains(saved, `"revision":1`) {
		t.Fatal("second session did not receive queue")
	}
	request("PUT", "playback", state, 409)
	if !strings.Contains(request("GET", "playback", "", 200), `"position":3.5`) {
		t.Fatal("resume")
	}
	request("PUT", "playback", `{"song_id":1,"position":8,"queue":[],"revision":1}`, 200)
	request("PUT", "playback", `{"song_id":1,"position":-1}`, 400)
	request("DELETE", "songs/1", "", 403)
	request("PUT", "admin/songs/1", "{}", 403)
	request("GET", "playlists/1", "", 404)
	request("POST", "history", `{"song_id":1}`, 204)
	request("GET", "history", "", 200)
	request("POST", "favorites/1", "", 200)
	request("GET", "favorites", "", 200)
	discovery := request("GET", "discovery", "", 200)
	if !strings.Contains(discovery, `"trending":[1]`) || !strings.Contains(discovery, `"recommended":[4`) {
		t.Fatal(discovery)
	}
	playlist := request("POST", "playlists", `{"title":"Demo","description":"Test"}`, 201)
	var list struct{ ID int64 }
	if json.Unmarshal([]byte(playlist), &list) != nil || list.ID == 0 {
		t.Fatal("playlist id")
	}
	path := "playlists/" + strconv.FormatInt(list.ID, 10)
	request("POST", path+"/songs", `{"song_id":1}`, 200)
	if !strings.Contains(request("GET", path, "", 200), "Electric Sunset") {
		t.Fatal("playlist add")
	}
	request("DELETE", path+"/songs/1", "", 200)
	if strings.Contains(request("GET", path, "", 200), "Electric Sunset") {
		t.Fatal("playlist remove")
	}
	token = ""
	if !strings.Contains(request("GET", "discovery", "", 200), `"recommended":[]`) {
		t.Fatal("private recommendations")
	}

	if err = json.Unmarshal([]byte(request("POST", "auth/login", `{"email":"admin@vynza.com","password":"`+password+`"}`, 200)), &result); err != nil {
		t.Fatal(err)
	}
	token = result.Token
	request("PUT", "admin/songs/1", `{"genre":"Pop","title":"New title","lyrics":"[00:00.00] Sample"}`, 200)
	if !strings.Contains(request("GET", "songs/1", "", 200), "Sample") {
		t.Fatal("lyrics not persisted")
	}
	request("GET", "playback", "", 204)
}
