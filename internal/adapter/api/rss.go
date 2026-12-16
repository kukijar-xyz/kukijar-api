package api

import (
	"encoding/xml"
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
)

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Self        rssSelf   `xml:"atom:link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssSelf struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

// trackRSS serves /@handle/{track}/rss.xml: the track's newest posts with every chunk's HTML.
func (s *Server) trackRSS(w http.ResponseWriter, r *http.Request) {
	handle := r.PathValue("handle")
	slug := r.PathValue("slug")
	t, err := s.Tracks.BySlug(r.Context(), handle, slug)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	owner, err := s.Users.Get(r.Context(), t.OwnerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.Posts.Feed(r.Context(), t.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	trackURL := s.Cfg.PublicURL() + "/@" + owner.Handle + "/" + t.Slug
	desc := t.Description
	if desc == "" {
		desc = owner.DisplayName + " is learning " + t.Title + " on kukijar."
	}
	f := rssFeed{Version: "2.0", Atom: "http://www.w3.org/2005/Atom", Channel: rssChannel{
		Title:       t.Title + " · " + owner.DisplayName,
		Link:        trackURL,
		Self:        rssSelf{Href: s.Cfg.AppURL + "/api/v1/users/" + owner.Handle + "/tracks/" + t.Slug + "/rss.xml", Rel: "self", Type: "application/rss+xml"},
		Description: desc,
	}}
	for _, p := range rows {
		link := s.Cfg.PublicURL() + "/p/" + p.Slug
		f.Channel.Items = append(f.Channel.Items, rssItem{
			Title:       posts.Label(p.Title, p.BodyHtml, 80),
			Link:        link,
			GUID:        link,
			PubDate:     p.CreatedAt.UTC().Format(time.RFC1123Z),
			Description: p.BodyHtml, // already sanitized at render time; encoding/xml escapes it
		})
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	enc.Encode(f)
}
