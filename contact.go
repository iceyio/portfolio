package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var brevoAPI = "https://api.brevo.com/v3/smtp/email" // tests point this at a fake server
var brevoClient = &http.Client{Timeout: 8 * time.Second}

var turnstileAPI = "https://challenges.cloudflare.com/turnstile/v0/siteverify" // tests point this at a fake server
var turnstileClient = &http.Client{Timeout: 5 * time.Second}

// turnstileSiteKey is empty unless both keys are set; then the form shows the widget and the server requires a token.
func turnstileSiteKey() string {
	if strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")) == "" {
		return ""
	}
	return strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY"))
}

// verifyTurnstile fails closed: if Cloudflare cannot be reached, the message is not sent.
func verifyTurnstile(ctx context.Context, token string) (bool, error) {
	if turnstileSiteKey() == "" {
		return true, nil
	}
	if token == "" || len(token) > 2048 { // Cloudflare caps tokens at 2048 characters
		return false, nil
	}
	form := url.Values{"secret": {strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY"))}, "response": {token}}
	req, err := http.NewRequestWithContext(ctx, "POST", turnstileAPI, strings.NewReader(form.Encode()))
	if err != nil {
		return false, err
	}
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	res, err := turnstileClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return false, fmt.Errorf("turnstile status %s: %s", res.Status, strings.TrimSpace(string(body)))
	}
	var out struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&out); err != nil {
		return false, fmt.Errorf("turnstile status %s: %w", res.Status, err)
	}
	return out.Success, nil
}

type ContactForm struct {
	Name, Email, Message, Error string
	Sent                        bool
}

const (
	contactPerIP    = 5  // per address (per /64 for IPv6) in 10 minutes
	contactPerDay   = 50 // across all senders, so rotating addresses cannot drain the Brevo quota
	contactIPWindow = 10 * time.Minute
)

var contactLimit = struct {
	sync.Mutex
	hits      map[string][]time.Time
	all       []time.Time // every accepted send in the last 24h
	lastSweep time.Time
}{hits: make(map[string][]time.Time)}

func isContactDev() bool {
	v := strings.TrimSpace(os.Getenv("CONTACT_DEV"))
	return v == "1" || strings.EqualFold(v, "true")
}

func pruneContactHitsLocked(cutoff time.Time) {
	for ip, times := range contactLimit.hits {
		if kept := recentHits(times, cutoff); len(kept) == 0 {
			delete(contactLimit.hits, ip)
		} else {
			contactLimit.hits[ip] = kept
		}
	}
}

// recentHits drops the times at or before cutoff.
func recentHits(times []time.Time, cutoff time.Time) []time.Time {
	var kept []time.Time
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	return kept
}

// ipKey is what rate limits count by. One IPv6 user owns a whole /64, so it is the prefix, not the address.
func ipKey(ip string) string {
	if a, err := netip.ParseAddr(ip); err == nil && a.Is6() && !a.Is4In6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip
}

func allowContact(ip string) bool {
	key := ipKey(ip)
	now := time.Now()
	cutoff := now.Add(-contactIPWindow)
	contactLimit.Lock()
	defer contactLimit.Unlock()

	if len(contactLimit.hits) > 1024 || (len(contactLimit.hits) > 256 && now.Sub(contactLimit.lastSweep) > time.Minute) {
		pruneContactHitsLocked(cutoff)
		contactLimit.lastSweep = now
	}

	contactLimit.all = recentHits(contactLimit.all, now.Add(-24*time.Hour))
	kept := recentHits(contactLimit.hits[key], cutoff)
	if len(kept) >= contactPerIP || len(contactLimit.all) >= contactPerDay {
		return false
	}
	contactLimit.hits[key] = append(kept, now)
	contactLimit.all = append(contactLimit.all, now)
	return true
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err == nil && (addr.IsLoopback() || addr.IsPrivate()) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			var fallback string
			for i := len(parts) - 1; i >= 0; i-- {
				p, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
				if err != nil {
					continue
				}
				if fallback == "" {
					fallback = p.String()
				}
				if !p.IsLoopback() && !p.IsPrivate() {
					return p.String()
				}
			}
			if fallback != "" {
				return fallback
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if p, err := netip.ParseAddr(xri); err == nil {
				return p.String()
			}
		}
	}
	return host
}

