package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"time"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
)

// Everything shown on the site is loaded from content/ (JSON + Markdown posts).

type Project struct {
	Title   string   `json:"title"`
	Dates   string   `json:"dates"`
	Summary string   `json:"summary"`
	Tech    []string `json:"tech"`
	Image   string   `json:"image,omitempty"`
	URL     string   `json:"url,omitempty"`
	ImgW    int      `json:"-"`
	ImgH    int      `json:"-"`
}

// Post is one blog post loaded from content/posts/<Slug>.md.
type Post struct {
	Slug     string
	Title    string
	Date     string
	Summary  string
	Image    string
	ImgW     int
	ImgH     int
	Body     template.HTML `json:"-"`
	sortTime time.Time
}

type Site struct {
	Name        string    `json:"name"`
	Role        string    `json:"role"`
	URL         string    `json:"url"`         // canonical origin, no trailing slash
	Description string    `json:"description"` // meta description, kept under ~155 chars
	Tagline     string    `json:"tagline"`
	Bio         string    `json:"bio"`
	Email       string    `json:"email"`
	GitHub      string    `json:"github"`
	LinkedIn    string    `json:"linkedin"`
	Twitter     string    `json:"twitter"`
	GitHubUser  string    `json:"githubUser"`
	Projects    []Project `json:"-"`
	Posts       []Post    `json:"-"`
}

// Newest returns every project in one run, newest first. Projects itself keeps the ones with screenshots first.
func (s Site) Newest() []Project {
	when := func(p Project) time.Time {
		t, _ := time.Parse("Jan 2006", p.Dates) // no date sorts last
		return t
	}
	all := slices.Clone(s.Projects)
	slices.SortStableFunc(all, func(a, b Project) int { return when(b).Compare(when(a)) })
	return all
}

var (
	markdownRenderer = goldmark.New(goldmark.WithExtensions(
		extension.GFM,
		// Class names only; the colors are in style.css (.chroma).
		highlighting.NewHighlighting(highlighting.WithFormatOptions(chromahtml.WithClasses(true))),
	))
	site = mustLoadSite(files)
)

func mustLoadSite(fsys fs.FS) Site {
	s, err := loadSite(fsys)
	if err != nil {
		panic(err)
	}
	return s
}

func loadSite(fsys fs.FS) (Site, error) {
	var s Site
	if err := decodeJSONFile(fsys, "content/site.json", &s); err != nil {
		return Site{}, err
	}
	s.URL = strings.TrimSuffix(s.URL, "/")
	if err := decodeJSONFile(fsys, "content/projects.json", &s.Projects); err != nil {
		return Site{}, err
	}

	entries, err := fs.ReadDir(fsys, "content/posts")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Site{}, fmt.Errorf("read content/posts: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		slug := strings.TrimSuffix(entry.Name(), ".md")
		raw, err := fs.ReadFile(fsys, "content/posts/"+entry.Name())
		if err != nil {
			return Site{}, fmt.Errorf("read post %s: %w", entry.Name(), err)
		}
		p, err := parsePost(slug, raw)
		if err != nil {
			return Site{}, err
		}
		s.Posts = append(s.Posts, p)
	}
	sort.Slice(s.Posts, func(i, j int) bool {
		if !s.Posts[i].sortTime.Equal(s.Posts[j].sortTime) {
			return s.Posts[i].sortTime.After(s.Posts[j].sortTime)
		}
		return s.Posts[i].Slug < s.Posts[j].Slug
	})
	for i := range s.Projects {
		s.Projects[i].ImgW, s.Projects[i].ImgH = staticImageDimensions(fsys, s.Projects[i].Image)
	}
	for i := range s.Posts {
		if img := s.Posts[i].Image; strings.HasPrefix(img, "/static/") {
			if _, err := fs.Stat(fsys, strings.TrimPrefix(img, "/")); err != nil {
				return Site{}, fmt.Errorf("post %s: image: %w", s.Posts[i].Slug, err)
			}
		}
		s.Posts[i].ImgW, s.Posts[i].ImgH = staticImageDimensions(fsys, s.Posts[i].Image)
	}
	return s, nil
}

