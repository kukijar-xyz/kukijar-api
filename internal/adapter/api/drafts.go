package api

import (
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/drafts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
)

// Drafts are the same rows the web editor saves, so a kuki started on one device goes on on another.
func (s *Server) draftRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/drafts", s.draftList)
	mux.HandleFunc("POST /api/v1/drafts", s.draftCreate)
	mux.HandleFunc("GET /api/v1/drafts/{id}", s.draftGet)
	mux.HandleFunc("PUT /api/v1/drafts/{id}", s.draftSave)
	mux.HandleFunc("DELETE /api/v1/drafts/{id}", s.noContent(s.Drafts.Trash))
	mux.HandleFunc("POST /api/v1/drafts/{id}/restore", s.noContent(s.Drafts.Restore))
	mux.HandleFunc("POST /api/v1/drafts/{id}/discard", s.noContent(s.Drafts.Discard))
	mux.HandleFunc("POST /api/v1/drafts/{id}/post", s.draftPost)
}

type DraftView struct {
	ID       string        `json:"id"`
	TrackID  *string       `json:"track_id"`
	Content  posts.Content `json:"content"`
	Revision int           `json:"revision"`
	Status   string        `json:"status"`  // editing or posted
	PostID   *string       `json:"post_id"` // when posted
	// ImageURLs maps each picture id in content to its /media/ path, to show it again.
	ImageURLs map[string]string `json:"image_urls"`
}

func (s *Server) draftList(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	list, err := s.Drafts.List(r.Context(), actor(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]drafts.Item{"drafts": list})
}

func (s *Server) draftGet(w http.ResponseWriter, r *http.Request) {
	me := s.me(w, r)
	if me == nil {
		return
	}
	d, err := s.Drafts.Get(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	images, err := s.Posts.ImageURLs(r.Context(), me.ID, d.Content)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, DraftView{d.ID, d.TrackID, d.Content, d.Revision, d.Status, d.PostID, images})
}

// draftCreate starts a draft; the server makes its id. The app never retries it on its own.
func (s *Server) draftCreate(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in drafts.Input
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	id, rev, at, err := s.Drafts.Create(r.Context(), actor(r), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		ID       string    `json:"id"`
		Revision int       `json:"revision"`
		SavedAt  time.Time `json:"saved_at"`
	}{id, rev, at})
}

// draftSave updates a draft made with draftCreate.
func (s *Server) draftSave(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in drafts.SaveInput
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	rev, at, err := s.Drafts.Save(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Revision int       `json:"revision"`
		SavedAt  time.Time `json:"saved_at"`
	}{rev, at})
}

// draftPost publishes the draft at the revision the app last saved; it uses one of today's posts.
func (s *Server) draftPost(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Revision int `json:"revision"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	id, err := s.Drafts.Post(r.Context(), actor(r), r.PathValue("id"), in.Revision)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}
