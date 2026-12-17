package handler

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"vynza-backend/internal/middleware"
	"vynza-backend/internal/repository"
)

func TestHistoryIsolation(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec("CREATE TABLE songs(id INTEGER);INSERT INTO songs VALUES(1),(2);CREATE TABLE listening_history(id INTEGER PRIMARY KEY,user_id INTEGER,song_id INTEGER);CREATE TABLE playlists(id INTEGER,user_id INTEGER);INSERT INTO playlists VALUES(1,2)")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{repo: &repository.DB{DB: db}}
	request := func(uid int64, method, body string, status int) string {
		r := httptest.NewRequest(method, "/api/v1/history", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), middleware.UserContextKey, &middleware.Claims{UserID: uid}))
		if h.OwnsPlaylist(r, 1) != (uid == 2) {
			t.Fatal("ownership")
		}
		w := httptest.NewRecorder()
		h.History(w, r)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
		return strings.TrimSpace(w.Body.String())
	}
	for _, s := range []string{"1", "2", "1"} {
		request(1, http.MethodPost, `{"song_id":`+s+"}", 204)
	}
	request(1, "POST", `{"song_id":99}`, 404)
	if request(1, "GET", "", 200) != "[1,2]" || request(2, "GET", "", 200) != "[]" {
		t.Fatal("history isolation")
	}
}
