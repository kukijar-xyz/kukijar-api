package api

import (
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/comments"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
)

func (s *Server) commentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/posts/{id}/comments", s.listComments)
	mux.HandleFunc("POST /api/v1/posts/{id}/comments", s.createComment)
	mux.HandleFunc("GET /api/v1/comments/{id}/replies", s.listReplies)
	mux.HandleFunc("PUT /api/v1/comments/{id}", s.editComment)
	mux.HandleFunc("DELETE /api/v1/comments/{id}", s.noContent(s.Comments.Delete))
	mux.HandleFunc("PUT /api/v1/comments/{id}/reaction", s.reactComment)
	mux.HandleFunc("DELETE /api/v1/comments/{id}/reaction", s.unreactComment)
}

type Comment struct {
	ID         string              `json:"id"`
	ParentID   *string             `json:"parent_id"`
	State      string              `json:"state"`
	Author     *Person             `json:"author"`
	KukiAuthor bool                `json:"kuki_author"`
	HTML       string              `json:"html"`
	Content    *posts.ChunkContent `json:"content,omitempty"`
	ImageURLs  map[string]string   `json:"image_urls,omitempty"`
	Mentions   []string            `json:"mentions"`
	Edited     bool                `json:"edited"`
	CreatedAt  time.Time           `json:"created_at"`
	Reactions  Reactions           `json:"reactions"`
	Actions    []string            `json:"actions"`
	Replies    []Comment           `json:"replies"` // always empty on a reply
	Earlier    bool                `json:"earlier"`
}

// CommentPage is a page of comments; with ?comment= it also has the linked thread, or linked_gone.
type CommentPage struct {
	Page[Comment]
	Linked     *Comment `json:"linked,omitempty"`
	LinkedGone bool     `json:"linked_gone,omitempty"`
}

func (s *Server) comment(c comments.Comment) Comment {
	out := Comment{ID: c.ID, ParentID: c.ParentID, State: c.State, KukiAuthor: c.KukiAuthor, HTML: c.HTML, Content: c.Content,
		ImageURLs: c.ImageURLs, Mentions: c.Mentions, Edited: c.Edited, CreatedAt: c.CreatedAt, Reactions: reactionsOf(c.Reactions), Actions: c.Actions, Earlier: c.Earlier}
	if a := c.Author; a != nil {
		p := s.person(a.ID, a.Handle, a.Name, a.Color, a.AvatarPath)
		out.Author = &p
	}
	out.Replies = s.comments(c.Replies)
	return out
}

func (s *Server) comments(cs []comments.Comment) []Comment {
	out := []Comment{}
	for _, c := range cs {
		out = append(out, s.comment(c))
	}
	return out
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.Comments.List(r.Context(), actor(r), id, r.URL.Query().Get("cursor"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := CommentPage{Page: Page[Comment]{Items: s.comments(p.Items), Next: p.Next}}
	if linked := r.URL.Query().Get("comment"); linked != "" {
		c, err := s.Comments.Linked(r.Context(), actor(r), id, linked)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if c == nil {
			out.LinkedGone = true
		} else {
			l := s.comment(*c)
			out.Linked = &l
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// listReplies are a thread's replies older than ?cursor= (the oldest reply the app shows).
func (s *Server) listReplies(w http.ResponseWriter, r *http.Request) {
	p, err := s.Comments.Replies(r.Context(), actor(r), r.PathValue("id"), r.URL.Query().Get("cursor"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, Page[Comment]{Items: s.comments(p.Items), Next: p.Next})
}

func (s *Server) createComment(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Content  posts.ChunkContent `json:"content"`
		ParentID *string            `json:"parent_id"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := s.Comments.Create(r.Context(), actor(r), r.PathValue("id"), in.ParentID, in.Content)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.comment(c))
}

func (s *Server) editComment(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Content posts.ChunkContent `json:"content"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := s.Comments.Edit(r.Context(), actor(r), r.PathValue("id"), in.Content)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.comment(c))
}

// reactComment sets the viewer's one reaction; comments have the 5 good kinds, no Slop.
func (s *Server) reactComment(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Kind string `json:"kind"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	sum, err := s.Comments.React(r.Context(), actor(r), r.PathValue("id"), in.Kind)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, reactionsOf(sum))
}

func (s *Server) unreactComment(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	sum, err := s.Comments.Unreact(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, reactionsOf(sum))
}
