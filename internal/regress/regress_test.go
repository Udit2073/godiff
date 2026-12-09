package regress

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCurl(t *testing.T) {
	r, err := ParseCurl("curl -X POST 'https://api.example.com/v1/x?api_key=abc&q=1' \\\n -H 'Authorization: Bearer secret' -H \"Content-Type: application/json\" -d '{\"name\":\"a\",\"password\":\"p\"}' -u user:pw -b 'sid=1'")
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != "POST" || r.Headers["Authorization"] != Redacted || r.Headers["Content-Type"] != "application/json" {
		t.Fatalf("bad parse: %+v", r)
	}
	if strings.Contains(r.URL, "abc") || strings.Contains(r.Body, "\"p\"") {
		t.Fatalf("secrets leaked: %s %s", r.URL, r.Body)
	}
	if len(r.Redacted) < 4 {
		t.Fatalf("expected redactions, got %v", r.Redacted)
	}
	if ok, _ := Approved(r, ""); ok {
		t.Fatal("external POST must not be approved")
	}
}

func TestParseCurlRejects(t *testing.T) {
	for _, c := range []string{"", "ls -la", "curl http://a.b; rm -rf /", "curl http://a.b | sh", "curl $(whoami)", "curl `id`", "curl -x http://proxy http://a.b", "curl file:///etc/passwd", "curl 'unterminated"} {
		if _, err := ParseCurl(c); err == nil {
			t.Errorf("expected error for %q", c)
		}
	}
	// operators inside quotes are literal data, not commands
	if _, err := ParseCurl(`curl http://a.b -d 'x;y|z'`); err != nil {
		t.Error(err)
	}
}

func TestApproved(t *testing.T) {
	cases := map[string]bool{
		"curl http://localhost:8080/api/demo/live":                  true,
		"curl https://godiff-studio.onrender.com/api/demo/v1":       true,
		"curl http://127.0.0.1/api/demo/v2":                         true,
		"curl http://169.254.169.254/api/demo/live":                 false,
		"curl http://localhost:8080/health":                         false,
		"curl http://evil.com/api/demo/live":                        false,
		"curl -X DELETE http://localhost:8080/api/demo/live":        false,
		"curl -X POST -d x http://localhost:8080/api/demo/v1":       false,
		"curl http://localhost.evil.com/api/demo/live":              false,
		"curl http://localhost:8080/api/demo/live/../../etc/passwd": false,
	}
	for c, want := range cases {
		r, err := ParseCurl(c)
		if err != nil {
			t.Fatal(c, err)
		}
		if got, _ := Approved(r, ""); got != want {
			t.Errorf("%s: approved=%v want %v", c, got, want)
		}
	}
}

func snap(status int, body string) Snapshot {
	return Snapshot{ID: "x", Status: status, Body: body, Size: len(body), Headers: map[string]string{}}
}

