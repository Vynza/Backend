package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
	"vynza-backend/internal/middleware"
)

func readListenerBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(&struct{}{}) != io.EOF {
		sendError(w, 400, "Invalid payload")
		return false
	}
	return true
}

func (h *Handler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(middleware.UserContextKey).(*middleware.Claims).UserID
	var data struct {
		Username string `json:"username"`
		Avatar   string `json:"avatar_url"`
	}
	if !readListenerBody(w, r, &data) {
		return
	}
	data.Username = strings.TrimSpace(data.Username)
	avatar, err := url.Parse(data.Avatar)
	if n := utf8.RuneCountInString(data.Username); n < 2 || n > 50 || len(data.Avatar) > 2048 || (data.Avatar != "" && (err != nil || avatar.Scheme != "https" || avatar.Hostname() == "" || avatar.User != nil)) {
		sendError(w, 400, "Invalid profile")
		return
	}
	if _, err = h.repo.ExecContext(r.Context(), "UPDATE users SET username=$1, avatar_url=$2 WHERE id=$3", data.Username, data.Avatar, uid); err != nil {
		sendError(w, 409, "Could not update username")
		return
	}
	h.Me(w, r)
}

type playback struct {
	SongID   int64   `json:"song_id"`
	Position float64 `json:"position"`
	Queue    []int64 `json:"queue"`
	Revision int64   `json:"revision"`
}

func (h *Handler) Playback(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(middleware.UserContextKey).(*middleware.Claims).UserID
	ctx := r.Context()
	var state playback
	var rev int64
	switch r.Method {
	case "GET":
		var raw string
		err := h.repo.QueryRowContext(ctx, "SELECT payload,revision FROM playback_state WHERE user_id=$1", uid).Scan(&raw, &rev)
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(204)
			return
		}
		if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
			sendError(w, 503, "Playback unavailable")
			return
		}
	case "PUT":
		if !readListenerBody(w, r, &state) {
			return
		}
		if state.SongID <= 0 || state.Position < 0 || state.Position > 604800 || state.Revision < 0 || len(state.Queue) > 200 {
			sendError(w, 400, "Invalid playback")
			return
		}
		for _, id := range state.Queue {
			if id <= 0 {
				sendError(w, 400, "Invalid queue")
				return
			}
		}
		raw, _ := json.Marshal(state)
		var err error
		if state.Revision == 0 {
			err = h.repo.QueryRowContext(ctx, "INSERT INTO playback_state(user_id,payload) VALUES($1,$2) ON CONFLICT(user_id) DO NOTHING RETURNING revision", uid, string(raw)).Scan(&rev)
		} else {
			err = h.repo.QueryRowContext(ctx, "UPDATE playback_state SET payload=$1,revision=revision+1 WHERE user_id=$2 AND revision=$3 RETURNING revision", string(raw), uid, state.Revision).Scan(&rev)
		}
		if errors.Is(err, sql.ErrNoRows) {
			sendError(w, 409, "Playback changed elsewhere")
			return
		}
		if err != nil {
			sendError(w, 503, "Playback unavailable")
			return
		}
	default:
		w.WriteHeader(405)
		return
	}
	state.Revision = rev
	sendJSON(w, 200, state)
}