func sendBrevo(ctx context.Context, name, email, message string) error {
	key := strings.TrimSpace(os.Getenv("BREVO_API_KEY"))
	if key == "" {
		if isContactDev() {
			log.Printf("contact (CONTACT_DEV): from=%q <%s> msg=%q", name, email, message)
			return nil
		}
		return errors.New("BREVO_API_KEY is not set")
	}

	from := strings.TrimSpace(os.Getenv("CONTACT_FROM"))
	if from == "" {
		from = site.Email
	}
	to := strings.TrimSpace(os.Getenv("CONTACT_TO"))
	if to == "" {
		to = site.Email
	}

	payload := struct {
		Sender      map[string]string   `json:"sender"`
		To          []map[string]string `json:"to"`
		ReplyTo     map[string]string   `json:"replyTo"`
		Subject     string              `json:"subject"`
		TextContent string              `json:"textContent"`
		HTMLContent string              `json:"htmlContent"`
	}{
		Sender:      map[string]string{"name": site.Name, "email": from},
		To:          []map[string]string{{"email": to, "name": site.Name}},
		ReplyTo:     map[string]string{"email": email, "name": name},
		Subject:     fmt.Sprintf("Portfolio contact from %s", name),
		TextContent: fmt.Sprintf("Name: %s\nEmail: %s\n\nMessage:\n%s\n", name, email, message),
		// Without htmlContent Brevo builds HTML from the text, and "<email>" there is eaten as an unknown tag.
		HTMLContent: fmt.Sprintf(`<p><b>Name:</b> %s<br><b>Email:</b> <a href="mailto:%s">%s</a></p><p><b>Message:</b></p><p style="white-space:pre-wrap">%s</p>`,
			template.HTMLEscapeString(name), template.HTMLEscapeString(email), template.HTMLEscapeString(email), template.HTMLEscapeString(message)),
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", brevoAPI, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("accept", "application/json")
	req.Header.Set("content-type", "application/json")
	req.Header.Set("api-key", key)

	res, err := brevoClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("brevo status %s: %s", res.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

func renderContact(w http.ResponseWriter, r *http.Request, tmpl *template.Template, rigCSS template.CSS, form ContactForm) {
	if r.Header.Get("HX-Request") == "true" {
		renderCompressed(w, r, tmpl, "contact-form", form, "no-store")
		return
	}
	w.Header().Add("Vary", "Save-Data")
	lite := isSaveData(r)
	if lite {
		rigCSS = ""
	}
	renderCompressed(w, r, tmpl, "index.html", page{Site: site, Contact: form, Lite: lite, RigCSS: rigCSS}, "no-store")
}

func handleContact(tmpl *template.Template, rigCSS template.CSS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			renderContact(w, r, tmpl, rigCSS, ContactForm{Error: "Request too large or invalid form."})
			return
		}

		// Only bots fill in the hidden field; they see a normal success message.
		if strings.TrimSpace(r.FormValue("website")) != "" {
			renderContact(w, r, tmpl, rigCSS, ContactForm{Sent: true})
			return
		}

		name := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(r.FormValue("name")))
		email := strings.TrimSpace(r.FormValue("email"))
		message := strings.TrimSpace(r.FormValue("message"))

		form := ContactForm{Name: name, Email: email, Message: message}
		if name == "" || utf8.RuneCountInString(name) > 100 {
			form.Error = "Please enter your name (up to 100 characters)."
			renderContact(w, r, tmpl, rigCSS, form)
			return
		}
		addr, err := mail.ParseAddress(email)
		var domain string
		if err == nil {
			_, domain, _ = strings.Cut(addr.Address, "@")
		}
		if err != nil || utf8.RuneCountInString(email) > 200 || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
			form.Error = "Please enter a valid email address."
			renderContact(w, r, tmpl, rigCSS, form)
			return
		}
		if message == "" || utf8.RuneCountInString(message) > 4000 {
			form.Error = "Please enter a message (up to 4000 characters)."
			renderContact(w, r, tmpl, rigCSS, form)
			return
		}

		// Before the rate limit, so bots that fail the check never use up the daily cap.
		ok, err := verifyTurnstile(r.Context(), r.FormValue("cf-turnstile-response"))
		if err != nil {
			log.Print("turnstile verify: ", err)
			form.Error = "Could not verify your message right now. Please try again later."
			renderContact(w, r, tmpl, rigCSS, form)
			return
		}
		if !ok {
			form.Error = "Please complete the verification check, then send again."
			renderContact(w, r, tmpl, rigCSS, form)
			return
		}

		if !allowContact(clientIP(r)) {
			form.Error = "Too many messages sent recently. Please try again later."
			renderContact(w, r, tmpl, rigCSS, form)
			return
		}

		if err := sendBrevo(r.Context(), name, addr.Address, message); err != nil {
			log.Print("brevo contact: ", err)
			form.Error = "Could not send your message right now. Please try again later."
			renderContact(w, r, tmpl, rigCSS, form)
			return
		}
		renderContact(w, r, tmpl, rigCSS, ContactForm{Sent: true})
	}
}
