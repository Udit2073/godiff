package regress

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

const cookieName = "gd_cid"

// ownerOf identifies the browser by a random cookie so visitors of a public
// deployment never see each other's sessions.
func ownerOf(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie(cookieName)
	v := ""
	if err == nil && len(c.Value) == 32 {
		if _, e := hex.DecodeString(c.Value); e == nil {
			v = c.Value
		}
	}
	if v == "" {
		b := make([]byte, 16)
		rand.Read(b)
		v = hex.EncodeToString(b)
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: v, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
	}
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:])
}

func selfHost(r *http.Request) string {
	h := r.Host
	if i := strings.LastIndexByte(h, ':'); i >= 0 && !strings.HasSuffix(h, "]") {
		h = h[:i]
	}
	return strings.Trim(h, "[]")
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, ErrNotFound) {
		code = http.StatusNotFound
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, errors.New("invalid or oversized JSON request"))
		return false
	}
	return true
}

// Register mounts the /api/regress routes on m.
func (s *Service) Register(m *http.ServeMux) {
	h := func(f func(w http.ResponseWriter, r *http.Request, owner string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { f(w, r, ownerOf(w, r)) }
	}
	m.HandleFunc("POST /api/regress/parse", h(func(w http.ResponseWriter, r *http.Request, _ string) {
		var q struct{ Curl string }
		if !decodeBody(w, r, &q, 128<<10) {
			return
		}
		req, err := ParseCurl(q.Curl)
		if err != nil {
			fail(w, err)
			return
		}
		ok, why := Approved(req, selfHost(r))
		writeJSON(w, 200, map[string]any{"request": req, "approved": ok, "reason": why})
	}))
	m.HandleFunc("GET /api/regress/sessions", h(func(w http.ResponseWriter, r *http.Request, o string) {
		writeJSON(w, 200, s.List(o))
	}))
	m.HandleFunc("POST /api/regress/sessions", h(func(w http.ResponseWriter, r *http.Request, o string) {
		var q struct {
			Name, Curl string
			Ignore     []string
		}
		if !decodeBody(w, r, &q, 128<<10) {
			return
		}
		x, err := s.Create(o, q.Name, q.Curl, q.Ignore)
		reply(w, x, err)
	}))
	m.HandleFunc("POST /api/regress/import", h(func(w http.ResponseWriter, r *http.Request, o string) {
		var e Export
		if !decodeBody(w, r, &e, 4<<20) {
			return
		}
		x, err := s.ImportSession(o, &e)
		reply(w, x, err)
	}))
	m.HandleFunc("GET /api/regress/sessions/{id}", h(func(w http.ResponseWriter, r *http.Request, o string) {
		x, err := s.Get(o, r.PathValue("id"))
		reply(w, x, err)
	}))
	m.HandleFunc("DELETE /api/regress/sessions/{id}", h(func(w http.ResponseWriter, r *http.Request, o string) {
		if err := s.Delete(o, r.PathValue("id")); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	}))
	m.HandleFunc("PATCH /api/regress/sessions/{id}", h(func(w http.ResponseWriter, r *http.Request, o string) {
		var q struct {
			Name, Curl string
			Ignore     []string
		}
		if !decodeBody(w, r, &q, 128<<10) {
			return
		}
		x, err := s.Settings(o, r.PathValue("id"), q.Name, q.Ignore, q.Curl)
		reply(w, x, err)
	}))
	m.HandleFunc("POST /api/regress/sessions/{id}/capture", h(func(w http.ResponseWriter, r *http.Request, o string) {
		x, err := s.Capture(o, r.PathValue("id"), selfHost(r))
		reply(w, x, err)
	}))
	m.HandleFunc("POST /api/regress/sessions/{id}/fetch", h(func(w http.ResponseWriter, r *http.Request, o string) {
		c, x, err := s.FetchLatest(o, r.PathValue("id"), selfHost(r))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"comparison": c, "session": x})
	}))
	m.HandleFunc("POST /api/regress/sessions/{id}/snapshots", h(func(w http.ResponseWriter, r *http.Request, o string) {
		var q struct {
			Role       string
			Label      string
			Status     int
			Headers    map[string]string
			Body       string
			DurationMs float64
		}
		if !decodeBody(w, r, &q, 1<<20) {
			return
		}
		if q.Status == 0 {
			q.Status = 200
		}
		x, err := s.Import(o, r.PathValue("id"), Snapshot{Label: q.Label, Status: q.Status, Headers: q.Headers, Body: q.Body, DurationMs: q.DurationMs}, q.Role)
		reply(w, x, err)
	}))
	m.HandleFunc("GET /api/regress/sessions/{id}/snapshots/{sid}", h(func(w http.ResponseWriter, r *http.Request, o string) {
		sn, err := s.Snapshot(o, r.PathValue("id"), r.PathValue("sid"))
		reply(w, sn, err)
	}))
	m.HandleFunc("POST /api/regress/sessions/{id}/baseline", h(func(w http.ResponseWriter, r *http.Request, o string) {
		var q struct{ SnapshotID string }
		if !decodeBody(w, r, &q, 4<<10) {
			return
		}
		x, err := s.SetBaseline(o, r.PathValue("id"), q.SnapshotID)
		reply(w, x, err)
	}))
	m.HandleFunc("POST /api/regress/sessions/{id}/compare", h(func(w http.ResponseWriter, r *http.Request, o string) {
		var q struct{ A, B string }
		if !decodeBody(w, r, &q, 4<<10) {
			return
		}
		c, err := s.CompareIDs(o, r.PathValue("id"), q.A, q.B)
		reply(w, c, err)
	}))
	m.HandleFunc("POST /api/regress/sessions/{id}/monitor", h(func(w http.ResponseWriter, r *http.Request, o string) {
		var q struct {
			Action      string
			IntervalSec int
		}
		if !decodeBody(w, r, &q, 4<<10) {
			return
		}
		x, err := s.SetMonitor(o, r.PathValue("id"), q.Action, q.IntervalSec, selfHost(r))
		reply(w, x, err)
	}))
	m.HandleFunc("GET /api/regress/sessions/{id}/export", h(func(w http.ResponseWriter, r *http.Request, o string) {
		e, err := s.Export(o, r.PathValue("id"))
		if err == nil {
			w.Header().Set("Content-Disposition", `attachment; filename="godiff-session.json"`)
		}
		reply(w, e, err)
	}))
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}
