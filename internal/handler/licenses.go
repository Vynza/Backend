package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vynza-backend/internal/model"
)

type license struct {
	SongID    int64  `json:"song_id"`
	Title     string `json:"title,omitempty"`
	Holder    string `json:"holder"`
	Evidence  string `json:"evidence"`
	ExpiresAt int64  `json:"expires_at"`
	Status    string `json:"status,omitempty"`
}

func (h *Handler) Licenses(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rows, err := h.repo.QueryContext(r.Context(), `SELECT s.id,s.title,COALESCE(l.holder,''),COALESCE(l.evidence,''),COALESCE(l.expires_at,0),
 CASE WHEN l.song_id IS NULL THEN 'pending' WHEN l.revoked<>0 THEN 'revoked'
 WHEN l.expires_at <= $1 THEN 'expired' ELSE 'active' END
 FROM songs s LEFT JOIN song_licenses l ON s.id=l.song_id ORDER BY s.id DESC`, time.Now().Unix())
	if err != nil {
		sendError(w, 503, "License registry unavailable")
		return
	}
	defer rows.Close()
	result := []license{}
	for rows.Next() {
		var item license
		if err := rows.Scan(&item.SongID, &item.Title, &item.Holder, &item.Evidence, &item.ExpiresAt, &item.Status); err != nil {
			sendError(w, 503, "License read failed")
			return
		}
		result = append(result, item)
	}
	if rows.Err() != nil {
		sendError(w, 503, "License read failed")
		return
	}
	sendJSON(w, 200, result)
}

func (h *Handler) SetLicense(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var input struct {
		Holder    string `json:"holder"`
		Evidence  string `json:"evidence"`
		ExpiresAt int64  `json:"expires_at"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err != nil || id <= 0 || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		sendError(w, 400, "Invalid license")
		return
	}
	input.Holder = strings.TrimSpace(input.Holder)
	input.Evidence = strings.TrimSpace(input.Evidence)
	now := time.Now().Unix()
	if input.Holder == "" || input.Evidence == "" || input.ExpiresAt <= now {
		sendError(w, 400, "Holder, evidence and future expiry required")
		return
	}
	result, err := h.repo.ExecContext(r.Context(), `INSERT INTO song_licenses(song_id,holder,evidence,expires_at,updated_at,revoked)
 SELECT id,$1,$2,$3,$4,0 FROM songs WHERE id=$5
 ON CONFLICT(song_id) DO UPDATE SET holder=excluded.holder,evidence=excluded.evidence,
 expires_at=excluded.expires_at,updated_at=excluded.updated_at,revoked=0`, input.Holder, input.Evidence, input.ExpiresAt, now, id)
	if err != nil {
		sendError(w, 503, "License write failed")
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		sendError(w, 404, "Song not found")
		return
	}
	w.WriteHeader(204)
}

func (h *Handler) RevokeLicense(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		sendError(w, 400, "Invalid song")
		return
	}
	result, err := h.repo.ExecContext(r.Context(), "UPDATE song_licenses SET revoked=1, updated_at=$1 WHERE song_id=$2", time.Now().Unix(), id)
	if err != nil {
		sendError(w, 503, "License write failed")
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		sendError(w, 404, "License not found")
		return
	}
	w.WriteHeader(204)
}

func (h *Handler) allowed(id int64) bool {
	if !h.cfg.RequireLicense {
		return true
	}
	var n int
	return h.repo.QueryRow("SELECT 1 FROM song_licenses WHERE song_id=$1 AND revoked=0 AND expires_at>$2", id, time.Now().Unix()).Scan(&n) == nil
}

func streamURL(id int64) string { return "/api/v1/songs/" + strconv.FormatInt(id, 10) + "/stream" }

func (h *Handler) published(songs []model.Song) []model.Song {
	if !h.cfg.RequireLicense {
		return songs
	}
	rows, err := h.repo.Query("SELECT song_id FROM song_licenses WHERE revoked=0 AND expires_at>$1", time.Now().Unix())
	if err != nil {
		return []model.Song{}
	}
	defer rows.Close()
	active := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if rows.Scan(&id) != nil {
			return []model.Song{}
		}
		active[id] = true
	}
	if rows.Err() != nil {
		return []model.Song{}
	}
	result := []model.Song{}
	for _, song := range songs {
		if active[song.ID] {
			song.AudioURL = streamURL(song.ID)
			result = append(result, song)
		}
	}
	return result
}
