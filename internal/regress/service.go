package regress

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Udit2073/godiff/internal/api"
)

const (
	MaxBody           = 256 * 1024
	MaxSnapshots      = 30
	MaxChecks         = 100
	MaxSessionsOwner  = 20
	MaxSessionsTotal  = 200
	MinInterval       = 5
	MaxInterval       = 3600
	MaxMonitorsGlobal = 5
	MaxMonitorChecks  = 200
)

type Check struct {
	Time       string  `json:"time"`
	SnapshotID string  `json:"snapshotId,omitempty"`
	Counts     Counts  `json:"counts"`
	Similarity float64 `json:"similarity"`
	Changed    bool    `json:"changed"`
	Source     string  `json:"source"`
	Error      string  `json:"error,omitempty"`
}

type Monitor struct {
	Status      string `json:"status"` // stopped, running, paused
	IntervalSec int    `json:"intervalSec"`
	LastCheck   string `json:"lastCheck,omitempty"`
	LastSuccess string `json:"lastSuccess,omitempty"`
	LastError   string `json:"lastError,omitempty"`
	Runs        int    `json:"runs"`
}

type Session struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Request    *Request   `json:"request"`
	Ignore     []string   `json:"ignore"`
	BaselineID string     `json:"baselineId"`
	Snapshots  []Snapshot `json:"snapshots"`
	Checks     []Check    `json:"checks"`
	CreatedAt  string     `json:"createdAt"`
	UpdatedAt  string     `json:"updatedAt"`
	Monitor    Monitor    `json:"monitor"`
}

type disk struct {
	Sessions []*Session        `json:"sessions"`
	Owners   map[string]string `json:"owners"`
}

type Service struct {
	mu       sync.Mutex
	path     string
	sessions map[string]*Session
	owners   map[string]string
	stops    map[string]chan struct{}
}

var ErrNotFound = errors.New("not found")

// NewService loads (or starts empty) a store persisted at path. An empty path
// keeps everything in memory.
func NewService(path string) *Service {
	s := &Service{path: path, sessions: map[string]*Session{}, owners: map[string]string{}, stops: map[string]chan struct{}{}}
	if path == "" {
		return s
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	var d disk
	if json.Unmarshal(b, &d) != nil {
		log.Printf("regress: ignoring unreadable store %s", path)
		return s
	}
	for _, x := range d.Sessions {
		if x == nil || x.ID == "" || d.Owners[x.ID] == "" {
			continue
		}
		x.Monitor = Monitor{Status: "stopped", IntervalSec: 30}
		s.sessions[x.ID] = x
		s.owners[x.ID] = d.Owners[x.ID]
	}
	return s
}

// save must be called with s.mu held.
func (s *Service) save() {
	if s.path == "" {
		return
	}
	d := disk{Owners: s.owners}
	for _, x := range s.sessions {
		d.Sessions = append(d.Sessions, x)
	}
	b, err := json.Marshal(d)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(s.path), 0o755); err == nil {
			tmp := s.path + ".tmp"
			if err = os.WriteFile(tmp, b, 0o600); err == nil {
				err = os.Rename(tmp, s.path)
			}
		}
	}
	if err != nil {
		log.Printf("regress: persist failed: %v", err)
	}
}

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}
func now() string { return time.Now().UTC().Format(time.RFC3339) }

func (s *Service) get(owner, id string) (*Session, error) {
	x := s.sessions[id]
	if x == nil || s.owners[id] != owner {
		return nil, ErrNotFound
	}
	return x, nil
}

