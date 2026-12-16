package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
)

// mediaFile streams a stored image from the private bucket. ServeMux has already cleaned the path,
// so ".." can't climb out of /media/. Files are never overwritten, so browsers and CDNs keep them for a year.
func (s *Server) mediaFile(w http.ResponseWriter, r *http.Request) {
	if s.Store == nil || s.Media == nil {
		writeErr(w, 503, "unavailable", "Image storage is not configured.", "")
		return
	}
	viewer := ""
	if u := userFrom(r.Context()); u != nil {
		viewer = u.ID
	}
	private, allowed, err := s.Media.Private(r.Context(), r.PathValue("path"), viewer)
	if err != nil {
		slog.ErrorContext(r.Context(), "media", "err", err)
		writeErr(w, 502, "storage_error", "Image storage is unavailable.", "")
		return
	}
	if !allowed { // a picture in someone's draft: as if it didn't exist
		writeErr(w, 404, "not_found", "No such image.", "")
		return
	}
	f, err := s.Store.Open(r.Context(), r.PathValue("path"))
	if errors.Is(err, storage.ErrNotFound) {
		writeErr(w, 404, "not_found", "No such image.", "")
		return
	} else if err != nil {
		slog.ErrorContext(r.Context(), "media", "err", err)
		writeErr(w, 502, "storage_error", "Image storage is unavailable.", "")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", f.ContentType)
	if private { // becomes public once posted, so shared caches must not keep it
		w.Header().Set("Cache-Control", "private, no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", f.Modified, f)
}

// shareCard serves /og/p/{id}.png. Post pages link it with ?v=, which changes whenever the card would,
// so those URLs can be cached for good; the bare URL (Download share card) is cached briefly.
func (s *Server) shareCard(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutSuffix(r.PathValue("file"), ".png")
	if !ok || s.Sharecard == nil {
		writeErr(w, 404, "not_found", "No such share card.", "")
		return
	}
	png, err := s.Sharecard.PNG(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if r.URL.Query().Get("v") != "" {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	w.Write(png)
}
