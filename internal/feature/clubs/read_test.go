package clubs

import (
	"errors"
	"testing"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

func TestReadModels(t *testing.T) {
	k := newClub(t)
	ctx, slug := k.ctx, k.c.Slug
	state := func(who string, want string, p *Page, err error) {
		t.Helper()
		if err != nil || p.State != want {
			t.Fatalf("%s: state %v, want %s (%v)", who, p, want, err)
		}
	}

	// Viewer states.
	p, err := k.s.Get(ctx, nil, slug)
	state("signed out", StateNone, p, err)
	p, err = k.s.Get(ctx, k.host, slug)
	state("host", StateHost, p, err)
	if len(p.People) != 1 || !p.People[0].Host || p.Current != 1 || len(p.Chapters) != 3 {
		t.Fatalf("host page: %+v", p)
	}
	asker, member, leaver := k.person(), k.person(), k.person()
	if err := k.s.Request(ctx, asker, slug, "Why not", "Mine"); err != nil {
		t.Fatal(err)
	}
	p, err = k.s.Get(ctx, asker, slug)
	state("asker", StatePending, p, err)
	if p, _ := k.s.Get(ctx, k.host, slug); len(p.Requests) != 1 || p.Requests[0].Answer != "Why not" {
		t.Fatalf("host requests: %+v", p.Requests)
	}
	k.join(member)
	k.join(leaver)
	p, err = k.s.Get(ctx, member, slug)
	state("member", StateMember, p, err)
	if p.Track == nil || p.Requests != nil || p.People != nil {
		t.Fatalf("member page: %+v", p)
	}

	// Chapter 1 counts the kukis of members, and drops those of a member who left.
	for i, a := range []*auth.Actor{member, member, leaver} {
		id, track := string(rune('a'+i)), k.track(a)
		k.exec("INSERT INTO posts (id, author_id, track_id, step_id, created_at) VALUES ($1, $2, $3, $4, $5)",
			id, a.UserID, track, k.step(track, 1), time.Now().Add(time.Duration(i)*time.Second))
		k.exec("INSERT INTO chunks (post_id, position, body_md, body_html) VALUES ($1, 1, 'x', '<p>x</p>')", id)
	}
	cp, err := k.s.Chapter(ctx, member, slug, 1)
	if err != nil || cp.Chapter.Kukis != 3 || cp.Chapter.Readers != 2 || cp.StepID == "" || cp.Prev != nil || cp.Next == nil {
		t.Fatalf("chapter 1: %+v %v", cp, err)
	}
	if err := k.s.Leave(ctx, leaver, slug); err != nil {
		t.Fatal(err)
	}
	cp, _ = k.s.Chapter(ctx, nil, slug, 1)
	if cp.Chapter.Kukis != 2 || cp.Chapter.Readers != 1 || cp.StepID != "" {
		t.Fatalf("after leave: %+v", cp.Chapter)
	}
	rows, err := k.s.Kukis(ctx, cp.Chapter.ID, time.Now().Add(time.Hour), "~")
	if err != nil || len(rows) != 2 || rows[0].Post.ID != "b" {
		t.Fatalf("kukis: %d %v", len(rows), err)
	}
	if _, err := k.s.Chapter(ctx, nil, slug, 4); err == nil {
		t.Fatal("chapter 4 of 3")
	}

	// The Reads page: the read starts today, so it is under way; it closes when full.
	soon, under, err := k.s.List(ctx, member)
	if err != nil || len(soon) != 0 || len(under) != 1 || under[0].State != StateMember || under[0].Members != 2 {
		t.Fatalf("list: %+v %+v %v", soon, under, err)
	}
	k.exec("UPDATE clubs SET starts_on = starts_on + 7")
	if soon, _, _ := k.s.List(ctx, nil); len(soon) != 1 {
		t.Fatalf("starting soon: %+v", soon)
	}
	k.exec("ALTER TABLE clubs DROP CONSTRAINT clubs_cap_check")
	k.exec("UPDATE clubs SET cap = 2")
	if soon, _, _ := k.s.List(ctx, nil); len(soon) != 0 {
		t.Fatal("a full read is listed")
	}
	p, err = k.s.Get(ctx, k.person(), slug)
	state("full", StateFull, p, err)
	k.exec("UPDATE clubs SET ended_at = now()")
	p, err = k.s.Get(ctx, nil, slug)
	state("ended", StateClosed, p, err)
}

// The Start page asks who may host; the composer asks which chapters are open.
func TestMayHostAndOpenSteps(t *testing.T) {
	k := newClub(t)
	ctx := k.ctx

	if _, busy, err := k.s.MayHost(ctx, k.host); !errors.Is(err, ErrHostBusy) || busy == nil || busy.Title != "Book" || !busy.EndsOn.Equal(k.c.EndsOn(3)) {
		t.Fatalf("busy host: %+v %v", busy, err)
	}
	a := k.person()
	if _, _, err := k.s.MayHost(ctx, a); !errors.Is(err, ErrHostProbation) {
		t.Fatalf("probation: %v", err)
	}
	k.exec("UPDATE users SET probation = false, trust = 0.5 WHERE id = $1", a.UserID)
	if _, _, err := k.s.MayHost(ctx, a); !errors.Is(err, ErrHostTrust) {
		t.Fatalf("low trust: %v", err)
	}
	k.exec("UPDATE users SET trust = 1.0 WHERE id = $1", a.UserID)
	if n, _, err := k.s.MayHost(ctx, a); err != nil || n != CapSteady {
		t.Fatalf("steady: %d %v", n, err)
	}
	k.exec("UPDATE users SET trust = 2.0 WHERE id = $1", a.UserID)
	if n, _, err := k.s.MayHost(ctx, a); err != nil || n != CapTrusted {
		t.Fatalf("trusted: %d %v", n, err)
	}

	// The read started today: only chapter 1 is open. A normal track is no club track.
	tr := k.track(k.host)
	ids, club, err := k.s.OpenSteps(ctx, tr)
	if err != nil || !club || len(ids) != 1 || ids[0] != k.step(tr, 1) {
		t.Fatalf("open steps: %v %v %v", ids, club, err)
	}
	k.exec("UPDATE clubs SET starts_on = starts_on - 7")
	if ids, _, _ := k.s.OpenSteps(ctx, tr); len(ids) != 2 || ids[1] != k.step(tr, 2) {
		t.Fatalf("a week later: %v", ids)
	}
	k.exec("INSERT INTO tracks (id, owner_id, slug, title) VALUES ('plain', $1, 'plain', 'Plain')", a.UserID)
	if ids, club, err := k.s.OpenSteps(ctx, "plain"); err != nil || club || ids != nil {
		t.Fatalf("plain track: %v %v %v", ids, club, err)
	}
}