func (s *Service) List(owner string) []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*Session{}
	for id, x := range s.sessions {
		if s.owners[id] == owner {
			out = append(out, x.summary())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out
}

// summary copies a session without snapshot bodies.
func (x *Session) summary() *Session {
	c := *x
	c.Snapshots = make([]Snapshot, len(x.Snapshots))
	for i, sn := range x.Snapshots {
		sn.Body = ""
		sn.Headers = nil
		c.Snapshots[i] = sn
	}
	return &c
}

func (s *Service) Get(owner, id string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	return x.summary(), nil
}

func cleanIgnore(in []string) []string {
	out := []string{}
	for _, p := range in {
		if p = strings.TrimSpace(p); p != "" && len(p) <= 200 && len(out) < 50 {
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) Create(owner, name, curl string, ignore []string) (*Session, error) {
	req, err := ParseCurl(curl)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		u, _ := url.Parse(req.URL)
		name = req.Method + " " + u.Path
	}
	if len(name) > 80 {
		name = name[:80]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id := range s.sessions {
		if s.owners[id] == owner {
			n++
		}
	}
	if n >= MaxSessionsOwner || len(s.sessions) >= MaxSessionsTotal {
		return nil, errors.New("session limit reached; delete an old session first")
	}
	x := &Session{ID: newID(), Name: name, Request: req, Ignore: cleanIgnore(ignore), Snapshots: []Snapshot{}, Checks: []Check{}, CreatedAt: now(), UpdatedAt: now(), Monitor: Monitor{Status: "stopped", IntervalSec: 30}}
	s.sessions[x.ID], s.owners[x.ID] = x, owner
	s.save()
	return x.summary(), nil
}

func (s *Service) Delete(owner, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.get(owner, id); err != nil {
		return err
	}
	s.stopLocked(id)
	delete(s.sessions, id)
	delete(s.owners, id)
	s.save()
	return nil
}

func (s *Service) Settings(owner, id, name string, ignore []string, curl string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	if curl != "" {
		req, err := ParseCurl(curl)
		if err != nil {
			return nil, err
		}
		x.Request = req
	}
	if n := strings.TrimSpace(name); n != "" {
		if len(n) > 80 {
			n = n[:80]
		}
		x.Name = n
	}
	if ignore != nil {
		x.Ignore = cleanIgnore(ignore)
	}
	x.UpdatedAt = now()
	s.save()
	return x.summary(), nil
}

var sensitiveResp = map[string]bool{"set-cookie": true, "authorization": true, "proxy-authorization": true, "cookie": true, "www-authenticate": true}

// sanitize drops credential headers and masks sensitive JSON fields before a
// snapshot is stored.
func sanitize(sn *Snapshot) error {
	if len(sn.Body) > MaxBody {
		return fmt.Errorf("response body exceeds the %d KB snapshot limit", MaxBody/1024)
	}
	h := map[string]string{}
	for k, v := range sn.Headers {
		if !sensitiveResp[strings.ToLower(k)] && len(h) < 100 {
			if len(v) > 1000 {
				v = v[:1000]
			}
			h[k] = v
		}
	}
	sn.Headers = h
	if v, ok := decode(sn.Body); ok {
		n := 0
		v = redactTree(v, &n)
		if n > 0 {
			b, _ := json.Marshal(v)
			sn.Body = string(b)
		}
	}
	sn.Size = len(sn.Body)
	if sn.Status < 100 || sn.Status > 599 {
		return errors.New("status must be between 100 and 599")
	}
	if len(sn.Label) > 80 {
		sn.Label = sn.Label[:80]
	}
	sn.ID, sn.CreatedAt = newID(), now()
	return nil
}

// addSnapshot appends sn, evicting the oldest non-baseline snapshot at the cap.
func (x *Session) addSnapshot(sn Snapshot) {
	x.Snapshots = append(x.Snapshots, sn)
	for len(x.Snapshots) > MaxSnapshots {
		for i, o := range x.Snapshots {
			if o.ID != x.BaselineID {
				x.Snapshots = append(x.Snapshots[:i], x.Snapshots[i+1:]...)
				break
			}
		}
	}
	x.UpdatedAt = now()
}

func (x *Session) find(id string) *Snapshot {
	for i := range x.Snapshots {
		if x.Snapshots[i].ID == id {
			return &x.Snapshots[i]
		}
	}
	return nil
}

func (x *Session) latest() *Snapshot {
	if len(x.Snapshots) == 0 {
		return nil
	}
	return &x.Snapshots[len(x.Snapshots)-1]
}

// FetchDemo runs an approved request against the in-process demo handlers.
func FetchDemo(req *Request, selfHost string) (Snapshot, error) {
	if ok, why := Approved(req, selfHost); !ok {
		return Snapshot{}, errors.New(why)
	}
	u, _ := url.Parse(req.URL)
	r := httptest.NewRequest(req.Method, u.RequestURI(), nil)
	w := httptest.NewRecorder()
	start := time.Now()
	if u.Path == "/api/demo/live" {
		api.Live(w, r)
	} else {
		api.Demo(w, r)
	}
	d := float64(time.Since(start).Microseconds()) / 1000
	h := map[string]string{}
	for k, v := range w.Header() {
		h[k] = strings.Join(v, ", ")
	}
	body := w.Body.String()
	if req.Method == "HEAD" {
		body = ""
	}
	return Snapshot{Source: "capture", Status: w.Code, Headers: h, Body: body, DurationMs: d}, nil
}

// Capture fetches the endpoint and stores it as the baseline.
func (s *Service) Capture(owner, id, selfHost string) (*Session, error) {
	s.mu.Lock()
	x, err := s.get(owner, id)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	req := x.Request
	s.mu.Unlock()
	sn, err := FetchDemo(req, selfHost)
	if err != nil {
		return nil, err
	}
	sn.Label = "Baseline"
	return s.Import(owner, id, sn, "baseline")
}

// Import stores a snapshot (from capture or user import) as baseline or latest.
func (s *Service) Import(owner, id string, sn Snapshot, role string) (*Session, error) {
	if role != "baseline" && role != "latest" {
		return nil, errors.New("role must be baseline or latest")
	}
	if sn.Source == "" {
		sn.Source = "import"
	}
	if err := sanitize(&sn); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	if role == "baseline" {
		x.BaselineID = sn.ID
	} else if sn.Label == "" {
		sn.Label = "Latest"
	}
	x.addSnapshot(sn)
	if role == "latest" && x.BaselineID != "" {
		if b := x.find(x.BaselineID); b != nil {
			if c, err := Compare(*b, sn, x.Ignore); err == nil {
				x.recordCheck(c, sn.ID, "manual", "")
			}
		}
	}
	s.save()
	return x.summary(), nil
}

func (x *Session) recordCheck(c *Comparison, snapID, source, errMsg string) {
	ck := Check{Time: now(), SnapshotID: snapID, Source: source, Error: errMsg}
	if c != nil {
		ck.Counts, ck.Similarity, ck.Changed = c.Counts, c.Similarity, !c.Identical
	}
	x.Checks = append(x.Checks, ck)
	if len(x.Checks) > MaxChecks {
		x.Checks = x.Checks[len(x.Checks)-MaxChecks:]
	}
}

// FetchLatest fetches the approved endpoint and compares it with the baseline.
func (s *Service) FetchLatest(owner, id, selfHost string) (*Comparison, *Session, error) {
	return s.fetchLatest(owner, id, selfHost, "manual")
}

func (s *Service) fetchLatest(owner, id, selfHost, source string) (*Comparison, *Session, error) {
	s.mu.Lock()
	x, err := s.get(owner, id)
	if err != nil {
		s.mu.Unlock()
		return nil, nil, err
	}
	req, hasBase := x.Request, x.BaselineID != ""
	s.mu.Unlock()
	if !hasBase {
		return nil, nil, errors.New("capture or import a baseline first")
	}
	sn, ferr := FetchDemo(req, selfHost)
	if ferr == nil {
		sn.Label = "Latest"
		sn.Source = "capture"
		if source == "monitor" {
			sn.Source, sn.Label = "monitor", "Monitor check"
		}
		ferr = sanitize(&sn)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err = s.get(owner, id)
	if err != nil {
		return nil, nil, err
	}
	if ferr != nil {
		x.recordCheck(nil, "", source, ferr.Error())
		s.save()
		return nil, nil, ferr
	}
	base := x.find(x.BaselineID)
	if base == nil {
		return nil, nil, errors.New("baseline snapshot is missing")
	}
	c, err := Compare(*base, sn, x.Ignore)
	if err != nil {
		return nil, nil, err
	}
	// Monitoring only stores a snapshot when the response differs from the last stored one.
	if last := x.latest(); source == "monitor" && last != nil {
		if lc, e := Compare(*last, sn, x.Ignore); e == nil && lc.Identical {
			x.recordCheck(c, last.ID, source, "")
			s.save()
			return c, x.summary(), nil
		}
	}
	x.addSnapshot(sn)
	x.recordCheck(c, sn.ID, source, "")
	c.B = sn.ID
	s.save()
	return c, x.summary(), nil
}

// CompareIDs compares two stored snapshots (defaults: baseline vs newest).
func (s *Service) CompareIDs(owner, id, a, b string) (*Comparison, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	if a == "" {
		a = x.BaselineID
	}
	var sb *Snapshot
	if b == "" {
		sb = x.latest()
	} else {
		sb = x.find(b)
	}
	sa := x.find(a)
	if sa == nil || sb == nil {
		return nil, errors.New("select two snapshots to compare")
	}
	return Compare(*sa, *sb, x.Ignore)
}

func (s *Service) Snapshot(owner, id, snapID string) (*Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	sn := x.find(snapID)
	if sn == nil {
		return nil, ErrNotFound
	}
	c := *sn
	return &c, nil
}

// SetBaseline restores/replaces the baseline with an existing snapshot, or
// clears it when snapID is empty.
func (s *Service) SetBaseline(owner, id, snapID string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	if snapID != "" && x.find(snapID) == nil {
		return nil, ErrNotFound
	}
	x.BaselineID = snapID
	x.UpdatedAt = now()
	s.save()
	return x.summary(), nil
}

type Export struct {
	Format  string   `json:"format"`
	Name    string   `json:"name"`
	Request *Request `json:"request"`
	Ignore  []string `json:"ignore"`
	// BaselineIndex is the index into Snapshots, or -1.
	BaselineIndex int        `json:"baselineIndex"`
	Snapshots     []Snapshot `json:"snapshots"`
}

func (s *Service) Export(owner, id string) (*Export, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	e := &Export{Format: "godiff-regression-session/1", Name: x.Name, Request: x.Request, Ignore: x.Ignore, BaselineIndex: -1, Snapshots: append([]Snapshot{}, x.Snapshots...)}
	for i, sn := range x.Snapshots {
		if sn.ID == x.BaselineID {
			e.BaselineIndex = i
		}
	}
	return e, nil
}

func (s *Service) ImportSession(owner string, e *Export) (*Session, error) {
	if e.Format != "godiff-regression-session/1" || e.Request == nil || len(e.Snapshots) > MaxSnapshots {
		return nil, errors.New("not a valid GoDiff session export")
	}
	// Re-validate the request so an edited export cannot smuggle secrets or odd URLs.
	cmd := fmt.Sprintf("curl -X %s %s", e.Request.Method, shellQuote(e.Request.URL))
	x, err := s.Create(owner, e.Name, cmd, e.Ignore)
	if err != nil {
		return nil, err
	}
	for i, sn := range e.Snapshots {
		sn.Source = "import"
		role := "latest"
		if i == e.BaselineIndex {
			role = "baseline"
		}
		if x, err = s.Import(owner, x.ID, sn, role); err != nil {
			s.Delete(owner, x.ID)
			return nil, err
		}
	}
	return s.Get(owner, x.ID)
}

func shellQuote(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }
