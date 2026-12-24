package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/andybalholm/brotli"
)

func resetGitHubCaches() {
	commitCache.Lock()
	commitCache.nextFetch = time.Time{}
	commitCache.val = nil
	commitCache.done = nil
	commitCache.Unlock()

	heatmapCache.Lock()
	heatmapCache.nextFetch = time.Time{}
	heatmapCache.val = Heatmap{}
	heatmapCache.done = nil
	heatmapCache.Unlock()
}

func resetContactLimit() {
	contactLimit.Lock()
	contactLimit.hits = make(map[string][]time.Time)
	contactLimit.all = nil
	contactLimit.lastSweep = time.Time{}
	contactLimit.Unlock()
}

func TestRoutes(t *testing.T) {
	resetGitHubCaches()

	// Fake GitHub search API for /commits and web page for /contributions.
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/commits" && r.URL.Query().Get("q") == "author:someone is:public":
			io.WriteString(w, `{"items":[{"html_url":"https://github.com/someone/repo/commit/abc",
				"commit":{"message":"Fix the thing\n\nlong body","author":{"date":"2026-12-01T10:00:00Z"}},
				"repository":{"full_name":"someone/repo"}}]}`)
		case r.URL.Path == "/users/someone/contributions":
			io.WriteString(w, `<h2>42
				contributions
				in the last year</h2>
				<table><tbody><tr>
				<td id="c0" data-date="2026-12-01" data-level="0"></td>
				<td id="c1" data-date="2026-12-02" data-level="4"></td>
				</tr></tbody></table>
				<tool-tip for="c1">5 contributions on December 2nd.</tool-tip>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	oldGHAPI, oldGHWeb, oldGHUser := githubAPI, githubWeb, site.GitHubUser
	githubAPI, githubWeb, site.GitHubUser = gh.URL, gh.URL, "someone"
	defer func() { githubAPI, githubWeb, site.GitHubUser = oldGHAPI, oldGHWeb, oldGHUser }()

	srv := httptest.NewServer(newMux())
	defer srv.Close()

	cases := []struct {
		path, want string
		code       int
	}{
		{"/", "Immanuel Isaiah", 200},
		{"/", "Science in Information Technology", 200},
		{"/", "Ryzen Power Manager", 200},
		{"/", "Spiral SMP Essentials", 200},
		{"/projects", "https://modrinth.com/plugin/spiral-smp-essentials", 200},
		{"/", "FlipIT", 200},
		{"/", "Boss Mike Meat Trading", 200},
		{"/", `class="project"`, 200},
		{"/", `class="socials enter"`, 200},
		{"/", "in-site", 200},
		{"/", "https://github.com/iceyio", 200},
		{"/", `<p class="project-tech">Rust, Iced, Linux</p>`, 200},
		{"/", `hx-get="/commits"`, 200},
		{"/", `hx-get="/contributions"`, 200},
		{"/", `hx-trigger="load, retry"`, 200},
		{"/", `/static/htmx.min.js`, 200},
		{"/", `--neck:`, 200},
		{"/", `dm-sans-latin.woff2`, 200},
		{"/", `srcset="`, 200},
		{"/", `width="800"`, 200},
		{"/projects", "Discord Self AI Chatbot", 200},
		{"/projects", "TempleOS VS Code Theme", 200},
		{"/projects", "https://marketplace.visualstudio.com/items?itemName=Isaiahdev.templeos-theme", 200},
		{"/projects", "SummarizeAI", 200},
		{"/projects", "IRC over SSH", 200},
		{"/projects", "Keystone", 200},
		{"/projects", `title="List" aria-pressed="true"`, 200},
		{"/projects", `<div class="projects">`, 200},
		{"/blog", `intro--wide`, 200},
		{"/blog", "Knowledge Graph vs Grep vs Embeddings", 200},
		{"/blog/knowledge-graph-vs-grep-vs-embeddings", "The short answer", 200},
		{"/blog/knowledge-graph-vs-grep-vs-embeddings", "← Back", 200},
		{"/blog/knowledge-graph-vs-grep-vs-embeddings", "data-back", 200},
		{"/blog/knowledge-graph-vs-grep-vs-embeddings", `class="show-scrollbar"`, 200},
		{"/blog", "Backend Concepts I Wish I Knew Earlier", 200},
		{"/blog/backend-concepts-i-wish-i-knew", "What to check first", 200},
		{"/blog/backend-concepts-i-wish-i-knew", `class="chroma"`, 200},
		{"/blog", "Trying Blood, the New Programming Language Faster Than Rust", 200},
		{"/blog/blood-programming-language", "Functions say what they touch", 200},
		{"/blog/nope", "", 404},
		{"/blog/..%2fmain.go", "", 404},
		{"/commits", "Fix the thing</a>", 200},
		{"/commits", "Dec 1, 2026", 200},
		{"/contributions", `class="heatmap"`, 200},
		{"/contributions", "hm-l4", 200},
		{"/contributions", "42 contributions in the last year", 200},
		{"/contributions", `class="hm-tip"`, 200},
		{"/contributions", `data-tip="5 contributions on December 2nd."`, 200},
		{"/static/site.js", "scrollTo", 200},
		{"/static/hero-hd.avif", "ftyp", 200},
		{"/static/hero-hd.webp", "WEBP", 200},
		{"/static/hero-sm.avif", "ftyp", 200},
		{"/static/hero.avif", "ftyp", 200},
		{"/static/hero-sm.webp", "WEBP", 200},
		{"/static/hero.webp", "WEBP", 200},
		{"/static/fonts/dm-sans-latin.woff2", "wOF2", 200},
		{"/static/fonts/montserrat-600-latin.woff2", "wOF2", 200},
		{"/static/projects/ryzen-power-manager.webp", "WEBP", 200},
		{"/static/projects/ryzen-power-manager-400.webp", "WEBP", 200},
		{"/static/projects/spiral-smp-essentials.webp", "WEBP", 200},
		{"/static/projects/summarizeai.webp", "WEBP", 200},
		{"/static/projects/bossmike-admin.webp", "WEBP", 200},
		{"/", `class="mascot is-loading"`, 200},
		{"/", `data-mouth="smile"`, 200},
		{"/", `data-pose="stand"`, 200},
		{"/", `class="m-body-wave"`, 200},
		{"/", `class="m-body-startled"`, 200},
		{"/", `class="m-body-dangle"`, 200},
		{"/", `class="m-lids m-lids-wide"`, 200},
		{"/", `class="m-lids m-lids-happy"`, 200},
		{"/", `class="m-lids m-lids-dizzy"`, 200},
		{"/", `class="m-mouth-surprised"`, 200},
		{"/", `class="m-mouth-dizzy"`, 200},
		{"/", `class="m-mouth-pat"`, 200},
		{"/", `class="m-fx-hit"`, 200},
		{"/", `class="m-fx-dizzy"`, 200},
		{"/", `class="m-fx-pat"`, 200},
		{"/", `class="m-bubble"`, 200},
		{"/", `class="m-flip"`, 200},
		{"/", `class="sec-head"`, 200},
		{"/", `class="cards-bar"`, 200},
		{"/", `data-tip="Home"`, 200},
		{"/", `data-tip="Projects"`, 200},
		{"/", `intro--home`, 200},
		{"/", `class="scroll-cue`, 200},
		{"/", `id="contact-form"`, 200},
		{"/", `novalidate`, 200},
		{"/", `class="field-hint"`, 200},
		{"/", `github →`, 200},
		{"/contact", `id="contact-form"`, 200},
		{"/", `Immanuel Isaiah`, 200},
		{"/", `site-footer--full`, 200},
		{"/projects", `class="mascot is-loading"`, 200},
		{"/projects", `class="page-sub"`, 200},
		{"/projects", `intro--wide`, 200},
		{"/blog", `class="page-sub"`, 200},
		{"/static/mascot.js", "m-bounce", 200},
		{"/static/mascot.js", "m-dizzy", 200},
		{"/static/mascot.js", "m-pat", 200},
		{"/static/mascot/rig.css", "--neck:", 200},
		{"/static/mascot/atlas-hd.webp", "WEBP", 200},
		{"/static/mascot/atlas.webp", "WEBP", 200},
		{"/", "data-src-low=", 200},
		{"/nope", "", 404},
	}
	for _, c := range cases {
		res, err := http.Get(srv.URL + c.path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		s := string(body)
		if res.StatusCode != c.code || !strings.Contains(s, c.want) {
			t.Errorf("%s: got %d, want %d containing %q", c.path, res.StatusCode, c.code, c.want)
		}
		if c.path == "/contributions" && strings.Contains(s, `title="5 contributions on December 2nd."`) {
			t.Errorf("/contributions: unexpected native title tooltip still present")
		}
		if c.path == "/" {
			if strings.Contains(s, `fonts.googleapis.com`) {
				t.Errorf("/: unexpected external Google Fonts link still present")
			}
			if strings.Contains(s, `class="label"`) {
				t.Errorf("/: unexpected eyebrow label still present")
			}
			if strings.Contains(s, `>↗<`) {
				t.Errorf("/: unexpected raw arrow emoji >↗< in card")
			}
			for _, placeholder := range []string{"Hi, I'm", "Your Name", `class="chip"`, `data-tip="GitHub"`, `/skills`} {
				if strings.Contains(s, placeholder) {
					t.Errorf("/: unexpected placeholder/chip/dock-github/skills link %q still present", placeholder)
				}
			}
			pi, mi := strings.Index(s, `id="projects"`), strings.Index(s, `id="commits"`)
			bi, ci := strings.Index(s, `id="blog"`), strings.Index(s, `id="contributions"`)
			if pi < 0 || mi < 0 || bi < 0 || ci < 0 || pi > ci || ci > mi || mi > bi {
				t.Errorf("/: expected #projects -> #contributions -> #commits -> #blog, got projects=%d contributions=%d commits=%d blog=%d", pi, ci, mi, bi)
			}
		}
		if c.path == "/projects" {
			for _, forbidden := range []string{`class="chip"`, `<ul class="tags">`, "bossmike-meat-trading-frontend-admin", "cafe-ordering-management-system"} {
				if strings.Contains(s, forbidden) {
					t.Errorf("/projects: unexpected %q present", forbidden)
				}
			}
			ti, li := strings.Index(s, "TempleOS VS Code Theme"), strings.Index(s, "Library Management System")
			if ti < 0 || li < 0 || li < ti {
				t.Errorf("/projects: expected Library Management System after TempleOS VS Code Theme, got temple=%d lib=%d", ti, li)
			}
			firstImgStart := strings.Index(s, `<img class="card-media"`)
			if firstImgStart < 0 {
				t.Errorf("/projects: missing card-media img")
			} else {
				firstImgEnd := strings.Index(s[firstImgStart:], ">")
				if firstImgEnd > 0 && strings.Contains(s[firstImgStart:firstImgStart+firstImgEnd], `loading="lazy"`) {
					t.Errorf("/projects: first card image should be eager, not lazy")
				}
			}
			if !strings.Contains(s, `loading="lazy"`) {
				t.Errorf("/projects: expected later card images to remain lazy-loaded")
			}
		}
		if c.path == "/blog" && strings.Contains(s, "A second post") {
			t.Errorf("/blog: unexpected placeholder post still present")
		}
		if strings.HasPrefix(c.path, "/blog/") && c.code == 200 {
			if strings.Contains(s, `class="mascot`) {
				t.Errorf("%s: mascot should be hidden on blog post pages", c.path)
			}
			if strings.Contains(s, `--neck:`) || strings.Contains(s, `/static/mascot/rig.css`) {
				t.Errorf("%s: rig CSS should not be loaded on blog post pages", c.path)
			}
			if strings.Contains(s, `site-footer--full`) {
				t.Errorf("%s: subpage should not have full-screen gradient footer", c.path)
			}
		}
		if (c.path == "/projects" || c.path == "/blog" || strings.HasPrefix(c.path, "/blog/")) && c.code == 200 {
			if !strings.Contains(s, `/static/htmx.min.js`) || !strings.Contains(s, `<div id="page" class="page-sub" hx-history-elt>`) {
				t.Errorf("%s: subpage should load htmx.min.js and mark #page for boosted navigation", c.path)
			}
			if post := strings.HasPrefix(c.path, "/blog/"); strings.Contains(s, `hx-boost="true"`) == post {
				t.Errorf("%s: only pages with the mascot should boost links", c.path)
			}
		}
		if (c.path == "/projects" || c.path == "/blog") && strings.Contains(s, `site-footer--full`) {
			t.Errorf("%s: subpage should not have full-screen gradient footer", c.path)
		}
		for _, removed := range []string{
			"A few things I've built, from small tools to full web apps.",
			"What I've pushed lately, straight from GitHub.",
			"Everything I've built, newest first.",
			"Notes on what I'm building and learning.",
		} {
			if strings.Contains(s, removed) {
				t.Errorf("%s: unexpected removed subtext %q still present", c.path, removed)
			}
		}
	}
}

func TestContactForm(t *testing.T) {
	resetContactLimit()

	var brevoStatus int = http.StatusCreated
	var gotKey string
	var gotPayload struct {
		Sender      map[string]string   `json:"sender"`
		To          []map[string]string `json:"to"`
		ReplyTo     map[string]string   `json:"replyTo"`
		Subject     string              `json:"subject"`
		TextContent string              `json:"textContent"`
		HTMLContent string              `json:"htmlContent"`
	}
	brevo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("api-key")
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(brevoStatus)
		io.WriteString(w, `{"messageId":"<test@brevo>"}`)
	}))
	defer brevo.Close()

	oldAPI := brevoAPI
	brevoAPI = brevo.URL
	defer func() { brevoAPI = oldAPI }()
	t.Setenv("BREVO_API_KEY", "test-brevo-key")
	t.Setenv("CONTACT_DEV", "")

	srv := httptest.NewServer(newMux())
	defer srv.Close()

	post := func(vals url.Values, hx bool, ipHeader ...string) (int, string) {
		req, err := http.NewRequest("POST", srv.URL+"/contact", strings.NewReader(vals.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if hx {
			req.Header.Set("HX-Request", "true")
		}
		if len(ipHeader) == 2 {
			req.Header.Set(ipHeader[0], ipHeader[1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res.StatusCode, string(body)
	}

	// 1. Validation failures (invalid email formats)
	for _, badEmail := range []string{"not-an-email", "a.b@localhost"} {
		_, body := post(url.Values{"name": {"Alex"}, "email": {badEmail}, "message": {"Hi"}}, true)
		if !strings.Contains(body, "valid email address") {
			t.Fatalf("email %q: expected validation error, got %q", badEmail, body)
		}
	}

	// 2. Rune-based validation: 101 multi-byte runes rejected, 60 runes (120 bytes) accepted
	_, body := post(url.Values{"name": {strings.Repeat("é", 101)}, "email": {"alex@example.com"}, "message": {"Hi"}}, true)
	if !strings.Contains(body, "up to 100 characters") {
		t.Fatalf("expected 101-rune name error, got %q", body)
	}

	// 3. Honeypot silently succeeds without calling Brevo
	_, body = post(url.Values{"website": {"http://spam.example"}, "name": {"Bot"}, "email": {"bot@example.com"}, "message": {"Buy"}}, true)
	if !strings.Contains(body, "Message sent!") || gotKey != "" {
		t.Fatalf("honeypot should succeed silently without hitting Brevo")
	}

	// 4. Valid submission with multi-byte runes + newline in name hits Brevo cleanly
	_, body = post(url.Values{
		"name":    {strings.Repeat("é", 60) + "\r\nExtra"},
		"email":   {"alex@example.com"},
		"message": {"Hello there!"},
	}, true)
	if !strings.Contains(body, "Message sent!") {
		t.Fatalf("expected sent confirmation, got %q", body)
	}
	if gotKey != "test-brevo-key" {
		t.Errorf("got api-key %q, want test-brevo-key", gotKey)
	}
	if strings.ContainsAny(gotPayload.Subject, "\r\n") {
		t.Errorf("Subject still contains newline: %q", gotPayload.Subject)
	}
	if !strings.Contains(gotPayload.TextContent, "Email: alex@example.com") || !strings.Contains(gotPayload.HTMLContent, `<a href="mailto:alex@example.com">alex@example.com</a>`) {
		t.Errorf("visitor email missing from body: text %q html %q", gotPayload.TextContent, gotPayload.HTMLContent)
	}
	if gotPayload.ReplyTo["email"] != "alex@example.com" || !strings.Contains(gotPayload.TextContent, "Hello there!") {
		t.Errorf("unexpected Brevo payload: %+v", gotPayload)
	}

	// 5. Brevo 500 error preserves form inputs and shows error
	brevoStatus = http.StatusInternalServerError
	status, body := post(url.Values{"name": {"Sam"}, "email": {"sam@example.com"}, "message": {"Keep this text"}}, true)
	if !strings.Contains(body, "Could not send your message") || !strings.Contains(body, "Keep this text") {
		t.Fatalf("expected Brevo error preserving message, got %q", body)
	}
	_ = status
	brevoStatus = http.StatusCreated

	// 6. Missing BREVO_API_KEY fails closed without leaking env var name
	t.Setenv("BREVO_API_KEY", "")
	_, body = post(url.Values{"name": {"Sam"}, "email": {"sam@example.com"}, "message": {"Fail closed"}}, true)
	if strings.Contains(body, "Message sent!") || strings.Contains(body, "BREVO_API_KEY") || !strings.Contains(body, "Could not send your message") {
		t.Fatalf("missing BREVO_API_KEY should fail closed without leaking config, got %q", body)
	}

	// 7. CONTACT_DEV=1 allows local logging without Brevo
	gotKey = ""
	t.Setenv("CONTACT_DEV", "1")
	_, body = post(url.Values{"name": {"Sam"}, "email": {"sam@example.com"}, "message": {"Dev mode"}}, true)
	if !strings.Contains(body, "Message sent!") || strings.Contains(body, "BREVO_API_KEY") || gotKey != "" {
		t.Fatalf("CONTACT_DEV=1 should succeed locally without Brevo or leaking key name, got %q", body)
	}

	// 8. Rate limiting blocks the 6th submit from the same IP (we already did 4 counted hits on 127.0.0.1 above)
	// Do 1 more to hit 5, then verify the 6th is blocked.
	_, body = post(url.Values{"name": {"Sam"}, "email": {"sam@example.com"}, "message": {"Hit 5"}}, true)
	if !strings.Contains(body, "Message sent!") {
		t.Fatalf("5th hit should still succeed, got %q", body)
	}
	_, body = post(url.Values{"name": {"Sam"}, "email": {"sam@example.com"}, "message": {"Hit 6"}}, true)
	if !strings.Contains(body, "Too many messages sent recently") {
		t.Fatalf("6th hit should be rate-limited, got %q", body)
	}

	// 9. Non-HTMX POST returns full HTML page (with no-store); non-HTMX GET /contact redirects to /#contact
	reqPost, _ := http.NewRequest("POST", srv.URL+"/contact", strings.NewReader(url.Values{"name": {"Visitor"}, "email": {"v@example.com"}, "message": {"No JS"}}.Encode()))
	reqPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPost.Header.Set("X-Forwarded-For", "203.0.113.42")
	resPost, err := http.DefaultClient.Do(reqPost)
	if err != nil {
		t.Fatal(err)
	}
	postBody, _ := io.ReadAll(resPost.Body)
	resPost.Body.Close()
	body = string(postBody)
	if !strings.Contains(body, "<!DOCTYPE html>") || !strings.Contains(body, "Message sent!") {
		t.Fatalf("non-HTMX POST should render full HTML page, got %q", body[:min(len(body), 200)])
	}
	if cc := resPost.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("POST /contact Cache-Control = %q, want no-store", cc)
	}

	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedir.Get(srv.URL + "/contact")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/#contact" {
		t.Fatalf("non-HTMX GET /contact: got %d location %q, want 303 /#contact", res.StatusCode, res.Header.Get("Location"))
	}
	if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("non-HTMX GET /contact Cache-Control = %q, want no-store", cc)
	}
	if !strings.Contains(strings.Join(res.Header.Values("Vary"), ","), "HX-Request") {
		t.Fatalf("non-HTMX GET /contact Vary = %v, want HX-Request", res.Header.Values("Vary"))
	}

	req, _ := http.NewRequest("GET", srv.URL+"/contact", nil)
	req.Header.Set("HX-Request", "true")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	frag, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(frag), "<!DOCTYPE html>") || !strings.Contains(string(frag), `id="contact-form"`) {
		t.Fatalf("HTMX GET /contact should return bare contact-form fragment")
	}
	if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("HTMX GET /contact Cache-Control = %q, want no-store", cc)
	}
	if !strings.Contains(strings.Join(res.Header.Values("Vary"), ","), "HX-Request") {
		t.Fatalf("HTMX GET /contact Vary = %v, want HX-Request", res.Header.Values("Vary"))
	}

	// 10. clientIP trusts forwarded headers only from loopback/private proxy
	rProxy := httptest.NewRequest("POST", "/contact", nil)
	rProxy.RemoteAddr = "127.0.0.1:1234"
	rProxy.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.5, 10.0.0.1")
	if got := clientIP(rProxy); got != "203.0.113.5" {
		t.Errorf("clientIP(loopback proxy XFF) = %q, want 203.0.113.5", got)
	}
	rRealIP := httptest.NewRequest("POST", "/contact", nil)
	rRealIP.RemoteAddr = "10.0.0.5:5555"
	rRealIP.Header.Set("X-Real-IP", "203.0.113.8")
	if got := clientIP(rRealIP); got != "203.0.113.8" {
		t.Errorf("clientIP(private proxy X-Real-IP) = %q, want 203.0.113.8", got)
	}
	rDirect := httptest.NewRequest("POST", "/contact", nil)
	rDirect.RemoteAddr = "198.51.100.7:4321"
	rDirect.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := clientIP(rDirect); got != "198.51.100.7" {
		t.Errorf("clientIP(direct public IP) = %q, want 198.51.100.7", got)
	}

	// 11. Rate-limit map prunes expired entries
	resetContactLimit()
	contactLimit.Lock()
	expired := time.Now().Add(-20 * time.Minute)
	for i := range 1030 {
		contactLimit.hits[fmt.Sprintf("192.0.2.%d", i)] = []time.Time{expired}
	}
	contactLimit.Unlock()
	if !allowContact("198.51.100.99") {
		t.Fatalf("allowContact should succeed for fresh IP")
	}
	contactLimit.Lock()
	n := len(contactLimit.hits)
	contactLimit.Unlock()
	if n != 1 {
		t.Errorf("expected expired rate-limit entries to be pruned, got %d keys", n)
	}
}

func TestCommitsFallbackAndCache(t *testing.T) {
	resetGitHubCaches()

	var searchStatus atomic.Int32
	var commitStatus atomic.Int32
	var commitHits atomic.Int32
	searchStatus.Store(http.StatusForbidden)
	commitStatus.Store(http.StatusOK)

	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/commits":
			w.WriteHeader(int(searchStatus.Load()))
		case "/users/someone/events/public":
			io.WriteString(w, `[
				{"type":"PushEvent","repo":{"name":"someone/a"},"payload":{"head":"sha1"}},
				{"type":"PushEvent","repo":{"name":"someone/b"},"payload":{"head":"sha2"}},
				{"type":"PushEvent","repo":{"name":"someone/c"},"payload":{"head":"sha3"}}
			]`)
		case "/repos/someone/a/commits/sha1", "/repos/someone/b/commits/sha2", "/repos/someone/c/commits/sha3":
			commitHits.Add(1)
			st := int(commitStatus.Load())
			if st != http.StatusOK {
				w.WriteHeader(st)
				return
			}
			io.WriteString(w, `{"html_url":"https://github.com`+r.URL.Path+`","commit":{"message":"Fallback commit `+r.URL.Path+`","author":{"date":"2026-12-02T12:00:00Z"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()

	oldGHAPI, oldGHUser := githubAPI, site.GitHubUser
	githubAPI, site.GitHubUser = gh.URL, "someone"
	defer func() { githubAPI, site.GitHubUser = oldGHAPI, oldGHUser }()

	srv := httptest.NewServer(newMux())
	defer srv.Close()

	// 1. 403 on search falls back to push events
	res, err := http.Get(srv.URL + "/commits")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(body), "Fallback commit /repos/someone/a/commits/sha1") ||
		!strings.Contains(string(body), "Fallback commit /repos/someone/b/commits/sha2") {
		t.Fatalf("expected fallback commits, got %q", string(body))
	}

	// 2. Error on refresh preserves stale cache
	commitCache.Lock()
	commitCache.nextFetch = time.Now().Add(-time.Second)
	commitCache.Unlock()
	searchStatus.Store(http.StatusInternalServerError)

	res, err = http.Get(srv.URL + "/commits")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(body), "Fallback commit /repos/someone/a/commits/sha1") {
		t.Fatalf("expected stale cache to be preserved on error, got %q", string(body))
	}
	// Step 2 refreshed in the background; let it finish so it cannot race step 3's counters and cache reset.
	commitCache.Lock()
	refreshing := commitCache.done
	commitCache.Unlock()
	if refreshing != nil {
		<-refreshing
	}

	// 3. Fallback stops immediately on 403 from /repos/.../commits/...
	resetGitHubCaches()
	commitHits.Store(0)
	searchStatus.Store(http.StatusForbidden)
	commitStatus.Store(http.StatusForbidden)

	res, err = http.Get(srv.URL + "/commits")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := commitHits.Load(); got != 1 {
		t.Errorf("expected fallback loop to stop after 1st 403, got %d commit lookups", got)
	}
}

func TestLoadSiteAndMarkdownPosts(t *testing.T) {
	fsys := fstest.MapFS{
		"content/site.json":     {Data: []byte(`{"name":"Test Dev","tagline":"Builds things","email":"dev@example.com"}`)},
		"content/projects.json": {Data: []byte(`[{"title":"Proj","dates":"2026","summary":"Cool"}]`)},
		"content/posts/older.md": {Data: []byte(`---
title: Older Post
date: Nov 2026
---

Hello again
`)},
		"content/posts/newest.md": {Data: []byte(`---
title: Newest Post
date: 2026-12-21
summary: With cover image
image: /static/posts/cover.webp
---

- one
- two

![Diagram](/static/posts/diagram.png)
`)},
		"static/posts/cover.webp": {Data: []byte("x")},
	}

	s, err := loadSite(fsys)
	if err != nil {
		t.Fatalf("loadSite: %v", err)
	}
	if len(s.Posts) != 2 {
		t.Fatalf("got %d posts, want 2", len(s.Posts))
	}
	if s.Posts[0].Slug != "newest" || s.Posts[1].Slug != "older" {
		t.Errorf("posts not sorted newest-first: %+v", s.Posts)
	}
	if s.Posts[0].Date != "Dec 21, 2026" {
		t.Errorf("got formatted date %q, want Dec 21, 2026", s.Posts[0].Date)
	}
	if s.Posts[0].Image != "/static/posts/cover.webp" {
		t.Errorf("got image %q, want /static/posts/cover.webp", s.Posts[0].Image)
	}
	rendered := string(s.Posts[0].Body)
	if !strings.Contains(rendered, "<ul>") || !strings.Contains(rendered, "<li>one</li>") || !strings.Contains(rendered, `<img src="/static/posts/diagram.png" alt="Diagram">`) {
		t.Errorf("unexpected rendered markdown: %q", rendered)
	}

	same := func(p string) string { return p }
	tmpl := template.Must(template.New("").Funcs(templateFuncs(same, same)).ParseFS(files, "templates/*.html"))
	var blogBuf, postBuf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&blogBuf, "blog.html", page{Site: s, Title: "Blog"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(blogBuf.String(), `class="post-thumb" src="/static/posts/cover.webp"`) {
		t.Errorf("blog.html missing post-thumb for post image")
	}
	var projectsBuf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&projectsBuf, "projects.html", page{Site: s, Title: "Projects"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(projectsBuf.String(), `<article class="project">`) {
		t.Errorf("projects.html should render a project without a url as an article")
	}
	if err := tmpl.ExecuteTemplate(&postBuf, "post.html", page{Site: s, Title: s.Posts[0].Title, Post: s.Posts[0], Body: s.Posts[0].Body}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(postBuf.String(), `class="post-cover enter"`) || !strings.Contains(postBuf.String(), `src="/static/posts/cover.webp"`) {
		t.Errorf("post.html missing post-cover for post image")
	}

	// Missing title fails loadSite
	badFS := fstest.MapFS{
		"content/site.json":       {Data: []byte(`{"name":"Test"}`)},
		"content/projects.json":   {Data: []byte(`[]`)},
		"content/posts/broken.md": {Data: []byte("---\ndate: 2026-12-21\n---\nNo title\n")},
	}
	if _, err := loadSite(badFS); err == nil {
		t.Errorf("expected error for post missing title")
	}
	for _, fm := range []string{"date: December 30, 2026", "image: /static/nope.webp"} {
		badFS["content/posts/broken.md"] = &fstest.MapFile{Data: []byte("---\ntitle: T\n" + fm + "\n---\nhi\n")}
		if _, err := loadSite(badFS); err == nil {
			t.Errorf("expected error for post with %q", fm)
		}
	}

	if w, h := staticImageDimensions(files, "/static/icon-192.png"); w != 192 || h != 192 {
		t.Errorf("PNG dimensions = %dx%d, want 192x192", w, h)
	}
}

func TestCompressionAndCaching(t *testing.T) {
	srv := httptest.NewServer(newMux())
	defer srv.Close()

	rawClient := &http.Client{
		Transport: &http.Transport{DisableCompression: true},
	}

	get := func(path, enc, inm string) (*http.Response, []byte) {
		req, err := http.NewRequest("GET", srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if enc != "" {
			req.Header.Set("Accept-Encoding", enc)
		}
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		res, err := rawClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, body
	}

	// 1. Brotli compression on HTML and CSS
	res, brBody := get("/", "br, gzip", "")
	if res.StatusCode != 200 || res.Header.Get("Content-Encoding") != "br" {
		t.Fatalf("/: got status=%d enc=%q, want 200 br", res.StatusCode, res.Header.Get("Content-Encoding"))
	}
	if cc := res.Header.Get("Cache-Control"); cc != "public, max-age=0, must-revalidate" {
		t.Fatalf("/: got Cache-Control=%q, want public, max-age=0, must-revalidate", cc)
	}
	plain, err := io.ReadAll(brotli.NewReader(bytes.NewReader(brBody)))
	if err != nil || !strings.Contains(string(plain), "Immanuel Isaiah") {
		t.Fatalf("failed to decode Brotli /: err=%v", err)
	}
	etag := res.Header.Get("ETag")
	if etag == "" || !strings.HasSuffix(etag, `-br"`) {
		t.Fatalf("expected -br ETag on /, got %q", etag)
	}

	// 2. Conditional GET 304 Not Modified on HTML (only for matching encoding)
	res304, body304 := get("/", "br", etag)
	if res304.StatusCode != http.StatusNotModified || len(body304) != 0 {
		t.Fatalf("/: got %d len=%d on matching ETag, want 304 empty", res304.StatusCode, len(body304))
	}
	resGzip, _ := get("/", "gzip", "")
	gzipEtag := resGzip.Header.Get("ETag")
	if !strings.HasSuffix(gzipEtag, `-gzip"`) {
		t.Fatalf("expected -gzip ETag on /, got %q", gzipEtag)
	}
	resMismatch, _ := get("/", "gzip", etag)
	if resMismatch.StatusCode != http.StatusOK {
		t.Fatalf("/: got %d when sending br ETag with Accept-Encoding: gzip, want 200", resMismatch.StatusCode)
	}

	// Dynamic renderCompressed with Brotli (pooled writer)
	dynReq, _ := http.NewRequest("GET", srv.URL+"/contact", nil)
	dynReq.Header.Set("HX-Request", "true")
	dynReq.Header.Set("Accept-Encoding", "br")
	dynRes, err := rawClient.Do(dynReq)
	if err != nil {
		t.Fatal(err)
	}
	dynBody, _ := io.ReadAll(dynRes.Body)
	dynRes.Body.Close()
	if dynRes.StatusCode != http.StatusOK || dynRes.Header.Get("Content-Encoding") != "br" {
		t.Fatalf("GET /contact br: got status=%d enc=%q, want 200 br", dynRes.StatusCode, dynRes.Header.Get("Content-Encoding"))
	}
	dynPlain, err := io.ReadAll(brotli.NewReader(bytes.NewReader(dynBody)))
	if err != nil || !strings.Contains(string(dynPlain), `id="contact-form"`) {
		t.Fatalf("failed to decode Brotli /contact fragment: err=%v", err)
	}

	// 3. Extract fingerprinted CSS URL, verify immutable Cache-Control + Gzip + 304
	m := regexp.MustCompile(`/static/style\.css\?v=[a-f0-9]+`).Find(plain)
	if m == nil {
		t.Fatalf("expected fingerprinted style.css link in /")
	}
	cssRes, gzBody := get(string(m), "gzip", "")
	if cssRes.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("style.css: got enc=%q, want gzip", cssRes.Header.Get("Content-Encoding"))
	}
	if cc := cssRes.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") || !strings.Contains(cc, "31536000") {
		t.Fatalf("style.css: got Cache-Control=%q, want immutable 1yr", cc)
	}
	gr, err := gzip.NewReader(bytes.NewReader(gzBody))
	if err != nil {
		t.Fatal(err)
	}
	cssPlain, _ := io.ReadAll(gr)
	gr.Close()
	for _, heroURL := range []string{
		"/static/hero-hd.avif?v=",
		"/static/hero-hd.webp?v=",
		"/static/hero.webp?v=",
		"/static/hero.avif?v=",
		"/static/hero-sm.avif?v=",
		"/static/hero-sm.webp?v=",
	} {
		if !strings.Contains(string(cssPlain), heroURL) {
			t.Errorf("style.css should fingerprint %s", heroURL)
		}
	}
	if !strings.Contains(string(cssPlain), "height: 100lvh") {
		t.Errorf("style.css missing height: 100lvh on .hero-bg for mobile scroll")
	}
	if !strings.Contains(string(cssPlain), ".in-site .hero-bg { animation: none; }") ||
		!strings.Contains(string(cssPlain), "@keyframes enter-nav") ||
		!strings.Contains(string(cssPlain), ".in-site .mascot { transition: none; }") {
		t.Errorf("style.css missing .in-site transition overrides")
	}
	if strings.Contains(string(cssPlain), "shimmer 1") || !strings.Contains(string(cssPlain), "color: transparent; font-size: 0;") {
		t.Errorf("style.css should have a still image placeholder and hidden alt-text styles")
	}
	if !strings.Contains(string(cssPlain), "-webkit-tap-highlight-color: transparent") {
		t.Errorf("style.css missing -webkit-tap-highlight-color: transparent for mobile mascot")
	}
	if strings.Contains(string(cssPlain), "m-bounce-crouch") {
		t.Errorf("style.css should not use m-bounce-crouch during hit animation")
	}
	if !strings.Contains(string(cssPlain), ".m-dizzy *") || !strings.Contains(string(cssPlain), ".m-pat *") {
		t.Errorf("style.css missing reduced-motion rules for .m-dizzy and .m-pat")
	}
	css304, _ := get(string(m), "gzip", cssRes.Header.Get("ETag"))
	if css304.StatusCode != http.StatusNotModified {
		t.Errorf("style.css: got %d on matching ETag, want 304", css304.StatusCode)
	}

	// Stale version query parameter must not be cached as immutable.
	staleRes, _ := get("/static/mascot/atlas.webp?v=stale000", "identity", "")
	if cc := staleRes.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("stale versioned static asset got Cache-Control=%q, want no-store", cc)
	}

	// 4. Binary assets (.avif, .webp, .woff2) are NOT double-compressed
	for _, binPath := range []string{"/static/hero-hd.avif", "/static/hero.avif", "/static/hero.webp", "/static/fonts/dm-sans-latin.woff2"} {
		bres, _ := get(binPath, "br, gzip", "")
		if bres.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s: unexpected Content-Encoding %q", binPath, bres.Header.Get("Content-Encoding"))
		}
		if strings.HasSuffix(binPath, ".avif") && bres.Header.Get("Content-Type") != "image/avif" {
			t.Errorf("%s: got Content-Type %q, want image/avif", binPath, bres.Header.Get("Content-Type"))
		}
	}

	// 5. Service Worker route
	swRes, swBody := get("/sw.js", "identity", "")
	if swRes.StatusCode != 200 || !strings.Contains(swRes.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("/sw.js: got %d ct=%q", swRes.StatusCode, swRes.Header.Get("Content-Type"))
	}
	if cc := swRes.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("/sw.js: got Cache-Control=%q, want no-cache", cc)
	}
	if strings.Contains(string(swBody), "__BUILD_HASH__") {
		t.Errorf("/sw.js still contains unreplaced __BUILD_HASH__")
	}
}

func TestSaveDataLiteMode(t *testing.T) {
	srv := httptest.NewServer(newMux())
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/", nil)
	req.Header.Set("Save-Data", "on")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	s := string(body)

	if !strings.Contains(s, `class="lite save-data"`) {
		t.Errorf("Save-Data: on should add lite save-data classes on <html>")
	}
	if strings.Contains(s, "@font-face") {
		t.Errorf("Save-Data: on should omit @font-face rules")
	}
	if strings.Contains(s, `class="mascot`) {
		t.Errorf("Save-Data: on should omit mascot markup")
	}
	if strings.Contains(s, `srcset="`) {
		t.Errorf("Save-Data: on should omit srcset and serve 400w thumbnails directly")
	}
	if !strings.Contains(strings.Join(res.Header.Values("Vary"), ","), "Save-Data") {
		t.Errorf("Vary header missing Save-Data: %v", res.Header.Values("Vary"))
	}
}

func TestGitHubStaleWhileRevalidate(t *testing.T) {
	resetGitHubCaches()

	var commitRev atomic.Int32
	commitRev.Store(1)
	var delay atomic.Bool

	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if delay.Load() {
			time.Sleep(350 * time.Millisecond)
		}
		switch r.URL.Path {
		case "/search/commits":
			n := commitRev.Load()
			fmt.Fprintf(w, `{"items":[{"html_url":"https://github.com/someone/repo/commit/%d","commit":{"message":"Commit v%d","author":{"date":"2026-12-01T10:00:00Z"}},"repository":{"full_name":"someone/repo"}}]}`, n, n)
		case "/users/someone/contributions":
			n := commitRev.Load()
			fmt.Fprintf(w, `<h2>%d contributions in the last year</h2><table><tbody><tr><td id="c0" data-date="2026-12-01" data-level="2"></td></tr></tbody></table>`, n*10)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()

	oldGHAPI, oldGHWeb, oldGHUser := githubAPI, githubWeb, site.GitHubUser
	githubAPI, githubWeb, site.GitHubUser = gh.URL, gh.URL, "someone"
	defer func() { githubAPI, githubWeb, site.GitHubUser = oldGHAPI, oldGHWeb, oldGHUser }()

	srv := httptest.NewServer(newMux())
	defer srv.Close()

	// Cold fill
	res, err := http.Get(srv.URL + "/commits")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "Commit v1") {
		t.Fatalf("expected Commit v1, got %q", string(b))
	}
	res, err = http.Get(srv.URL + "/contributions")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "10 contributions in the last year") {
		t.Fatalf("expected 10 contributions, got %q", string(b))
	}

	// Expire caches and make GitHub slow (350ms) returning v2
	commitRev.Store(2)
	delay.Store(true)
	commitCache.Lock()
	commitCache.nextFetch = time.Now().Add(-time.Second)
	commitCache.Unlock()
	heatmapCache.Lock()
	heatmapCache.nextFetch = time.Now().Add(-time.Second)
	heatmapCache.Unlock()

	start := time.Now()
	res, err = http.Get(srv.URL + "/commits")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	elapsed := time.Since(start)
	if !strings.Contains(string(b), "Commit v1") || elapsed > 150*time.Millisecond {
		t.Fatalf("expected immediate stale Commit v1 (<150ms), got %q in %v", string(b), elapsed)
	}

	start = time.Now()
	res, err = http.Get(srv.URL + "/contributions")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	elapsed = time.Since(start)
	if !strings.Contains(string(b), "10 contributions") || elapsed > 150*time.Millisecond {
		t.Fatalf("expected immediate stale contributions (<150ms), got %q in %v", string(b), elapsed)
	}

	// Wait for background SWR refresh to finish, then confirm fresh v2 data
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		res, _ = http.Get(srv.URL + "/commits")
		b, _ = io.ReadAll(res.Body)
		res.Body.Close()
		if strings.Contains(string(b), "Commit v2") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(string(b), "Commit v2") {
		t.Fatalf("expected background SWR refresh to yield Commit v2, got %q", string(b))
	}
	res, _ = http.Get(srv.URL + "/contributions")
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "20 contributions") {
		t.Fatalf("expected background SWR refresh to yield 20 contributions, got %q", string(b))
	}
}

