package main

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	hitsPerMinute = 600   // per address (per /64 for IPv6); faster than anyone clicks by hand
	hitsPerDay    = 20000 // per address
	hitsMaxIPs    = 50000 // addresses tracked per day, so the limiter cannot grow without bound
	hitsSaveEvery = 2 * time.Second
)

// hitCounter is the all-visitors count of mascot hits. The total lives in one small file;
// addresses are only kept in memory, for the rate limit.
type hitCounter struct {
	mu           sync.Mutex
	total        uint64
	minute, day  int64
	byMin, byDay map[string]int
	saveMu       sync.Mutex // one save at a time; also guards file and saved
	file         string     // empty means memory only
	saved        uint64
}

var mascotHits hitCounter

// load reads the total and starts saving to file. A file that exists but cannot be read is left alone.
func (h *hitCounter) load(file string) error {
	var n uint64
	raw, err := os.ReadFile(file)
	if err == nil {
		n, err = strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	h.mu.Lock()
	h.total = n
	h.mu.Unlock()
	h.saveMu.Lock()
	h.file, h.saved = file, n
	h.saveMu.Unlock()
	return nil
}

// save writes the total if it changed, through a temp file so a crash never leaves half a number.
func (h *hitCounter) save() error {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	n := h.count()
	if h.file == "" || n == h.saved {
		return nil
	}
	tmp := h.file + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = f.WriteString(strconv.FormatUint(n, 10))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp, h.file); err != nil {
		return err
	}
	h.saved = n
	return nil
}

func (h *hitCounter) saveLoop() {
	for range time.Tick(hitsSaveEvery) {
		if err := h.save(); err != nil {
			log.Print("save mascot hits: ", err)
		}
	}
}

func (h *hitCounter) count() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.total
}

// add counts one hit, unless ip is over a limit, and returns the total.
func (h *hitCounter) add(ip string, now time.Time) uint64 {
	key := ipKey(ip)
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := now.Unix() / 60; h.byMin == nil || m != h.minute {
		h.minute, h.byMin = m, make(map[string]int)
	}
	if d := now.Unix() / 86400; h.byDay == nil || d != h.day {
		h.day, h.byDay = d, make(map[string]int)
	}
	today := h.byDay[key]
	if h.byMin[key] >= hitsPerMinute || today >= hitsPerDay || (today == 0 && len(h.byDay) >= hitsMaxIPs) {
		return h.total
	}
	h.byMin[key]++
	h.byDay[key]++
	h.total++
	return h.total
}

func writeHits(w http.ResponseWriter, n uint64) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(strconv.AppendUint(nil, n, 10))
}
