package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"log"
	"net/http"
	"path"
	"strings"
	"time"
)

// Crawler-facing files (robots.txt, sitemap, RSS, manifest, llms.txt) and per-page JSON-LD.
// All are built once from the content files at startup.

// pageDesc is the meta description for the list pages.
func pageDesc(route string) string {
	switch route {
	case "/projects":
		return "Web, mobile, AI and desktop projects built by " + site.Name + ", with screenshots and links to the code or live app."
	case "/skills":
		return "Languages, frameworks and tools " + site.Name + " works with, from full-stack web and mobile to AI, DevOps and security."
	case "/blog":
		return "Posts by " + site.Name + " about building software, AI, and the things learned along the way."
	}
	return site.Description
}

func xHandle() string {
	if site.Twitter == "" {
		return ""
	}
	return "@" + path.Base(strings.TrimSuffix(site.Twitter, "/"))
}

func sameAs() []string {
	var out []string
	for _, u := range []string{site.GitHub, site.LinkedIn, site.Twitter} {
		if u != "" {
			out = append(out, u)
		}
	}
	return out
}

func absURL(p string) string {
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}
	return site.URL + p
}

func person() map[string]any {
	p := map[string]any{
		"@type":    "Person",
		"@id":      site.URL + "/#person",
		"name":     site.Name,
		"jobTitle": site.Role,
		"url":      site.URL + "/",
		"sameAs":   sameAs(),
	}
	if site.Email != "" {
		p["email"] = "mailto:" + site.Email
	}
	return p
}

