package api

import (
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
)

func (s *Server) inviteRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/invites", s.myInvites)
	mux.HandleFunc("POST /api/v1/invites", s.createInvite)
	mux.HandleFunc("DELETE /api/v1/invites/{code}", s.cancelInvite)
	mux.HandleFunc("GET /api/v1/invites/{code}", s.invite)
	mux.HandleFunc("POST /api/v1/invites/{code}/accept", s.acceptInvite)
}

type MyInvites struct {
	Left      int      `json:"left"`
	Probation bool     `json:"probation"` // invites open after probation
	Invites   []Invite `json:"invites"`
}

// Invite is one of the viewer's invite links.
type Invite struct {
	Code      string     `json:"code"`
	URL       string     `json:"url"`
	ForName   string     `json:"for_name"`
	Note      string     `json:"note"`
	State     string     `json:"state"` // valid, used, expired or cancelled
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at"`
	Joined    *Person    `json:"joined"` // who accepted it
}

func (s *Server) myInvites(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	mine, err := s.Users.MyInvites(r.Context(), actor(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := MyInvites{Left: int(mine.Left), Probation: mine.Probation, Invites: []Invite{}}
	now := time.Now()
	for _, row := range mine.Invites {
		inv := s.inviteOf(row.Invite, now)
		if row.UsedName != nil && row.Invite.UsedBy != nil {
			color := ""
			if row.UsedColor != nil {
				color = *row.UsedColor
			}
			p := s.person(*row.Invite.UsedBy, row.UsedHandle, *row.UsedName, color, row.UsedPhoto)
			inv.Joined = &p
		}
		out.Invites = append(out.Invites, inv)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) inviteOf(inv users.Invite, now time.Time) Invite {
	return Invite{Code: inv.Code, URL: s.Cfg.PublicURL() + "/invite/" + inv.Code, ForName: inv.ForName, Note: inv.Note,
		State: string(users.InviteStateAt(inv, now)), CreatedAt: inv.CreatedAt, ExpiresAt: inv.ExpiresAt, UsedAt: inv.UsedAt}
}

// createInvite uses one of the viewer's invites: a single-use link that works for 14 days.
func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		ForName string `json:"for_name"` // only for the inviter, to remember who each link went to
		Note    string `json:"note"`     // shown on the invitation
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	inv, err := s.Users.CreateInvite(r.Context(), actor(r), in.ForName, in.Note)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.inviteOf(*inv, time.Now()))
}

// cancelInvite cancels a pending invite; the invite comes back to its sender.
func (s *Server) cancelInvite(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	if err := s.Users.CancelInvite(r.Context(), actor(r), r.PathValue("code")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type PublicInvite struct {
	Code      string    `json:"code"`
	Inviter   Person    `json:"inviter"`
	Note      string    `json:"note"`
	State     string    `json:"state"` // valid, used, expired or cancelled
	ExpiresAt time.Time `json:"expires_at"`
}

// invite is an invitation as its recipient sees it; no sign-in needed.
func (s *Server) invite(w http.ResponseWriter, r *http.Request) {
	inv, err := s.Users.Invite(r.Context(), r.PathValue("code"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, PublicInvite{Code: inv.Code, Note: inv.Note, State: string(inv.State), ExpiresAt: inv.ExpiresAt,
		Inviter: s.person(inv.Inviter.ID, inv.Inviter.Handle, inv.Inviter.DisplayName, inv.Inviter.Color, inv.Inviter.AvatarPath)})
}

// acceptInvite opens posting for the signed-in person.
func (s *Server) acceptInvite(w http.ResponseWriter, r *http.Request) {
	if actor(r) == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in first.", "")
		return
	}
	if err := s.Users.AcceptInvite(r.Context(), actor(r), r.PathValue("code")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