func TestContactRateLimitIPv6AndDailyCap(t *testing.T) {
	resetContactLimit()
	defer resetContactLimit()

	// Every address in one /64 shares a bucket.
	for i := range contactPerIP {
		if !allowContact(fmt.Sprintf("2001:db8:1:2::%x", i+1)) {
			t.Fatalf("send %d from the /64 should be allowed", i+1)
		}
	}
	if allowContact("2001:db8:1:2::ffff") {
		t.Fatal("a new address in the same /64 should be rate-limited")
	}
	if !allowContact("2001:db8:1:3::1") {
		t.Fatal("a different /64 should be allowed")
	}

	// The daily cap holds even when every sender is new.
	resetContactLimit()
	for i := range contactPerDay {
		if !allowContact(fmt.Sprintf("198.51.100.%d", i)) {
			t.Fatalf("send %d should be under the daily cap", i+1)
		}
	}
	if allowContact("203.0.113.1") {
		t.Fatal("send past the daily cap should be refused")
	}
}

func TestHeatmapLayoutAndEmptyFragment(t *testing.T) {
	resetGitHubCaches()
	defer resetGitHubCaches()

	var fail atomic.Bool
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		// 2026-01-27 (a Tuesday) through 2026-03-21, newest first: GitHub's order is not by date either.
		io.WriteString(w, `<table>`)
		start := time.Date(2026, 1, 27, 0, 0, 0, 0, time.UTC)
		for i := 53; i >= 0; i-- {
			fmt.Fprintf(w, `<td data-date="%s" data-level="1"></td>`, start.AddDate(0, 0, i).Format("2006-01-02"))
		}
		io.WriteString(w, `</table>`)
	}))
	defer gh.Close()
	oldWeb := githubWeb
	githubWeb = gh.URL
	defer func() { githubWeb = oldWeb }()

	hm, err := fetchHeatmap(t.Context(), "someone")
	if err != nil {
		t.Fatal(err)
	}
	// Sunday and Monday are padding, so the first day sits in the Tuesday row.
	if len(hm.Days) != 56 || hm.Days[0].Level != -1 || hm.Days[1].Level != -1 || hm.Days[2].Date != "2026-01-27" {
		t.Fatalf("want 56 cells starting with 2 pads then 2026-01-27, got %d cells: %+v", len(hm.Days), hm.Days[:3])
	}
	if hm.Days[55].Date != "2026-03-21" || hm.Weeks != 8 {
		t.Errorf("last day %q, weeks %d; want 2026-03-21, 8", hm.Days[55].Date, hm.Weeks)
	}
	// Feb starts one column after Jan, too close for a label; Mar 1 opens week 6.
	want := []ContribMonth{{Name: "Jan", Col: 1}, {Name: "Mar", Col: 6}}
	if fmt.Sprint(hm.Months) != fmt.Sprint(want) {
		t.Errorf("Months = %+v, want %+v", hm.Months, want)
	}

	// A failed fetch renders the empty fragment, which no cache may keep.
	fail.Store(true)
	oldUser := site.GitHubUser
	site.GitHubUser = "someone"
	defer func() { site.GitHubUser = oldUser }()
	srv := httptest.NewServer(newMux())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/contributions")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("empty /contributions Cache-Control = %q, want no-store", cc)
	}
}

