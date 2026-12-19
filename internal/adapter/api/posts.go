package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/reactions"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

func (s *Server) postRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/posts/{id}", s.getPost)
	mux.HandleFunc("POST /api/v1/posts", s.createPost)
	mux.HandleFunc("PUT /api/v1/posts/{id}", s.updatePost)
	mux.HandleFunc("DELETE /api/v1/posts/{id}", s.deletePost)
	mux.HandleFunc("POST /api/v1/posts/{id}/restore", s.noContent(s.Posts.Restore))
	mux.HandleFunc("PUT /api/v1/posts/{id}/reaction", s.react)
	mux.HandleFunc("DELETE /api/v1/posts/{id}/reaction", s.unreact)
	mux.HandleFunc("PUT /api/v1/posts/{id}/save", s.save(true))
	mux.HandleFunc("DELETE /api/v1/posts/{id}/save", s.save(false))
	mux.HandleFunc("POST /api/v1/images", s.uploadImage)
	mux.HandleFunc("GET /api/v1/reaction-kinds", func(w http.ResponseWriter, r *http.Request) {
		kinds := []Kind{}
		for _, k := range reactions.Kinds {
			kinds = append(kinds, Kind(k))
		}
		writeJSON(w, http.StatusOK, map[string][]Kind{"kinds": kinds})
	})
}

// Thread is one kuki with every chunk: the cookie thread screen.
type Thread struct {
	Indexable   bool      `json:"indexable"`
	ID          string    `json:"id"`
	Title       string    `json:"title"` // "" when untitled
	Author      Person    `json:"author"`
	Track       TrackFull `json:"track"`
	StepID      *string   `json:"step_id"` // the roadmap step it's on
	StepTitle   string    `json:"step_title,omitempty"`
	ReadMinutes int       `json:"read_minutes"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Folded      bool      `json:"folded"`
	Number      int       `json:"number"` // "cookie 12 on this track"
	Total       int       `json:"total"`
	Topic       *TopicRef `json:"topic"`
	Chunks      []Chunk   `json:"chunks"`
	Prev        *PostLink `json:"prev"`
	Next        *PostLink `json:"next"`
	Following   bool      `json:"following"` // the viewer follows this track
	Reactions   Reactions `json:"reactions"`
	Saved       bool      `json:"saved"`
	Own         bool      `json:"own"`
	ShareURL    string    `json:"share_url"`
	// The author's own view only:
	Reactors    *Reactors         `json:"reactors,omitempty"`
	ImageURLs   map[string]string `json:"image_urls,omitempty"`   // picture id to its /media/ path, for editing
	SlopReasons []SlopReason      `json:"slop_reasons,omitempty"` // when folded
}

type TrackFull struct {
	TrackRef
	Status      string `json:"status"`
	Description string `json:"description"`
}

type TopicRef struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Others int    `json:"others"` // other people learning it
}

type Chunk struct {
	Position int                 `json:"position"`
	HTML     string              `json:"html"`
	Content  *posts.ChunkContent `json:"content,omitempty"` // the author's own kukis only, for editing
}

type PostLink struct {
	ID      string `json:"id"`
	Excerpt string `json:"excerpt"`
}

type Reactors struct {
	Counts map[string]int `json:"counts"` // per kind, Slop included
	Total  int            `json:"total"`  // every positive reaction
	People []Reactor      `json:"people"` // newest first, never Slop
}

type Reactor struct {
	Person
	Kind  string    `json:"kind"`
	At    time.Time `json:"at"`
	Track string    `json:"track_title"` // what the reactor is learning, if anything
}

func (s *Server) getPost(w http.ResponseWriter, r *http.Request) {
	ctx, a := r.Context(), actor(r)
	t, err := s.Posts.Get(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	me := userFrom(ctx)
	own := me != nil && me.ID == t.Post.AuthorID
	out := Thread{Indexable: !t.Author.Probation && !t.Post.Folded,
		ID: t.Post.ID, Title: t.Post.Title, Author: s.person(t.Author.ID, t.Author.Handle, t.Author.DisplayName, t.Author.Color, t.Author.AvatarPath),
		Track:  TrackFull{TrackRef{t.Track.ID, t.Track.Slug, t.Track.Title}, t.Track.Status, t.Track.Description},
		StepID: t.Post.StepID, StepTitle: t.Step.Title,
		CreatedAt: t.Post.CreatedAt, UpdatedAt: t.Post.UpdatedAt, Folded: t.Post.Folded, Number: t.Number, Total: t.Total,
		Chunks: []Chunk{}, Own: own, ShareURL: s.Cfg.PublicURL() + "/p/" + t.Post.Slug}
	if t.Topic.Slug != "" {
		out.Topic = &TopicRef{t.Topic.Slug, t.Topic.Name, t.Others}
	}
	content := posts.ContentOf(t.Chunks)
	words := 0
	for i, c := range t.Chunks {
		ch := Chunk{Position: int(c.Position), HTML: c.BodyHtml}
		if own {
			ch.Content = &content.Chunks[i]
		}
		out.Chunks = append(out.Chunks, ch)
		words += len(strings.Fields(markdown.Plain(c.BodyHtml)))
	}
	out.ReadMinutes = max(1, (words+199)/200) // 200 words a minute, rounded up
	if own {
		if out.ImageURLs, err = s.Posts.ImageURLs(ctx, t.Post.AuthorID, content); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if t.Prev != nil {
		out.Prev = &PostLink{t.Prev.ID, t.Prev.Excerpt}
	}
	if t.Next != nil {
		out.Next = &PostLink{t.Next.ID, t.Next.Excerpt}
	}
	st, err := s.Follows.Of(ctx, a, t.Post.AuthorID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out.Following = st.Follows(t.Track.ID)
	if out.Reactions, out.Saved, err = s.social(r, t.Post.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	if own {
		// shortcut: newest 500 reactions only, like the web page; page them if a kuki ever gets more
		rx, err := s.Reactions.WhoReacted(ctx, a, t.Post.ID, 500)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.Reactors = &Reactors{Counts: rx.Counts, Total: rx.Total, People: []Reactor{}}
		for _, p := range rx.People {
			out.Reactors.People = append(out.Reactors.People, Reactor{s.person(p.ID, p.Handle, p.DisplayName, p.Color, p.AvatarPath), p.Kind, p.CreatedAt, p.Track})
		}
		if t.Post.Folded {
			reasons, err := s.Reactions.SlopReasons(ctx, a, t.Post.ID)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			for _, re := range reasons {
				out.SlopReasons = append(out.SlopReasons, SlopReason{re.Text, re.At})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// social is one kuki's reactions and saved state for the viewer.
func (s *Server) social(r *http.Request, id string) (Reactions, bool, error) {
	sums, err := s.Reactions.Summaries(r.Context(), actor(r), []string{id})
	if err != nil {
		return Reactions{}, false, err
	}
	saved, err := s.Saves.Among(r.Context(), actor(r), []string{id})
	return reactionsOf(sums[id]), saved[id], err
}

type Draft struct {
	TrackID string        `json:"track_id"`
	Content posts.Content `json:"content"` // 1 to 10 chunks, as the web editor stores them
}

// createPost publishes a kuki; it uses one of today's posts.
func (s *Server) createPost(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in Draft
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := s.Posts.Create(r.Context(), actor(r), posts.CreateInput{TrackID: in.TrackID, Content: in.Content})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": p.ID})
}

// updatePost replaces an own kuki's chunks. Edits don't use the daily allowance; editing a folded
// kuki reopens it, and reopened says so.
func (s *Server) updatePost(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Content posts.Content `json:"content"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	reopened, err := s.Posts.Update(r.Context(), actor(r), r.PathValue("id"), in.Content)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "reopened": reopened})
}

// DeletedPost is the answer to a delete: what the Undo screen names. The kuki can't be opened after.
type DeletedPost struct {
	ID    string    `json:"id"`
	Label string    `json:"label"` // the title, or the start of the first chunk
	Track NoteTrack `json:"track"`
	Total int       `json:"total"` // kukis left on the track
}

func (s *Server) deletePost(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	t, err := s.Posts.Get(r.Context(), r.PathValue("id"))
	if err == nil {
		err = s.Posts.Delete(r.Context(), actor(r), t.Post.ID) // not the author's: not found
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, DeletedPost{t.Post.ID, posts.Label(t.Post.Title, t.Chunks[0].BodyHtml, 60),
		NoteTrack{TrackRef{t.Track.ID, t.Track.Slug, t.Track.Title}, t.Author.Handle}, t.Total - 1})
}

// noContent runs one change on the path's {id} for the signed-in person and answers 204.
func (s *Server) noContent(do func(context.Context, *auth.Actor, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.me(w, r) == nil {
			return
		}
		if err := do(r.Context(), actor(r), r.PathValue("id")); err != nil {
			s.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// react sets the viewer's one reaction; Slop needs a reason.
func (s *Server) react(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Kind   string `json:"kind"`
		Reason string `json:"reason"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Reactions.React(r.Context(), actor(r), r.PathValue("id"), in.Kind, in.Reason); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeReactions(w, r)
}

func (s *Server) unreact(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	if err := s.Reactions.Remove(r.Context(), actor(r), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeReactions(w, r)
}

func (s *Server) writeReactions(w http.ResponseWriter, r *http.Request) {
	rx, _, err := s.social(r, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rx)
}

func (s *Server) save(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.me(w, r) == nil {
			return
		}
		if err := s.Saves.Set(r.Context(), actor(r), r.PathValue("id"), on); err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"saved": on})
	}
}

// uploadImage records a kuki picture kukijar-web stored in the bucket; put the returned id in a picture attachment.
func (s *Server) uploadImage(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Path   string `json:"path"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	img, err := s.Media.AddImage(r.Context(), actor(r), in.Path, in.Width, in.Height)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, img)
}
