package api

import (
	"encoding/xml"
	"net/http"
	"time"
)

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	NS      string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	Lastmod string `xml:"lastmod,omitempty"`
}

// sitemap lists the site's own pages, then every public kuki, track, profile and topic.
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	set := sitemapURLSet{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, path := range []string{"/", "/explore", "/rules", "/privacy"} {
		set.URLs = append(set.URLs, sitemapURL{Loc: s.Cfg.PublicURL() + path})
	}
	if s.Discover != nil {
		rows, err := s.Discover.Sitemap(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, row := range rows {
			set.URLs = append(set.URLs, sitemapURL{Loc: s.Cfg.PublicURL() + row.Path, Lastmod: row.Lastmod.UTC().Format(time.RFC3339)})
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	enc.Encode(set)
}
