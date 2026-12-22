package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Commit struct {
	Repo, Message, URL string
	Date               time.Time
}

type ContribDay struct {
	Date, Label string
	Level       int // 0..4, or -1 for leading weekday pad
}

type ContribMonth struct {
	Name string
	Col  int // 1-indexed CSS grid column
}

type Heatmap struct {
	Total  string
	Weeks  int
	Months []ContribMonth
	Days   []ContribDay
}

var (
	githubAPI      = "https://api.github.com" // tests point this at a fake server
	githubWeb      = "https://github.com"     // tests point this at a fake server
	errRateLimited = errors.New("github rate limited")
)

// swrCache keeps the last good GitHub answer for ttl and backs off briefly on errors. Once stale it is
// refreshed in the background while the old value is served (SWR); it blocks only when it has nothing to serve.
type swrCache[T any] struct {
	sync.Mutex
	nextFetch time.Time
	val       T
	done      chan struct{}

	name  string
	ttl   time.Duration
	fetch func(context.Context, string) (T, error)
	empty func(T) bool
}

var commitCache = &swrCache[[]Commit]{
	name: "github commits", ttl: 15 * time.Minute, fetch: fetchCommits,
	empty: func(l []Commit) bool { return len(l) == 0 },
}

var heatmapCache = &swrCache[Heatmap]{
	name: "github contributions", ttl: time.Hour, fetch: fetchHeatmap,
	empty: func(h Heatmap) bool { return len(h.Days) == 0 },
}

func (c *swrCache[T]) get(ctx context.Context, user string) T {
	c.Lock()
	stale, done := c.val, c.done
	if !time.Now().After(c.nextFetch) || (done != nil && !c.empty(stale)) {
		c.Unlock()
		return stale
	}
	if done != nil { // cold cache, a refresh is already running: wait for it
		c.Unlock()
		select {
		case <-done:
			c.Lock()
			defer c.Unlock()
			return c.val
		case <-ctx.Done():
			var zero T
			return zero
		}
	}
	done = make(chan struct{})
	c.done = done
	c.Unlock()

	refresh := func() T {
		fetchCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		v, err := c.fetch(fetchCtx, user)

		c.Lock()
		defer c.Unlock()
		if err == nil {
			c.val = v
			c.nextFetch = time.Now().Add(c.ttl)
		} else {
			log.Printf("%s: %v", c.name, err)
			c.nextFetch = time.Now().Add(30 * time.Second)
		}
		c.done = nil
		close(done)
		return c.val
	}

	if !c.empty(stale) {
		go refresh()
		return stale
	}
	return refresh()
}

// warmGitHubCaches populates commit and contribution caches in the background on server startup.
func warmGitHubCaches(user string) {
	if user == "" {
		return
	}
	go commitCache.get(context.Background(), user)
	go heatmapCache.get(context.Background(), user)
}

var githubClient = &http.Client{Timeout: 8 * time.Second}

func newGitHubAPIRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "portfolio") // GitHub rejects requests without one
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	return req, nil
}