// jsonLD returns the schema.org graph for a route, or nil when the page gets none.
func jsonLD(route string, p Post) any {
	switch {
	case route == "/":
		me := person()
		me["description"] = site.Tagline
		var knows []string
		for _, g := range site.Skills {
			knows = append(knows, g.Featured...)
		}
		me["knowsAbout"] = knows
		return map[string]any{
			"@context": "https://schema.org",
			"@graph": []any{
				me,
				map[string]any{
					"@type":       "WebSite",
					"@id":         site.URL + "/#website",
					"name":        site.Name,
					"url":         site.URL + "/",
					"description": site.Description,
					"author":      map[string]any{"@id": site.URL + "/#person"},
				},
			},
		}
	case route == "/projects":
		items := make([]any, 0, len(site.Projects))
		for i, pr := range site.Projects {
			work := map[string]any{"@type": "CreativeWork", "name": pr.Title, "description": pr.Summary, "author": map[string]any{"@id": site.URL + "/#person"}}
			if pr.URL != "" {
				work["url"] = pr.URL
			}
			if pr.Image != "" {
				work["image"] = absURL(pr.Image)
			}
			items = append(items, map[string]any{"@type": "ListItem", "position": i + 1, "item": work})
		}
		return map[string]any{
			"@context":        "https://schema.org",
			"@type":           "ItemList",
			"name":            "Projects by " + site.Name,
			"url":             site.URL + "/projects",
			"itemListElement": items,
		}
	case p.Slug != "":
		post := map[string]any{
			"@context":         "https://schema.org",
			"@type":            "BlogPosting",
			"headline":         p.Title,
			"url":              site.URL + route,
			"mainEntityOfPage": site.URL + route,
			"author":           person(),
		}
		if p.Summary != "" {
			post["description"] = p.Summary
		}
		if !p.sortTime.IsZero() {
			post["datePublished"] = p.sortTime.Format("2006-01-02")
		}
		if p.Image != "" {
			post["image"] = absURL(p.Image)
		}
		return post
	}
	return nil
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func buildSitemap() []byte {
	urls := []sitemapURL{{Loc: site.URL + "/"}, {Loc: site.URL + "/projects"}, {Loc: site.URL + "/skills"}, {Loc: site.URL + "/blog"}}
	for _, p := range site.Posts {
		u := sitemapURL{Loc: site.URL + "/blog/" + p.Slug}
		if !p.sortTime.IsZero() {
			u.LastMod = p.sortTime.Format("2006-01-02")
		}
		urls = append(urls, u)
	}
	doc := struct {
		XMLName xml.Name     `xml:"urlset"`
		NS      string       `xml:"xmlns,attr"`
		URLs    []sitemapURL `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: urls}
	return marshalXML(doc)
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate,omitempty"`
	Description string `xml:"description,omitempty"`
}

func buildFeed() []byte {
	items := make([]rssItem, 0, len(site.Posts))
	for _, p := range site.Posts {
		link := site.URL + "/blog/" + p.Slug
		it := rssItem{Title: p.Title, Link: link, GUID: link, Description: p.Summary}
		if !p.sortTime.IsZero() {
			it.PubDate = p.sortTime.Format(time.RFC1123Z)
		}
		items = append(items, it)
	}
	type atomLink struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
		Type string `xml:"type,attr"`
	}
	doc := struct {
		XMLName xml.Name `xml:"rss"`
		Version string   `xml:"version,attr"`
		Atom    string   `xml:"xmlns:atom,attr"`
		Channel struct {
			Title       string    `xml:"title"`
			Link        string    `xml:"link"`
			Description string    `xml:"description"`
			Language    string    `xml:"language"`
			Self        atomLink  `xml:"atom:link"`
			Items       []rssItem `xml:"item"`
		} `xml:"channel"`
	}{Version: "2.0", Atom: "http://www.w3.org/2005/Atom"}
	ch := &doc.Channel
	ch.Title, ch.Link, ch.Description, ch.Language = site.Name+" - Blog", site.URL+"/blog", pageDesc("/blog"), "en"
	ch.Self = atomLink{Href: site.URL + "/feed.xml", Rel: "self", Type: "application/rss+xml"}
	ch.Items = items
	return marshalXML(doc)
}

func marshalXML(v any) []byte {
	out, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	return append([]byte(xml.Header), append(out, '\n')...)
}

func buildRobots() []byte {
	return []byte("User-agent: *\nAllow: /\nDisallow: /contact\nDisallow: /commits\nDisallow: /contributions\n\nSitemap: " + site.URL + "/sitemap.xml\n")
}

func buildManifest(asset func(string) string) []byte {
	shortName := site.Name // home-screen labels cut off past ~12 chars, so use the first name
	if f := strings.Fields(site.Name); len(f) > 0 {
		shortName = f[0]
	}
	out, err := json.MarshalIndent(map[string]any{
		"name":             site.Name + " - " + site.Role,
		"short_name":       shortName,
		"description":      site.Description,
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"background_color": "#0a0a0a",
		"theme_color":      "#0a0a0a",
		"icons": []map[string]string{
			{"src": asset("/static/icon-192.png"), "sizes": "192x192", "type": "image/png"},
			{"src": asset("/static/icon-512.png"), "sizes": "512x512", "type": "image/png"},
		},
	}, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	return out
}

// buildLLMs follows the llms.txt proposal: a Markdown summary AI tools can read in one request.
func buildLLMs() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n> %s\n\n%s\n", site.Name, site.Description, site.Tagline)
	if site.Bio != "" {
		fmt.Fprintf(&b, "\n%s\n", site.Bio)
	}
	b.WriteString("\n## Links\n\n")
	fmt.Fprintf(&b, "- [Website](%s/): home page with a contact form\n", site.URL)
	if site.GitHub != "" {
		fmt.Fprintf(&b, "- [GitHub](%s): code and recent commits\n", site.GitHub)
	}
	if site.LinkedIn != "" {
		fmt.Fprintf(&b, "- [LinkedIn](%s)\n", site.LinkedIn)
	}
	if site.Twitter != "" {
		fmt.Fprintf(&b, "- [X / Twitter](%s)\n", site.Twitter)
	}
	if site.Email != "" {
		fmt.Fprintf(&b, "- Email: [%s](mailto:%s)\n", site.Email, site.Email)
	}
	fmt.Fprintf(&b, "- [Projects](%s/projects): %s\n", site.URL, pageDesc("/projects"))
	fmt.Fprintf(&b, "- [Tech Stack](%s/skills): %s\n", site.URL, pageDesc("/skills"))
	fmt.Fprintf(&b, "- [Blog](%s/blog) ([RSS](%s/feed.xml))\n", site.URL, site.URL)

	b.WriteString("\n## Projects\n\n")
	for _, p := range site.Projects {
		title := p.Title
		if p.URL != "" {
			title = "[" + p.Title + "](" + p.URL + ")"
		}
		fmt.Fprintf(&b, "- %s", title)
		if p.Dates != "" {
			fmt.Fprintf(&b, " (%s)", p.Dates)
		}
		fmt.Fprintf(&b, ": %s\n", p.Summary)
	}

	b.WriteString("\n## Tech Stack\n\n")
	for _, g := range site.Skills {
		fmt.Fprintf(&b, "- %s: %s\n", g.Category, strings.Join(g.Items, ", "))
	}

	if len(site.Posts) > 0 {
		b.WriteString("\n## Blog posts\n\n")
		for _, p := range site.Posts {
			fmt.Fprintf(&b, "- [%s](%s/blog/%s)", p.Title, site.URL, p.Slug)
			if p.Summary != "" {
				fmt.Fprintf(&b, ": %s", p.Summary)
			}
			b.WriteString("\n")
		}
	}
	return []byte(b.String())
}

// serveBlob serves a prebuilt file with a short shared cache.
func serveBlob(b compressedBlob) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600, stale-while-revalidate=86400")
		writeBlob(w, r, b)
	}
}

func (s *staticStore) serveRootFile(rel string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e, ok := s.entries[rel]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		writeBlob(w, r, e.blob)
	}
}