func TestSEOFilesAndHead(t *testing.T) {
	srv := httptest.NewServer(newMux())
	defer srv.Close()
	get := func(path string) (int, string, http.Header) {
		t.Helper()
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body), res.Header
	}

	code, robots, _ := get("/robots.txt")
	if code != 200 || !strings.Contains(robots, "Sitemap: "+site.URL+"/sitemap.xml") || !strings.Contains(robots, "Disallow: /contact") {
		t.Errorf("robots.txt: %d %q", code, robots)
	}

	code, sm, hdr := get("/sitemap.xml")
	var urlset struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(sm), &urlset); err != nil || code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "application/xml") {
		t.Fatalf("sitemap: %d %v %q", code, err, sm)
	}
	locs := map[string]bool{}
	for _, u := range urlset.URLs {
		locs[u.Loc] = true
	}
	for _, want := range []string{"/", "/projects", "/blog", "/blog/knowledge-graph-vs-grep-vs-embeddings"} {
		if !locs[site.URL+want] {
			t.Errorf("sitemap missing %s", want)
		}
	}

	code, feed, _ := get("/feed.xml")
	var rss struct {
		Channel struct {
			Items []struct {
				Link    string `xml:"link"`
				PubDate string `xml:"pubDate"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal([]byte(feed), &rss); err != nil || code != 200 || len(rss.Channel.Items) != len(site.Posts) {
		t.Fatalf("feed: %d %v %q", code, err, feed)
	}
	if rss.Channel.Items[0].Link != site.URL+"/blog/"+site.Posts[0].Slug || rss.Channel.Items[0].PubDate == "" {
		t.Errorf("feed item: %+v", rss.Channel.Items[0])
	}

	code, mf, _ := get("/site.webmanifest")
	var manifest struct {
		Name  string `json:"name"`
		Icons []struct {
			Src string `json:"src"`
		} `json:"icons"`
	}
	if err := json.Unmarshal([]byte(mf), &manifest); err != nil || code != 200 || len(manifest.Icons) != 2 {
		t.Fatalf("manifest: %d %v %q", code, err, mf)
	}
	for _, ic := range manifest.Icons {
		if c, _, _ := get(ic.Src); c != 200 {
			t.Errorf("manifest icon %s: %d", ic.Src, c)
		}
	}

	code, llms, _ := get("/llms.txt")
	if code != 200 || !strings.HasPrefix(llms, "# "+site.Name) || !strings.Contains(llms, "Built with Rust, Iced, Linux.") || !strings.Contains(llms, "mailto:"+site.Email) {
		t.Errorf("llms.txt: %d %q", code, llms)
	}

	if code, ico, _ := get("/favicon.ico"); code != 200 || len(ico) == 0 {
		t.Errorf("favicon.ico: %d", code)
	}

	_, home, _ := get("/")
	for _, want := range []string{
		"<title>Immanuel Isaiah Peligrino - Software Engineer</title>",
		`<link rel="canonical" href="` + site.URL + `/">`,
		`<meta property="og:image" content="` + site.URL + `/static/og.jpg?v=`,
		`<link rel="manifest" href="/site.webmanifest">`,
		`type="application/rss+xml"`,
	} {
		if !strings.Contains(home, want) {
			t.Errorf("home head missing %q", want)
		}
	}
	_, projects, _ := get("/projects")
	if !strings.Contains(projects, "<title>Projects - Immanuel Isaiah Peligrino</title>") {
		t.Error("projects title should use the - separator")
	}

	ldRe := regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)
	for path, wantType := range map[string]string{"/": "Person", "/projects": "ItemList", "/blog/knowledge-graph-vs-grep-vs-embeddings": "BlogPosting"} {
		_, body, _ := get(path)
		m := ldRe.FindStringSubmatch(body)
		if m == nil {
			t.Errorf("%s: no JSON-LD", path)
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(m[1]), &v); err != nil {
			t.Errorf("%s: JSON-LD does not parse: %v\n%s", path, err, m[1])
		}
		if !strings.Contains(m[1], `"`+wantType+`"`) {
			t.Errorf("%s: JSON-LD missing type %s", path, wantType)
		}
	}

	for _, path := range []string{"/nope", "/blog/nope", "/a/b/c"} {
		code, body, hdr := get(path)
		if code != 404 || !strings.Contains(body, "Page not found") || !strings.Contains(body, `content="noindex"`) || strings.Contains(body, `rel="canonical"`) {
			t.Errorf("%s: got %d, want styled 404 page", path, code)
		}
		if hdr.Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("%s: content type %q", path, hdr.Get("Content-Type"))
		}
	}
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	old, err := noRedir.Get(srv.URL + "/skills")
	if err != nil {
		t.Fatal(err)
	}
	old.Body.Close()
	if loc := old.Header.Get("Location"); old.StatusCode != http.StatusMovedPermanently || loc != "/projects" {
		t.Errorf("/skills: got %d %q, want 301 /projects", old.StatusCode, loc)
	}
	slash, err := noRedir.Get(srv.URL + "/projects/?a=1")
	if err != nil {
		t.Fatal(err)
	}
	slash.Body.Close()
	if loc := slash.Header.Get("Location"); slash.StatusCode != http.StatusMovedPermanently || loc != "/projects?a=1" {
		t.Errorf("/projects/?a=1: got %d %q, want 301 /projects?a=1", slash.StatusCode, loc)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/nope", nil)
	req.Header.Set("Save-Data", "on")
	req.Header.Set("Accept-Encoding", "br")
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 || res.Header.Get("Content-Encoding") != "br" {
		t.Errorf("lite 404: %d %q", res.StatusCode, res.Header.Get("Content-Encoding"))
	}
}

