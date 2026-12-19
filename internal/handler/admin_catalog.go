package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"vynza-backend/internal/model"
)

const maxTrackUpload = 128 << 20
const maxCoverUpload = 8 << 20

var audioExtensions = []string{".mp3", ".wav", ".flac", ".ogg", ".m4a", ".aac", ".opus"}
var coverExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".gif"}
var errUploadSize = errors.New("invalid upload size")

func (h *Handler) AdminCreateSong(w http.ResponseWriter, r *http.Request) {
	var song model.Song
	var written []string
	committed := false
	defer func() {
		if !committed {
			for _, path := range written {
				_ = os.Remove(path)
			}
		}
	}()

	r.Body = http.MaxBytesReader(w, r.Body, maxTrackUpload+maxCoverUpload+(1<<20))
	multipart := strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")
	if multipart {
		err := r.ParseMultipartForm(4 << 20)
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				sendError(w, http.StatusRequestEntityTooLarge, "Upload exceeds the allowed size")
			} else {
				sendError(w, http.StatusBadRequest, "Invalid multipart form")
			}
			return
		}

		song.Title = r.FormValue("title")
		song.ArtistID, _ = strconv.ParseInt(r.FormValue("artist_id"), 10, 64)
		if value := r.FormValue("album_id"); value != "" {
			id, err := strconv.ParseInt(value, 10, 64)
			if err != nil || id <= 0 {
				sendError(w, http.StatusBadRequest, "Invalid album")
				return
			}
			song.AlbumID = &id
		}
		if value := r.FormValue("duration"); value != "" {
			duration, err := strconv.Atoi(value)
			if err != nil || duration <= 0 {
				sendError(w, http.StatusBadRequest, "Invalid duration")
				return
			}
			song.Duration = duration
		}
		song.Genre = r.FormValue("genre")
		song.CoverURL = r.FormValue("cover_url")
		song.AudioURL = r.FormValue("audio_url")
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := json.NewDecoder(r.Body).Decode(&song); err != nil {
			sendError(w, http.StatusBadRequest, "Invalid payload")
			return
		}
	}

	song.Title = strings.TrimSpace(song.Title)
	song.Genre = strings.TrimSpace(song.Genre)
	if song.Title == "" || utf8.RuneCountInString(song.Title) > 255 || utf8.RuneCountInString(song.Genre) > 100 || song.ArtistID <= 0 || song.Duration < 0 {
		sendError(w, http.StatusBadRequest, "Invalid title, artist, genre or duration")
		return
	}
	var artistExists bool
	err := h.repo.QueryRowContext(r.Context(), "SELECT EXISTS (SELECT 1 FROM artists WHERE id=$1)", song.ArtistID).Scan(&artistExists)
	if err != nil {
		sendError(w, http.StatusInternalServerError, "Could not check artist")
		return
	}
	if !artistExists {
		sendError(w, http.StatusBadRequest, "Artist not found")
		return
	}
	// An album is optional, and must belong to the selected artist.
	if song.AlbumID != nil {
		var exists bool
		err := h.repo.QueryRowContext(r.Context(), "SELECT EXISTS (SELECT 1 FROM albums WHERE id=$1 AND artist_id=$2)", *song.AlbumID, song.ArtistID).Scan(&exists)
		if err != nil {
			sendError(w, http.StatusInternalServerError, "Could not check album")
			return
		}
		if !exists {
			sendError(w, http.StatusBadRequest, "Album does not belong to this artist")
			return
		}
	}

	if multipart {
		for _, field := range []struct {
			name, dir, prefix string
			exts              []string
			limit             int64
			url               *string
		}{
			{"audio", h.cfg.UploadAudio, "/uploads/audio/", audioExtensions, maxTrackUpload, &song.AudioURL},
			{"cover", h.cfg.UploadCovers, "/uploads/covers/", coverExtensions, maxCoverUpload, &song.CoverURL},
		} {
			path, err := saveCatalogUpload(r, field.name, field.dir, field.exts, field.limit)
			if err != nil {
				status := http.StatusInternalServerError
				switch {
				case errors.Is(err, errUploadSize):
					status = http.StatusRequestEntityTooLarge
				case errors.Is(err, errUploadFormat):
					status = http.StatusBadRequest
				}
				sendError(w, status, "Could not save "+field.name+": "+http.StatusText(status))
				return
			}
			if path != "" {
				written = append(written, path)
				*field.url = field.prefix + filepath.Base(path)
			}
		}
	}
	if strings.TrimSpace(song.AudioURL) == "" {
		sendError(w, http.StatusBadRequest, "An audio file or URL is required")
		return
	}
	if song.CoverURL == "" {
		song.CoverURL = "https://images.unsplash.com/photo-1614613535308-eb5fbd3d2c17?w=500"
	}
	if song.Duration == 0 {
		song.Duration = 180
	}
	if err := h.repo.CreateSong(&song); err != nil {
		sendError(w, http.StatusInternalServerError, "Failed to create song")
		return
	}
	committed = true
	sendJSON(w, http.StatusCreated, song)
}