func staticImageDimensions(fsys fs.FS, imgPath string) (int, int) {
	if !strings.HasPrefix(imgPath, "/static/") {
		return 0, 0
	}
	raw, err := fs.ReadFile(fsys, strings.TrimPrefix(imgPath, "/"))
	if err != nil {
		return 0, 0
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil {
		return cfg.Width, cfg.Height
	}
	return webpDimensions(raw)
}

// webpDimensions reads canvas width and height from a RIFF WebP header without decoding pixels.
func webpDimensions(raw []byte) (int, int) {
	if len(raw) < 30 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WEBP" {
		return 0, 0
	}
	chunk := string(raw[12:16])
	switch chunk {
	case "VP8X":
		w := 1 + int(raw[24]) + int(raw[25])<<8 + int(raw[26])<<16
		h := 1 + int(raw[27]) + int(raw[28])<<8 + int(raw[29])<<16
		return w, h
	case "VP8 ":
		if raw[23] != 0x9d || raw[24] != 0x01 || raw[25] != 0x2a {
			return 0, 0
		}
		w := int(binary.LittleEndian.Uint16(raw[26:28])) & 0x3fff
		h := int(binary.LittleEndian.Uint16(raw[28:30])) & 0x3fff
		return w, h
	case "VP8L":
		if raw[20] != 0x2f {
			return 0, 0
		}
		bits := binary.LittleEndian.Uint32(raw[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h
	}
	return 0, 0
}

func decodeJSONFile(fsys fs.FS, path string, dst any) error {
	raw, err := fs.ReadFile(fsys, path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

func parsePost(slug string, raw []byte) (Post, error) {
	text := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return Post{}, fmt.Errorf("post %s: missing frontmatter delimiter", slug)
	}
	rest := text[len("---\n"):]
	var fm, body string
	switch {
	case strings.HasPrefix(rest, "---\n"):
		body = rest[len("---\n"):]
	case rest == "---":
	case strings.Contains(rest, "\n---\n"):
		idx := strings.Index(rest, "\n---\n")
		fm = rest[:idx]
		body = rest[idx+len("\n---\n"):]
	case strings.HasSuffix(rest, "\n---"):
		fm = rest[:len(rest)-len("\n---")]
	default:
		return Post{}, fmt.Errorf("post %s: unclosed frontmatter", slug)
	}

	p := Post{Slug: slug}
	for _, line := range strings.Split(fm, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return Post{}, fmt.Errorf("post %s: malformed frontmatter line %q", slug, line)
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		switch k {
		case "title":
			p.Title = v
		case "date":
			p.Date = v
		case "summary":
			p.Summary = v
		case "image":
			p.Image = v
		}
	}
	if p.Title == "" {
		return Post{}, fmt.Errorf("post %s: missing title", slug)
	}
	if p.Date != "" {
		switch {
		case parsePostDate("2006-01-02", p.Date, &p.sortTime):
			p.Date = p.sortTime.Format("Jan 2, 2006")
		case parsePostDate("Jan 2006", p.Date, &p.sortTime):
		case parsePostDate("2006", p.Date, &p.sortTime):
		default:
			return Post{}, fmt.Errorf("post %s: unknown date %q, use 2026-12-21, Dec 2026 or 2026", slug, p.Date)
		}
	}

	var buf bytes.Buffer
	if err := markdownRenderer.Convert([]byte(body), &buf); err != nil {
		return Post{}, fmt.Errorf("post %s: render markdown: %w", slug, err)
	}
	p.Body = template.HTML(buf.String())
	return p, nil
}

func parsePostDate(layout, val string, dst *time.Time) bool {
	t, err := time.Parse(layout, val)
	if err != nil {
		return false
	}
	*dst = t
	return true
}
