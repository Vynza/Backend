package handler

import (
	"net/http"
	"time"
	"vynza-backend/internal/middleware"
)

// Discovery returns IDs only. The catalog supplies metadata and playable URLs.
func (h *Handler) Discovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	result := map[string][]int64{"trending": {}, "recommended": {}}
	load := func(key, query string, arg any) error {
		rows, err := h.repo.QueryContext(r.Context(), query, arg)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			result[key] = append(result[key], id)
		}
		return rows.Err()
	}
	if err := load("trending", `SELECT song_id FROM listening_history WHERE played_at >= $1
 GROUP BY song_id ORDER BY COUNT(DISTINCT user_id) DESC, COUNT(*) DESC, song_id DESC LIMIT 20`, time.Now().UTC().AddDate(0, 0, -7)); err != nil {
		sendError(w, 503, "Trends unavailable")
		return
	}
	if claims, ok := r.Context().Value(middleware.UserContextKey).(*middleware.Claims); ok {
		err := load("recommended", `WITH interests AS (
 SELECT song_id, 3 AS weight FROM favorites WHERE user_id=$1
 UNION ALL SELECT song_id, 1 FROM listening_history WHERE user_id=$1
 ), preferences AS (
 SELECT genre, SUM(weight) AS score FROM interests JOIN songs ON songs.id=interests.song_id GROUP BY genre
 )
 SELECT s.id FROM songs s LEFT JOIN preferences p ON p.genre=s.genre
 WHERE NOT EXISTS (SELECT 1 FROM interests WHERE song_id=s.id)
 ORDER BY COALESCE(p.score,0) DESC,s.play_count DESC,s.id DESC LIMIT 20`, claims.UserID)
		if err != nil {
			sendError(w, 503, "Recommendations unavailable")
			return
		}
	}
	sendJSON(w, 200, result)
}