var errUploadFormat = errors.New("invalid upload format")

func saveCatalogUpload(r *http.Request, name, dir string, extensions []string, limit int64) (string, error) {
	file, header, err := r.FormFile(name)
	if errors.Is(err, http.ErrMissingFile) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !slices.Contains(extensions, ext) {
		return "", errUploadFormat
	}
	if header.Size <= 0 || header.Size > limit {
		return "", errUploadSize
	}
	if name == "cover" {
		var sample [512]byte
		n, err := file.Read(sample[:])
		mime := http.DetectContentType(sample[:n])
		if (err != nil && err != io.EOF) || !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "image/gif"}, mime) {
			return "", errUploadFormat
		}
		if _, err = file.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
	}
	dest, err := os.CreateTemp(dir, "track-*"+ext)
	if err != nil {
		return "", err
	}
	count, copyErr := io.Copy(dest, io.LimitReader(file, limit+1))
	closeErr := dest.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		_ = os.Remove(dest.Name())
		return "", err
	}
	if count != header.Size {
		_ = os.Remove(dest.Name())
		return "", errUploadSize
	}
	return dest.Name(), nil
}

func (h *Handler) UpdateArtist(w http.ResponseWriter, r *http.Request) {
	var artist struct {
		Name     string `json:"name"`
		Bio      string `json:"bio"`
		ImageURL string `json:"image_url"`
	}
	if !readListenerBody(w, r, &artist) {
		return
	}
	artist.Name = strings.TrimSpace(artist.Name)
	if artist.Name == "" || utf8.RuneCountInString(artist.Name) > 255 {
		sendError(w, http.StatusBadRequest, "Invalid artist name")
		return
	}
	h.updateCatalogRecord(w, r, "UPDATE artists SET name=$1,bio=$2,image_url=$3 WHERE id=$4", artist.Name, artist.Bio, artist.ImageURL)
}

func (h *Handler) UpdateAlbum(w http.ResponseWriter, r *http.Request) {
	var album struct {
		Title       string `json:"title"`
		CoverURL    string `json:"cover_url"`
		ReleaseDate string `json:"release_date"`
	}
	if !readListenerBody(w, r, &album) {
		return
	}
	album.Title = strings.TrimSpace(album.Title)
	if album.Title == "" || utf8.RuneCountInString(album.Title) > 255 || len(album.ReleaseDate) > 50 {
		sendError(w, http.StatusBadRequest, "Invalid album metadata")
		return
	}
	h.updateCatalogRecord(w, r, "UPDATE albums SET title=$1,cover_url=$2,release_date=$3 WHERE id=$4", album.Title, album.CoverURL, album.ReleaseDate)
}

func (h *Handler) updateCatalogRecord(w http.ResponseWriter, r *http.Request, query string, values ...any) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		sendError(w, http.StatusBadRequest, "Invalid catalog ID")
		return
	}
	result, err := h.repo.ExecContext(r.Context(), query, append(values, id)...)
	if err != nil {
		sendError(w, http.StatusInternalServerError, "Catalog update failed")
		return
	}
	if count, _ := result.RowsAffected(); count == 0 {
		sendError(w, http.StatusNotFound, "Catalog item not found")
		return
	}
	sendJSON(w, http.StatusOK, map[string]int64{"id": id})
}