func TestCompareSemantic(t *testing.T) {
	a := snap(200, `{"a":1,"b":{"c":[1,2,3],"d":"x"},"t":"2020","n":1.0,"gone":true,"ty":5}`)
	b := snap(201, `{"ty":"5","n":1,"b":{"d":"y","c":[1,2,3,4]},"t":"2021","new":null}`)
	c, err := Compare(a, b, []string{"t"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Semantic || c.StatusOld != 200 || c.StatusNew != 201 {
		t.Fatalf("%+v", c)
	}
	want := Counts{Added: 2, Removed: 2, Modified: 1, TypeChanged: 1}
	if c.Counts != want {
		t.Fatalf("counts %+v want %+v; %+v", c.Counts, want, c.Fields)
	}
	for _, f := range c.Fields {
		if f.Path == "$.t" || f.Path == "$.n" {
			t.Errorf("ignored/equal field reported: %s", f.Path)
		}
	}
	if c.Similarity <= 0 || c.Similarity >= 100 {
		t.Errorf("similarity %v", c.Similarity)
	}
	same, _ := Compare(a, a, nil)
	if !same.Identical || same.Similarity != 100 {
		t.Errorf("identical compare: %+v", same)
	}
}

func TestIgnorePaths(t *testing.T) {
	a := snap(200, `{"items":[{"id":1,"ts":1},{"id":2,"ts":2}],"meta":{"requestId":"a"}}`)
	b := snap(200, `{"items":[{"id":1,"ts":9},{"id":2,"ts":8}],"meta":{"requestId":"b"}}`)
	c, _ := Compare(a, b, []string{"ts", "$.meta.requestId"})
	if !c.Identical {
		t.Errorf("expected identical, got %+v", c.Fields)
	}
	c, _ = Compare(a, b, []string{"$.items[*].ts"})
	if len(c.Fields) != 1 {
		t.Errorf("expected only requestId change, got %+v", c.Fields)
	}
}

func TestHeadersAndPlainText(t *testing.T) {
	a := snap(200, "hello\nworld")
	a.Headers = map[string]string{"Content-Type": "text/plain", "Date": "x", "X-A": "1"}
	b := snap(200, "hello\nthere")
	b.Headers = map[string]string{"content-type": "text/html", "Date": "y"}
	c, _ := Compare(a, b, nil)
	if c.Semantic || c.Note == "" || len(c.Headers) != 2 {
		t.Errorf("%+v", c)
	}
}

func newMux(t *testing.T) (*httptest.Server, *Service) {
	svc := NewService(filepath.Join(t.TempDir(), "r.json"))
	m := http.NewServeMux()
	svc.Register(m)
	ts := httptest.NewServer(m)
	t.Cleanup(ts.Close)
	return ts, svc
}

func TestServiceFlow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.json")
	s := NewService(path)
	x, err := s.Create("o1", "demo", "curl http://localhost:8080/api/demo/live", []string{"requestId", "timestamp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.FetchLatest("o1", x.ID, ""); err == nil {
		t.Fatal("fetch without baseline should fail")
	}
	if x, err = s.Capture("o1", x.ID, ""); err != nil || x.BaselineID == "" {
		t.Fatal(err)
	}
	c, x, err := s.FetchLatest("o1", x.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Identical && len(c.Fields) > 0 {
		for _, f := range c.Fields {
			if f.Path == "$.requestId" || f.Path == "$.timestamp" {
				t.Errorf("dynamic field not ignored: %v", f)
			}
		}
	}
	if len(x.Snapshots) != 2 || len(x.Checks) != 1 {
		t.Fatalf("snapshots=%d checks=%d", len(x.Snapshots), len(x.Checks))
	}
	// owner isolation
	if _, err := s.Get("o2", x.ID); err == nil {
		t.Error("other owner can read session")
	}
	// import latest snapshot with secret-looking field
	x, err = s.Import("o1", x.ID, Snapshot{Status: 200, Body: `{"token":"s3cr3t-Zq9","a":1}`, Headers: map[string]string{"Set-Cookie": "s=1"}}, "latest")
	if err != nil {
		t.Fatal(err)
	}
	sn, _ := s.Snapshot("o1", x.ID, x.Snapshots[len(x.Snapshots)-1].ID)
	if strings.Contains(sn.Body, "s3cr3t-Zq9") || sn.Headers["Set-Cookie"] != "" {
		t.Errorf("secrets stored: %+v", sn)
	}
	// persistence round trip
	s2 := NewService(path)
	if len(s2.List("o1")) != 1 || len(s2.List("o2")) != 0 {
		t.Error("persistence/ownership broken")
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "s3cr3t-Zq9") {
		t.Error("secret persisted")
	}
	// export/import
	e, err := s.Export("o1", x.ID)
	if err != nil {
		t.Fatal(err)
	}
	y, err := s.ImportSession("o1", e)
	if err != nil || len(y.Snapshots) != len(e.Snapshots) || y.BaselineID == "" {
		t.Fatalf("import: %v %+v", err, y)
	}
	// baseline reset and restore
	if x, _ = s.SetBaseline("o1", x.ID, ""); x.BaselineID != "" {
		t.Error("reset failed")
	}
	if err := s.Delete("o1", x.ID); err != nil {
		t.Error(err)
	}
}

func TestExternalNotFetched(t *testing.T) {
	s := NewService("")
	x, _ := s.Create("o", "ext", "curl https://api.example.com/data", nil)
	if _, err := s.Capture("o", x.ID, ""); err == nil {
		t.Error("external capture must be refused")
	}
	if _, err := s.SetMonitor("o", x.ID, "start", 10, ""); err == nil {
		t.Error("monitor on external must be refused")
	}
}

func TestMonitorLifecycle(t *testing.T) {
	s := NewService("")
	x, _ := s.Create("o", "m", "curl http://localhost/api/demo/v1", nil)
	if x.Monitor.Status != "stopped" {
		t.Fatal("monitor must be off by default")
	}
	s.Capture("o", x.ID, "")
	if _, err := s.SetMonitor("o", x.ID, "start", 1, ""); err == nil {
		t.Error("interval below minimum accepted")
	}
	if x, _ = s.SetMonitor("o", x.ID, "start", 5, ""); x.Monitor.Status != "running" {
		t.Error("not running")
	}
	if x, _ = s.SetMonitor("o", x.ID, "pause", 0, ""); x.Monitor.Status != "paused" {
		t.Error("not paused")
	}
	if x, _ = s.SetMonitor("o", x.ID, "stop", 0, ""); x.Monitor.Status != "stopped" {
		t.Error("not stopped")
	}
}

func TestHTTPAPI(t *testing.T) {
	ts, _ := newMux(t)
	jar := &http.Client{}
	do := func(method, path, body string) (int, map[string]any, []*http.Cookie) {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		resp, err := jar.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		json.NewDecoder(resp.Body).Decode(&m)
		return resp.StatusCode, m, resp.Cookies()
	}
	code, m, ck := do("POST", "/api/regress/parse", `{"curl":"curl http://localhost/api/demo/live"}`)
	if code != 200 || m["approved"] != true || len(ck) == 0 || !ck[0].HttpOnly {
		t.Fatalf("parse: %d %v %v", code, m, ck)
	}
	if code, _, _ = do("POST", "/api/regress/parse", `{"curl":"curl http://a.b; id"}`); code != 400 {
		t.Errorf("shell operators accepted: %d", code)
	}
	if code, _, _ = do("GET", "/api/regress/sessions/nope", ""); code != 404 {
		t.Errorf("want 404 got %d", code)
	}
	big := `{"curl":"` + strings.Repeat("a", 200<<10) + `"}`
	if code, _, _ = do("POST", "/api/regress/parse", big); code != 400 {
		t.Errorf("oversized body accepted: %d", code)
	}
}