func TestContactTurnstile(t *testing.T) {
	resetContactLimit()
	var verifyStatus atomic.Int32
	verifyStatus.Store(http.StatusOK)
	var gotSecret, gotToken string
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if st := int(verifyStatus.Load()); st != http.StatusOK {
			w.WriteHeader(st)
			io.WriteString(w, `{"success":false}`)
			return
		}
		r.ParseForm()
		gotSecret, gotToken = r.FormValue("secret"), r.FormValue("response")
		fmt.Fprintf(w, `{"success":%t}`, gotToken == "good-token")
	}))
	defer verify.Close()
	oldAPI := turnstileAPI
	turnstileAPI = verify.URL
	defer func() { turnstileAPI = oldAPI }()
	t.Setenv("BREVO_API_KEY", "")
	t.Setenv("CONTACT_DEV", "1")
	t.Setenv("TURNSTILE_SITE_KEY", "site-key-123")
	t.Setenv("TURNSTILE_SECRET_KEY", "secret-456")

	srv := httptest.NewServer(newMux())
	defer srv.Close()
	post := func(token string) string {
		vals := url.Values{"name": {"Alex"}, "email": {"alex@example.com"}, "message": {"Hi"}}
		if token != "" {
			vals.Set("cf-turnstile-response", token)
		}
		req, _ := http.NewRequest("POST", srv.URL+"/contact", strings.NewReader(vals.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return string(body)
	}

	if body := post(""); !strings.Contains(body, "verification check") || !strings.Contains(body, `data-sitekey="site-key-123"`) {
		t.Fatalf("missing token: want verification error and widget, got %q", body)
	}
	if body := post("bad-token"); !strings.Contains(body, "verification check") {
		t.Fatalf("bad token: want verification error, got %q", body)
	}
	contactLimit.Lock()
	used := len(contactLimit.all)
	contactLimit.Unlock()
	if used != 0 {
		t.Fatalf("failed checks used %d of the daily cap, want 0", used)
	}
	if body := post("good-token"); !strings.Contains(body, "Message sent") {
		t.Fatalf("good token: want sent, got %q", body)
	}
	if gotSecret != "secret-456" || gotToken != "good-token" {
		t.Fatalf("siteverify got secret %q token %q", gotSecret, gotToken)
	}

	verifyStatus.Store(http.StatusInternalServerError) // Cloudflare 5xx with JSON body: fail closed with server error
	if body := post("good-token"); !strings.Contains(body, "Could not verify") {
		t.Fatalf("siteverify 500: want fail-closed error, got %q", body)
	}
	verifyStatus.Store(http.StatusOK)

	verify.Close() // Cloudflare unreachable: fail closed
	if body := post("good-token"); !strings.Contains(body, "Could not verify") {
		t.Fatalf("siteverify down: want fail-closed error, got %q", body)
	}

	t.Setenv("TURNSTILE_SECRET_KEY", "") // only one key set: Turnstile off
	if body := post(""); !strings.Contains(body, "Message sent") || strings.Contains(body, "cf-turnstile") {
		t.Fatalf("turnstile off: want sent without widget, got %q", body)
	}
}

func TestWebpDimensions(t *testing.T) {
	vp8 := make([]byte, 30)
	copy(vp8[0:4], "RIFF")
	copy(vp8[8:12], "WEBP")
	copy(vp8[12:16], "VP8 ")
	vp8[23], vp8[24], vp8[25] = 0x9d, 0x01, 0x2a
	vp8[26], vp8[27] = 0x20, 0x03 // 800
	vp8[28], vp8[29] = 0xc2, 0x01 // 450

	vp8l := make([]byte, 30)
	copy(vp8l[0:4], "RIFF")
	copy(vp8l[8:12], "WEBP")
	copy(vp8l[12:16], "VP8L")
	vp8l[20] = 0x2f
	bits := uint32(800-1) | (uint32(600-1) << 14)
	vp8l[21], vp8l[22], vp8l[23], vp8l[24] = byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24)

	vp8x := make([]byte, 30)
	copy(vp8x[0:4], "RIFF")
	copy(vp8x[8:12], "WEBP")
	copy(vp8x[12:16], "VP8X")
	vp8x[24], vp8x[25], vp8x[26] = 0x1f, 0x03, 0x00 // 799+1 = 800
	vp8x[27], vp8x[28], vp8x[29] = 0x57, 0x02, 0x00 // 599+1 = 600

	badVP8 := append([]byte(nil), vp8...)
	badVP8[23] = 0x00

	badVP8L := append([]byte(nil), vp8l...)
	badVP8L[20] = 0x00

	unknownChunk := append([]byte(nil), vp8...)
	copy(unknownChunk[12:16], "ANIM")

	cases := []struct {
		name         string
		raw          []byte
		wantW, wantH int
	}{
		{"VP8", vp8, 800, 450},
		{"VP8L", vp8l, 800, 600},
		{"VP8X", vp8x, 800, 600},
		{"short", make([]byte, 29), 0, 0},
		{"not-riff", []byte("PNG                         30"), 0, 0},
		{"bad-vp8-sig", badVP8, 0, 0},
		{"bad-vp8l-sig", badVP8L, 0, 0},
		{"unknown-chunk", unknownChunk, 0, 0},
	}
	for _, tc := range cases {
		w, h := webpDimensions(tc.raw)
		if w != tc.wantW || h != tc.wantH {
			t.Errorf("%s: got (%d, %d), want (%d, %d)", tc.name, w, h, tc.wantW, tc.wantH)
		}
	}
}