func fetchCommits(ctx context.Context, user string) ([]Commit, error) {
	req, err := newGitHubAPIRequest(ctx, githubAPI+"/search/commits?sort=author-date&order=desc&per_page=5&q="+url.QueryEscape("author:"+user+" is:public")) // a token that can read private repos must not leak them
	if err != nil {
		return nil, err
	}
	res, err := githubClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests {
		res.Body.Close()
		return fetchCommitsFromEvents(ctx, user)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %s", res.Status)
	}
	var body struct {
		Items []struct {
			HTMLURL string `json:"html_url"`
			Commit  struct {
				Message string
				Author  struct{ Date time.Time }
			}
			Repository struct {
				FullName string `json:"full_name"`
			}
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	list := make([]Commit, 0, len(body.Items))
	for _, it := range body.Items {
		msg, _, _ := strings.Cut(it.Commit.Message, "\n") // subject line only
		list = append(list, Commit{Repo: it.Repository.FullName, Message: msg, URL: it.HTMLURL, Date: it.Commit.Author.Date})
	}
	return list, nil
}

func fetchCommitsFromEvents(ctx context.Context, user string) ([]Commit, error) {
	req, err := newGitHubAPIRequest(ctx, githubAPI+"/users/"+url.PathEscape(user)+"/events/public?per_page=30")
	if err != nil {
		return nil, err
	}
	res, err := githubClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests {
		return nil, errRateLimited
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("events status %s", res.Status)
	}
	var events []struct {
		Type string `json:"type"`
		Repo struct {
			Name string `json:"name"`
		} `json:"repo"`
		Payload struct {
			Head string `json:"head"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(res.Body).Decode(&events); err != nil {
		return nil, err
	}
	var list []Commit
	seen := make(map[string]bool)
	for _, ev := range events {
		if ev.Type != "PushEvent" || ev.Repo.Name == "" || ev.Payload.Head == "" || seen[ev.Payload.Head] {
			continue
		}
		seen[ev.Payload.Head] = true
		c, err := fetchRepoCommit(ctx, ev.Repo.Name, ev.Payload.Head)
		if err != nil {
			if errors.Is(err, errRateLimited) || ctx.Err() != nil {
				break
			}
			continue
		}
		list = append(list, c)
		if len(list) == 5 {
			break
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("no public push commits found")
	}
	return list, nil
}

func fetchRepoCommit(ctx context.Context, repo, sha string) (Commit, error) {
	req, err := newGitHubAPIRequest(ctx, githubAPI+"/repos/"+repo+"/commits/"+url.PathEscape(sha))
	if err != nil {
		return Commit{}, err
	}
	res, err := githubClient.Do(req)
	if err != nil {
		return Commit{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests {
		return Commit{}, errRateLimited
	}
	if res.StatusCode != http.StatusOK {
		return Commit{}, fmt.Errorf("commit status %s", res.Status)
	}
	var body struct {
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message string
			Author  struct{ Date time.Time }
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return Commit{}, err
	}
	msg, _, _ := strings.Cut(body.Commit.Message, "\n")
	return Commit{Repo: repo, Message: msg, URL: body.HTMLURL, Date: body.Commit.Author.Date}, nil
}

var (
	reTip   = regexp.MustCompile(`(?s)<tool-tip[^>]*\bfor="([^"]+)"[^>]*>([^<]*)</tool-tip>`)
	reTD    = regexp.MustCompile(`<td\b[^>]*>`)
	reDate  = regexp.MustCompile(`\bdata-date="(\d{4}-\d{2}-\d{2})"`)
	reLevel = regexp.MustCompile(`\bdata-level="([0-4])"`)
	reID    = regexp.MustCompile(`\bid="([^"]+)"`)
	reTotal = regexp.MustCompile(`([\d,]+)\s+contributions?\s+in\s+the\s+last\s+year`)
)

func fetchHeatmap(ctx context.Context, user string) (Heatmap, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", githubWeb+"/users/"+url.PathEscape(user)+"/contributions", nil)
	if err != nil {
		return Heatmap{}, err
	}
	req.Header.Set("User-Agent", "portfolio")
	res, err := githubClient.Do(req)
	if err != nil {
		return Heatmap{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Heatmap{}, fmt.Errorf("status %s", res.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return Heatmap{}, err
	}
	page := string(raw)

	tips := make(map[string]string)
	for _, m := range reTip.FindAllStringSubmatch(page, -1) {
		tips[m[1]] = html.UnescapeString(strings.TrimSpace(m[2]))
	}

	var days []ContribDay
	for _, tag := range reTD.FindAllString(page, -1) {
		dm := reDate.FindStringSubmatch(tag)
		if dm == nil {
			continue
		}
		lvl := 0
		if lm := reLevel.FindStringSubmatch(tag); lm != nil {
			lvl, _ = strconv.Atoi(lm[1])
		}
		label := dm[1]
		if im := reID.FindStringSubmatch(tag); im != nil {
			if t := tips[im[1]]; t != "" {
				label = t
			}
		}
		days = append(days, ContribDay{Date: dm[1], Label: label, Level: lvl})
	}
	if len(days) == 0 {
		return Heatmap{}, fmt.Errorf("no contribution cells found")
	}

	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })

	if first, err := time.Parse("2006-01-02", days[0].Date); err == nil && first.Weekday() > 0 {
		pads := make([]ContribDay, int(first.Weekday()))
		for i := range pads {
			pads[i] = ContribDay{Level: -1}
		}
		days = append(pads, days...)
	}

	weeks := (len(days) + 6) / 7
	var months []ContribMonth
	var lastMonth time.Month
	lastCol := -99
	for w := 0; w < weeks; w++ {
		for d := 0; d < 7; d++ {
			idx := w*7 + d
			if idx >= len(days) || days[idx].Level < 0 {
				continue
			}
			t, err := time.Parse("2006-01-02", days[idx].Date)
			if err != nil {
				break
			}
			if t.Month() != lastMonth {
				lastMonth = t.Month()
				if (len(months) == 0 || w-lastCol >= 3) && w < weeks-2 {
					months = append(months, ContribMonth{Name: t.Format("Jan"), Col: w + 1})
					lastCol = w
				}
			}
			break
		}
	}

	var total string
	if m := reTotal.FindStringSubmatch(page); m != nil {
		total = strings.Join(strings.Fields(m[0]), " ")
	}
	return Heatmap{Total: total, Weeks: weeks, Months: months, Days: days}, nil
}
