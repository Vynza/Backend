package handler

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"vynza-backend/internal/model"
)

func (h *Handler) ArtistDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		sendError(w, 400, "Invalid artist")
		return
	}
	artists, err := h.repo.GetArtists()
	if err != nil {
		sendError(w, 500, "Artist unavailable")
		return
	}
	i := slices.IndexFunc(artists, func(a model.Artist) bool { return a.ID == id })
	if i < 0 {
		sendError(w, 404, "Artist not found")
		return
	}
	albums, err := h.repo.GetAlbums()
	if err != nil {
		sendError(w, 500, "Albums unavailable")
		return
	}
	albums = slices.DeleteFunc(albums, func(a model.Album) bool { return a.ArtistID != id })
	songs, err := h.repo.GetSongs("", "", id)
	if err != nil {
		sendError(w, 500, "Tracks unavailable")
		return
	}
	slices.SortStableFunc(songs, func(a, b model.Song) int { return cmp.Compare(b.PlayCount, a.PlayCount) })
	sendJSON(w, 200, map[string]any{"artist": artists[i], "albums": albums, "songs": h.published(songs)})
}

func (h *Handler) AlbumDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		sendError(w, 400, "Invalid album")
		return
	}
	albums, err := h.repo.GetAlbums()
	if err != nil {
		sendError(w, 500, "Album unavailable")
		return
	}
	i := slices.IndexFunc(albums, func(a model.Album) bool { return a.ID == id })
	if i < 0 {
		sendError(w, 404, "Album not found")
		return
	}
	songs, err := h.repo.GetSongs("", "", albums[i].ArtistID)
	if err != nil {
		sendError(w, 500, "Tracks unavailable")
		return
	}
	songs = slices.DeleteFunc(songs, func(s model.Song) bool { return s.AlbumID == nil || *s.AlbumID != id })
	sendJSON(w, 200, map[string]any{"album": albums[i], "songs": h.published(songs)})
}

func (h *Handler) UpdateSong(w http.ResponseWriter, r *http.Request, id int64) {
	var data struct {
		Title  string  `json:"title"`
		Genre  string  `json:"genre"`
		Lyrics *string `json:"lyrics"`
	}
	if !readListenerBody(w, r, &data) {
		return
	}
	data.Title = strings.TrimSpace(data.Title)
	data.Genre = strings.TrimSpace(data.Genre)
	if data.Title == "" || data.Genre == "" || utf8.RuneCountInString(data.Title) > 255 || utf8.RuneCountInString(data.Genre) > 100 {
		sendError(w, 400, "Invalid title or genre")
		return
	}
	result, err := h.repo.ExecContext(r.Context(), "UPDATE songs SET title=$1,genre=$2,lyrics=COALESCE($3,lyrics) WHERE id=$4", data.Title, data.Genre, data.Lyrics, id)
	if err != nil {
		sendError(w, 500, "Update failed")
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		sendError(w, 404, "Track not found")
		return
	}
	updated, err := h.repo.GetSongByID(id)
	if err != nil {
		sendError(w, 500, "Updated song unavailable")
		return
	}
	h.qualities(updated)
	sendJSON(w, 200, updated)
}
