package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/evanw/esbuild/pkg/api"
)

type compressedBlob struct {
	raw          []byte
	gz           []byte
	br           []byte
	etag         string
	contentType  string
	compressible bool
}

type staticEntry struct {
	blob compressedBlob
	hash string
}

type staticStore struct {
	entries map[string]staticEntry // key: relative path under static/, e.g. "style.css"
	sw      compressedBlob         // compiled sw.ts with __BUILD_HASH__ filled in; raw is nil when there is no sw.ts
}

var cssURLRe = regexp.MustCompile(`url\((/static/[^)?\s"']+)\)`)

var contentTypeByExt = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "application/javascript; charset=utf-8",
	".avif":  "image/avif",
	".webp":  "image/webp",
	".woff2": "font/woff2",
	".svg":   "image/svg+xml",
	".json":  "application/json; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
}

func isCompressibleExt(ext string) bool {
	switch ext {
	case ".css", ".js", ".svg", ".json", ".html", ".txt":
		return true
	default:
		return false
	}
}

func shortHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:4])
}

func makeBlob(raw []byte, contentType string, compressible bool) compressedBlob {
	b := compressedBlob{
		raw:          raw,
		etag:         `"` + shortHash(raw) + `"`,
		contentType:  contentType,
		compressible: compressible,
	}
	if !compressible || len(raw) < 64 {
		return b
	}
	var gzBuf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if err == nil {
		if _, err := gw.Write(raw); err == nil && gw.Close() == nil && gzBuf.Len() < len(raw) {
			b.gz = gzBuf.Bytes()
		}
	}
	var brBuf bytes.Buffer
	bw := brotli.NewWriterLevel(&brBuf, brotli.DefaultCompression)
	if _, err := bw.Write(raw); err == nil && bw.Close() == nil && brBuf.Len() < len(raw) {
		b.br = brBuf.Bytes()
	}
	return b
}

// compileTS turns a script into minified JS. It strips types without checking them; tsc does that in CI.
func compileTS(name string, src []byte) []byte {
	res := api.Transform(string(src), api.TransformOptions{
		Loader:            api.LoaderTS,
		Sourcefile:        name,
		Charset:           api.CharsetUTF8,
		MinifyWhitespace:  true,
		MinifyIdentifiers: true,
		MinifySyntax:      true,
	})
	if len(res.Errors) > 0 {
		e := res.Errors[0]
		if e.Location != nil {
			log.Fatalf("compile static/%s:%d: %s", name, e.Location.Line, e.Text)
		}
		log.Fatalf("compile static/%s: %s", name, e.Text)
	}
	return res.Code
}

func newStaticStore(staticFS fs.FS, extraFS ...fs.FS) *staticStore {
	s := &staticStore{
		entries: make(map[string]staticEntry),
	}

	rawFiles := make(map[string][]byte)
	var cssFiles []string
	var swTemplate []byte

	err := fs.WalkDir(staticFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(staticFS, p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, ".ts") {
			raw = compileTS(p, raw)
			p = strings.TrimSuffix(p, ".ts") + ".js"
		}
		if p == "sw.js" {
			swTemplate = raw
			return nil
		}
		if strings.HasSuffix(p, ".css") {
			cssFiles = append(cssFiles, p)
			rawFiles[p] = raw
			return nil
		}
		ext := strings.ToLower(path.Ext(p))
		ct := contentTypeByExt[ext]
		if ct == "" {
			ct = mime.TypeByExtension(ext)
			if ct == "" {
				ct = "application/octet-stream"
			}
		}
		s.entries[p] = staticEntry{
			blob: makeBlob(raw, ct, isCompressibleExt(ext)),
			hash: shortHash(raw),
		}
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}

	// Second pass for CSS: fingerprint /static/... url() references so background images cache immutably.
	for _, p := range cssFiles {
		rewritten := cssURLRe.ReplaceAllStringFunc(string(rawFiles[p]), func(match string) string {
			sub := cssURLRe.FindStringSubmatch(match)
			if len(sub) != 2 {
				return match
			}
			return "url(" + s.assetURL(sub[1]) + ")"
		})
		raw := []byte(rewritten)
		s.entries[p] = staticEntry{
			blob: makeBlob(raw, "text/css; charset=utf-8", true),
			hash: shortHash(raw),
		}
	}

	keys := make([]string, 0, len(s.entries))
	for k := range s.entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte(s.entries[k].hash))
	}
	for _, efs := range extraFS {
		var extraPaths []string
		if err := fs.WalkDir(efs, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			extraPaths = append(extraPaths, p)
			return nil
		}); err != nil {
			log.Fatal(err)
		}
		sort.Strings(extraPaths)
		for _, p := range extraPaths {
			data, err := fs.ReadFile(efs, p)
			if err != nil {
				log.Fatal(err)
			}
			h.Write([]byte(p))
			h.Write(data)
		}
	}
	if len(swTemplate) > 0 {
		h.Write(swTemplate)
		buildHash := hex.EncodeToString(h.Sum(nil)[:6])
		s.sw = makeBlob(bytes.ReplaceAll(swTemplate, []byte("__BUILD_HASH__"), []byte(buildHash)), "application/javascript; charset=utf-8", true)
	}
	return s
}