func TestAcceptsEncoding(t *testing.T) {
	cases := []struct {
		hdr, target string
		want        bool
	}{
		{"br, gzip", "br", true},
		{"gzip;q=1.0, br;q=0", "br", false},
		{"BR; Q=0.5", "br", true},
		{"br;q=0.000", "br", false},
		{"", "br", false},
		{"identity", "gzip", false},
		{"br;q=invalid", "br", true},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", "/", nil)
		if tc.hdr != "" {
			req.Header.Set("Accept-Encoding", tc.hdr)
		}
		if got := acceptsEncoding(req, tc.target); got != tc.want {
			t.Errorf("acceptsEncoding(%q, %q) = %v, want %v", tc.hdr, tc.target, got, tc.want)
		}
	}
}

func TestServiceWorkerHashIncludesContent(t *testing.T) {
	staticFS := fstest.MapFS{"sw.js": {Data: []byte(`const CACHE = "portfolio-__BUILD_HASH__";`)}}
	tmplFS := fstest.MapFS{"index.html": {Data: []byte(`<h1>hi</h1>`)}}
	contentA := fstest.MapFS{"projects.json": {Data: []byte(`[{"title":"A"}]`)}}
	contentB := fstest.MapFS{"projects.json": {Data: []byte(`[{"title":"B"}]`)}}

	storeA := newStaticStore(staticFS, tmplFS, contentA)
	storeB := newStaticStore(staticFS, tmplFS, contentB)
	if bytes.Equal(storeA.sw.raw, storeB.sw.raw) {
		t.Fatalf("expected sw.js build hash to change when content changes, both produced %q", string(storeA.sw.raw))
	}
}

