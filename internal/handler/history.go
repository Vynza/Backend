package handler

import (
	"encoding/json"
	"net/http"
	"vynza-backend/internal/middleware"
)

func (h *Handler) OwnsPlaylist(r *http.Request, id int64) bool {
	uid := r.Context().Value(middleware.UserContextKey).(*middleware.Claims).UserID
	var owner int64
	return h.repo.QueryRowContext(r.Context(), "SELECT user_id FROM playlists WHERE id=$1", id).Scan(&owner) == nil && owner == uid
}
func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(middleware.UserContextKey).(*middleware.Claims).UserID
	switch r.Method {
	case http.MethodPost:
		var body struct {
			SongID int64 `json:"song_id"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil || body.SongID <= 0 {
			sendError(w, 400, "Invalid song")
			return
		}
		result, err := h.repo.ExecContext(r.Context(), "INSERT INTO listening_history(user_id,song_id) SELECT $1,id FROM songs WHERE id=$2", uid, body.SongID)
		if err != nil {
			sendError(w, 500, "History unavailable")
			return
		}
		if n, _ := result.RowsAffected(); n == 0 {
			sendError(w, 404, "Unknown song")
			return
		}
		w.WriteHeader(204)
	case http.MethodGet:
		rows, err := h.repo.QueryContext(r.Context(), "SELECT song_id FROM listening_history WHERE user_id=$1 GROUP BY song_id ORDER BY MAX(id) DESC LIMIT 30", uid)
		if err != nil {
			sendError(w, 500, "History unavailable")
			return
		}
		defer rows.Close()
		ids := []int64{}
		for rows.Next() {
			var id int64
			if rows.Scan(&id) != nil {
				sendError(w, 500, "History unavailable")
				return
			}
			ids = append(ids, id)
		}
		if rows.Err() != nil {
			sendError(w, 500, "History unavailable")
			return
		}
		sendJSON(w, 200, ids)
	default:
		w.WriteHeader(405)
	}
}
