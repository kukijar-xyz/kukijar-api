package api

import (
	"net/http"
	"slices"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/roadmaps"
)

func (s *Server) roadmapRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/users/{handle}/tracks/{slug}/roadmap", s.roadmap)
	mux.HandleFunc("PUT /api/v1/tracks/{id}/roadmap", s.saveRoadmap)
	mux.HandleFunc("DELETE /api/v1/tracks/{id}/roadmap", s.noContent(s.Roadmaps.Delete))
	mux.HandleFunc("PUT /api/v1/tracks/{id}/roadmap/steps/{step}/check", s.checkStep(true))
	mux.HandleFunc("DELETE /api/v1/tracks/{id}/roadmap/steps/{step}/check", s.checkStep(false))
	mux.HandleFunc("GET /api/v1/tracks/{id}/steps", s.composerSteps)
}

type Roadmap struct {
	Version int    `json:"version"` // send it back when saving
	Club    bool   `json:"club"`    // a book club keeps the steps (its chapters); nobody edits them here
	Steps   []Step `json:"steps"`
}

type Step struct {
	ID        string     `json:"id"`
	Position  int        `json:"position"`
	Title     string     `json:"title"`
	BodyMD    string     `json:"body_md"`
	BodyHTML  string     `json:"body_html"`
	CheckedAt *time.Time `json:"checked_at"`
	Kukis     []Card     `json:"kukis"` // oldest first
}

// roadmap is a track's roadmap with the kukis on each step, or 404 when it has none.
func (s *Server) roadmap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.Tracks.BySlug(ctx, r.PathValue("handle"), r.PathValue("slug"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rm, err := s.Roadmaps.Get(ctx, t.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	byStep, err := s.Posts.ByStep(ctx, t.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, club, err := s.Clubs.OpenSteps(ctx, t.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := Roadmap{Version: rm.Version, Club: club, Steps: []Step{}}
	var all []Card // decorated in one go, then split back by step
	for _, st := range rm.Steps {
		all = append(all, s.trackCards(byStep[st.ID], TrackRef{t.ID, t.Slug, t.Title})...)
	}
	if err := s.decorate(r, all); err != nil {
		s.fail(w, r, err)
		return
	}
	for _, st := range rm.Steps {
		n := len(byStep[st.ID])
		out.Steps = append(out.Steps, Step{st.ID, st.Position, st.Title, st.BodyMD, st.BodyHTML, st.CheckedAt, all[:n:n]})
		all = all[n:]
	}
	writeJSON(w, http.StatusOK, out)
}

// saveRoadmap replaces the steps in order; version 0 creates the roadmap. Steps keep their id, check
// and kukis when they move.
func (s *Server) saveRoadmap(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Version int `json:"version"`
		Steps   []struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			BodyMD string `json:"body_md"`
		} `json:"steps"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	steps := []roadmaps.StepInput{}
	for _, st := range in.Steps {
		steps = append(steps, roadmaps.StepInput{ID: st.ID, Title: st.Title, BodyMD: st.BodyMD})
	}
	v, err := s.Roadmaps.Save(r.Context(), actor(r), r.PathValue("id"), in.Version, steps)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"version": v})
}

func (s *Server) checkStep(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.me(w, r) == nil {
			return
		}
		if err := s.Roadmaps.SetChecked(r.Context(), actor(r), r.PathValue("id"), r.PathValue("step"), on); err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"checked": on})
	}
}

type StepChoice struct {
	ID        string     `json:"id"`
	Position  int        `json:"position"`
	Title     string     `json:"title"`
	CheckedAt *time.Time `json:"checked_at"`
}

// composerSteps is the step picker for a kuki on one of the viewer's tracks. On a book club track it
// offers only the open chapters, as a kuki there needs one; selected is the one to start on.
func (s *Server) composerSteps(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	ctx := r.Context()
	t, err := s.Tracks.Owned(ctx, actor(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	steps, err := s.Roadmaps.Steps(ctx, t.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	open, club, err := s.Clubs.OpenSteps(ctx, t.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	selected := roadmaps.DefaultStep(steps, nil)
	if club { // like the web composer: the open chapters only, starting on the latest
		steps = slices.DeleteFunc(steps, func(st roadmaps.Step) bool { return !slices.Contains(open, st.ID) })
		selected = ""
		if len(steps) > 0 {
			selected = steps[len(steps)-1].ID
		}
	}
	out := struct {
		Club     bool         `json:"club"`
		Selected string       `json:"selected"`
		Steps    []StepChoice `json:"steps"`
	}{club, selected, []StepChoice{}}
	for _, st := range steps {
		out.Steps = append(out.Steps, StepChoice{st.ID, st.Position, st.Title, st.CheckedAt})
	}
	writeJSON(w, http.StatusOK, out)
}
