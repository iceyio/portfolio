package main

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

//go:embed templates static content
var files embed.FS

// page is what every full-page template gets: the site content plus per-page fields.
type page struct {
	Site
	Title    string // empty on the home page
	Path     string // canonical path, e.g. "/projects"; empty on the 404 page
	Desc     string // meta and og description
	LD       any    // schema.org JSON-LD, nil when the page has none
	NotFound bool
	Post     Post
	Body     template.HTML // post body rendered from content/posts/*.md
	Prev     *Post         // next older post, nil on the first one
	Next     *Post         // next newer post, nil on the latest one
	Contact  ContactForm
	Lite     bool
	RigCSS   template.CSS
}

type projectCard struct {
	Project
	Lite  bool
	Eager bool
	Sizes string // img sizes value: how wide the screenshot shows
}

func loadRigCSS(fsys fs.FS) template.CSS {
	raw, err := fs.ReadFile(fsys, "static/mascot/rig.css")
	if err != nil {
		log.Fatal(err)
	}
	return template.CSS(strings.TrimSpace(string(raw)))
}

func templateFuncs(asset, thumb func(string) string) template.FuncMap {
	return template.FuncMap{
		"year":      func() int { return time.Now().Year() },
		"asset":     asset,
		"thumb":     thumb,
		"abs":       absURL,
		"xhandle":   xHandle,
		"turnstile": turnstileSiteKey,
		"join":      strings.Join,
		"card": func(p Project, lite, eager bool, sizes string) projectCard {
			return projectCard{Project: p, Lite: lite, Eager: eager, Sizes: sizes}
		},
	}
}

func newMux() http.Handler {
	static, err := fs.Sub(files, "static")
	if err != nil {
		log.Fatal(err)
	}
	templates, err := fs.Sub(files, "templates")
	if err != nil {
		log.Fatal(err)
	}
	content, err := fs.Sub(files, "content")
	if err != nil {
		log.Fatal(err)
	}
	store := newStaticStore(static, templates, content)
	rigCSS := loadRigCSS(files)

	tmpl := template.Must(template.New("").Funcs(templateFuncs(store.assetURL, store.thumbURL)).ParseFS(files, "templates/*.html"))
	pages := newPageCache(tmpl, rigCSS)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", pages.serveNotFound)
	mux.HandleFunc("GET /favicon.ico", store.serveRootFile("favicon.ico"))
	mux.HandleFunc("GET /robots.txt", serveBlob(makeBlob(buildRobots(), "text/plain; charset=utf-8", true)))
	mux.HandleFunc("GET /sitemap.xml", serveBlob(makeBlob(buildSitemap(), "application/xml; charset=utf-8", true)))
	mux.HandleFunc("GET /feed.xml", serveBlob(makeBlob(buildFeed(), "application/rss+xml; charset=utf-8", true)))
	mux.HandleFunc("GET /site.webmanifest", serveBlob(makeBlob(buildManifest(store.assetURL), "application/manifest+json", true)))
	mux.HandleFunc("GET /llms.txt", serveBlob(makeBlob(buildLLMs(), "text/plain; charset=utf-8", true)))
	mux.HandleFunc("GET /sw.js", store.serveSW)
	mux.HandleFunc("GET /static/", store.serveStatic)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		pages.serve(w, r, "/")
	})
	mux.HandleFunc("GET /projects", func(w http.ResponseWriter, r *http.Request) {
		pages.serve(w, r, "/projects")
	})
	// The tech stack page is gone; each project lists its own. Old links land on the projects.
	mux.Handle("GET /skills", http.RedirectHandler("/projects", http.StatusMovedPermanently))
	mux.HandleFunc("GET /blog", func(w http.ResponseWriter, r *http.Request) {
		pages.serve(w, r, "/blog")
	})
	mux.HandleFunc("GET /blog/{slug}", func(w http.ResponseWriter, r *http.Request) {
		if !pages.serve(w, r, "/blog/"+r.PathValue("slug")) {
			pages.serveNotFound(w, r)
		}
	})
	// htmx loads this fragment when scrolled near, so a slow GitHub never delays the page.
	mux.HandleFunc("GET /commits", func(w http.ResponseWriter, r *http.Request) {
		var list []Commit
		if site.GitHubUser != "" {
			list = commitCache.get(r.Context(), site.GitHubUser)
		}
		renderCompressed(w, r, tmpl, "commits", list, fragmentCacheControl(len(list) == 0))
	})
	mux.HandleFunc("GET /contributions", func(w http.ResponseWriter, r *http.Request) {
		var hm Heatmap
		if site.GitHubUser != "" {
			hm = heatmapCache.get(r.Context(), site.GitHubUser)
		}
		renderCompressed(w, r, tmpl, "heatmap", hm, fragmentCacheControl(len(hm.Days) == 0))
	})
	mux.HandleFunc("GET /contact", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "HX-Request")
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("HX-Request") != "true" {
			http.Redirect(w, r, "/#contact", http.StatusSeeOther)
			return
		}
		renderCompressed(w, r, tmpl, "contact-form", ContactForm{}, "no-store")
	})
	mux.HandleFunc("POST /contact", handleContact(tmpl, rigCSS))
	mux.HandleFunc("GET /hits", func(w http.ResponseWriter, r *http.Request) {
		writeHits(w, mascotHits.count())
	})
	// Same-origin only, so another site cannot use its visitors to inflate the count.
	mux.Handle("POST /hits", http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeHits(w, mascotHits.add(clientIP(r), time.Now()))
	})))
	return mux
}

// fragmentCacheControl keeps an empty GitHub fragment (usually a failed fetch) out of every cache,
// so the next load tries again instead of showing "nothing" for minutes.
func fragmentCacheControl(empty bool) string {
	if empty {
		return "no-store"
	}
	return "public, max-age=300, stale-while-revalidate=3600"
}

func main() {
	addr := ":" + os.Getenv("PORT")
	if addr == ":" {
		addr = ":8080"
	}
	hasKey := strings.TrimSpace(os.Getenv("BREVO_API_KEY")) != ""
	if !hasKey && !isContactDev() {
		log.Print("warning: BREVO_API_KEY is not set; contact form submissions will fail unless CONTACT_DEV=1")
	}
	if hasKey && strings.TrimSpace(os.Getenv("CONTACT_FROM")) == "" {
		// The fallback sender is site.Email; mail sent through Brevo from a domain you don't control fails DMARC.
		log.Print("warning: CONTACT_FROM is not set; contact mail is sent as " + site.Email + " and will likely land in spam. Set it to an address on a domain verified in Brevo")
	}
	if (strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")) == "") != (strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")) == "") {
		log.Print("warning: only one of TURNSTILE_SITE_KEY and TURNSTILE_SECRET_KEY is set; Turnstile stays off until both are")
	}
	if file := strings.TrimSpace(os.Getenv("HITS_FILE")); file == "" {
		log.Print("warning: HITS_FILE is not set; the mascot hit count resets on restart")
	} else if err := mascotHits.load(file); err != nil {
		log.Print("warning: mascot hit count will not be saved: ", err)
	} else {
		go mascotHits.saveLoop()
	}
	warmGitHubCaches(site.GitHubUser)
	srv := &http.Server{
		Addr:              addr,
		Handler:           newMux(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("listening on %s", addr)
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	<-stop.Done()
	// Finish open requests, then save the last hits. Must fit in deploy.sh's docker stop timeout.
	ctx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelShutdown()
	srv.Shutdown(ctx)
	if err := mascotHits.save(); err != nil {
		log.Print("save mascot hits: ", err)
	}
}