func (s *staticStore) assetURL(p string) string {
	if !strings.HasPrefix(p, "/static/") {
		return p
	}
	rel := strings.TrimPrefix(p, "/static/")
	if e, ok := s.entries[rel]; ok {
		return p + "?v=" + e.hash
	}
	return p
}

func (s *staticStore) thumbURL(p string) string {
	if strings.HasPrefix(p, "/static/") && strings.HasSuffix(p, ".webp") {
		thumb := strings.TrimSuffix(p, ".webp") + "-400.webp"
		rel := strings.TrimPrefix(thumb, "/static/")
		if e, ok := s.entries[rel]; ok {
			return thumb + "?v=" + e.hash
		}
	}
	return s.assetURL(p)
}

func (s *staticStore) serveStatic(w http.ResponseWriter, r *http.Request) {
	rel := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/static/"))
	rel = strings.TrimPrefix(rel, "/")
	entry, ok := s.entries[rel]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if v := r.URL.Query().Get("v"); v == entry.hash {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if v != "" {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600, stale-while-revalidate=86400")
	}
	writeBlob(w, r, entry.blob)
}

func (s *staticStore) serveSW(w http.ResponseWriter, r *http.Request) {
	if s.sw.raw == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	writeBlob(w, r, s.sw)
}

func acceptsEncoding(r *http.Request, target string) bool {
	hdr := r.Header.Get("Accept-Encoding")
	if hdr == "" {
		return false
	}
	for _, part := range strings.Split(hdr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, params, hasParams := strings.Cut(part, ";")
		if strings.EqualFold(strings.TrimSpace(name), target) {
			if !hasParams {
				return true
			}
			for _, p := range strings.Split(params, ";") {
				k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
				if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
					q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
					if err == nil && q <= 0 {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

// writeBlob picks the best encoding the client accepts; http.ServeContent then handles
// If-None-Match (304), HEAD, Range and Content-Length.
func writeBlob(w http.ResponseWriter, r *http.Request, b compressedBlob) {
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(encodeBlob(w, r, b)))
}

// encodeBlob sets the blob's headers and returns the body in the encoding this client takes.
func encodeBlob(w http.ResponseWriter, r *http.Request, b compressedBlob) []byte {
	h := w.Header()
	h.Set("Content-Type", b.contentType)
	payload, enc := b.raw, ""
	if b.compressible {
		h.Add("Vary", "Accept-Encoding")
		if len(b.br) > 0 && acceptsEncoding(r, "br") {
			payload, enc = b.br, "br"
		} else if len(b.gz) > 0 && acceptsEncoding(r, "gzip") {
			payload, enc = b.gz, "gzip"
		}
	}
	etag := b.etag
	if enc != "" {
		etag = strings.TrimSuffix(b.etag, `"`) + "-" + enc + `"`
		// ServeContent omits Content-Length on encoded bodies; ours is exact. Byte ranges of it are not worth serving.
		h.Set("Content-Encoding", enc)
		h.Set("Content-Length", strconv.Itoa(len(payload)))
		r.Header.Del("Range")
	}
	h.Set("ETag", etag)
	return payload
}

func isSaveData(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("Save-Data")), "on")
}

type pageVariant struct {
	normal compressedBlob
	lite   compressedBlob
}

type pageCache struct {
	tmpl   *template.Template
	rigCSS template.CSS

	mu    sync.RWMutex
	year  int
	pages map[string]pageVariant
}

func newPageCache(tmpl *template.Template, rigCSS template.CSS) *pageCache {
	pc := &pageCache{tmpl: tmpl, rigCSS: rigCSS}
	pc.ensureYear(time.Now().Year())
	return pc
}

func (pc *pageCache) renderOne(tmplName string, data page) compressedBlob {
	var buf bytes.Buffer
	if err := pc.tmpl.ExecuteTemplate(&buf, tmplName, data); err != nil {
		log.Fatalf("pre-render %s: %v", tmplName, err)
	}
	return makeBlob(buf.Bytes(), "text/html; charset=utf-8", true)
}

// build pre-renders every page; ensureYear calls it again when the footer's year changes.
func (pc *pageCache) build() map[string]pageVariant {
	m := make(map[string]pageVariant, 4+len(site.Posts))
	add := func(route, tmplName string, base page) {
		if base.Path == "" && route != notFoundRoute {
			base.Path = route
		}
		if base.Desc == "" {
			base.Desc = pageDesc(route)
			if base.Post.Summary != "" {
				base.Desc = base.Post.Summary
			}
		}
		base.LD = jsonLD(route, base.Post)
		n := base
		n.Lite = false
		n.RigCSS = pc.rigCSS
		l := base
		l.Lite = true
		m[route] = pageVariant{
			normal: pc.renderOne(tmplName, n),
			lite:   pc.renderOne(tmplName, l),
		}
	}
	add("/", "index.html", page{Site: site})
	add("/projects", "projects.html", page{Site: site, Title: "Projects"})
	add("/blog", "blog.html", page{Site: site, Title: "Blog"})
	for i, p := range site.Posts { // newest first
		pg := page{Site: site, Title: p.Title, Post: p, Body: p.Body}
		if i+1 < len(site.Posts) {
			pg.Prev = &site.Posts[i+1]
		}
		if i > 0 {
			pg.Next = &site.Posts[i-1]
		}
		add("/blog/"+p.Slug, "post.html", pg)
	}
	add(notFoundRoute, "404.html", page{Site: site, Title: "Page not found", NotFound: true})
	return m
}

const notFoundRoute = "404" // not a path, so no request can reach it through serve

// serveNotFound redirects a known page with a stray trailing slash, else sends the pre-rendered 404 page.
func (pc *pageCache) serveNotFound(w http.ResponseWriter, r *http.Request) {
	pc.ensureYear(time.Now().Year())
	pc.mu.RLock()
	v := pc.pages[notFoundRoute]
	trimmed := strings.TrimSuffix(r.URL.Path, "/")
	_, known := pc.pages[trimmed]
	pc.mu.RUnlock()
	if known {
		u := url.URL{Path: trimmed, RawQuery: r.URL.RawQuery}
		http.Redirect(w, r, u.String(), http.StatusMovedPermanently)
		return
	}
	b := v.normal
	if isSaveData(r) {
		b = v.lite
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Add("Vary", "Save-Data")
	payload := encodeBlob(w, r, b)
	w.Header().Del("ETag")
	w.WriteHeader(http.StatusNotFound)
	if r.Method != http.MethodHead {
		w.Write(payload)
	}
}

func (pc *pageCache) ensureYear(yr int) {
	pc.mu.RLock()
	ok := pc.year == yr && pc.pages != nil
	pc.mu.RUnlock()
	if ok {
		return
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if pc.year != yr || pc.pages == nil {
		pc.pages = pc.build()
		pc.year = yr
	}
}

func (pc *pageCache) serve(w http.ResponseWriter, r *http.Request, route string) bool {
	pc.ensureYear(time.Now().Year())
	pc.mu.RLock()
	v, ok := pc.pages[route]
	pc.mu.RUnlock()
	if !ok {
		return false
	}
	w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
	w.Header().Add("Vary", "Save-Data")
	if isSaveData(r) {
		writeBlob(w, r, v.lite)
	} else {
		writeBlob(w, r, v.normal)
	}
	return true
}

var (
	brPool = sync.Pool{New: func() any { return brotli.NewWriterLevel(nil, 4) }}
	gzPool = sync.Pool{New: func() any { gw, _ := gzip.NewWriterLevel(nil, 5); return gw }}
)

type resettableWriter interface {
	io.WriteCloser
	Reset(io.Writer)
}

// compressPooled returns raw compressed with a pooled writer, or nil when that fails or does not shrink it.
func compressPooled(pool *sync.Pool, raw []byte) []byte {
	zw := pool.Get().(resettableWriter)
	defer func() {
		zw.Reset(nil) // drop the reference to out before pooling
		pool.Put(zw)
	}()
	var out bytes.Buffer
	zw.Reset(&out)
	if _, err := zw.Write(raw); err != nil || zw.Close() != nil || out.Len() >= len(raw) {
		return nil
	}
	return out.Bytes()
}

// renderCompressed executes a dynamic template fragment/page and serves it compressed, with an ETag.
func renderCompressed(w http.ResponseWriter, r *http.Request, t *template.Template, name string, data any, cacheControl string) {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		log.Print(err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	raw := buf.Bytes()
	b := compressedBlob{raw: raw, etag: `"` + shortHash(raw) + `"`, contentType: "text/html; charset=utf-8", compressible: true}
	if len(raw) >= 64 {
		// Only the one encoding this client will use is worth computing.
		if acceptsEncoding(r, "br") {
			b.br = compressPooled(&brPool, raw)
		} else if acceptsEncoding(r, "gzip") {
			b.gz = compressPooled(&gzPool, raw)
		}
	}
	writeBlob(w, r, b)
}