func TestPostNav(t *testing.T) {
	old := site
	defer func() { site = old }()
	site.Posts = []Post{{Slug: "new", Title: "New"}, {Slug: "mid", Title: "Mid"}, {Slug: "old", Title: "Old"}}
	same := func(p string) string { return p }
	tmpl := template.Must(template.New("").Funcs(templateFuncs(same, same)).ParseFS(files, "templates/*.html"))
	pages := newPageCache(tmpl, "").build()
	for slug, want := range map[string][2]string{"new": {"mid", ""}, "mid": {"old", "new"}, "old": {"", "mid"}} {
		html := string(pages["/blog/"+slug].normal.raw)
		for i, rel := range []string{"prev", "next"} {
			link := `" rel="` + rel + `"`
			if want[i] == "" && strings.Contains(html, link) {
				t.Errorf("%s: unexpected %s link", slug, rel)
			}
			if want[i] != "" && !strings.Contains(html, `href="/blog/`+want[i]+link) {
				t.Errorf("%s: %s should link to %s", slug, rel, want[i])
			}
		}
	}
}

func TestProjectsNewestFirst(t *testing.T) {
	s := Site{Projects: []Project{{Title: "a", Dates: "Dec 2026"}, {Title: "b", Dates: "Mar 2024"}, {Title: "undated"}, {Title: "c", Dates: "Dec 2026"}, {Title: "d", Dates: "Jul 2025"}}}
	var got []string
	for _, p := range s.Newest() {
		got = append(got, p.Title)
	}
	if want := "a c d b undated"; strings.Join(got, " ") != want {
		t.Errorf("Newest() = %v, want %s", got, want)
	}
	if s.Projects[1].Title != "b" {
		t.Error("Newest() must not reorder Projects")
	}
}
