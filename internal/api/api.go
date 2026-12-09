package api

import (
	"encoding/json"
	"github.com/Udit2073/godiff/internal/diff"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

type Response struct {
	Status   int         `json:"status"`
	Headers  http.Header `json:"headers"`
	Body     string      `json:"body"`
	Size     int         `json:"size"`
	Duration float64     `json:"duration"`
}
type Result struct {
	Old     Response      `json:"old"`
	New     Response      `json:"new"`
	Changes []diff.Change `json:"changes"`
}

func Demo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	v := map[string]any{"id": 101, "name": "Laptop", "price": 50000, "stock": 10}
	if r.URL.Path == "/api/demo/v2" {
		v["price"] = 45000
		v["stock"] = 20
		v["currency"] = "INR"
	}
	json.NewEncoder(w).Encode(v)
}

// Run executes only the built-in demo HTTP handlers in-process; no external network access.
func Run() (Result, error) {
	var out Result
	var wg sync.WaitGroup
	for i, p := range []string{"/api/demo/v1", "/api/demo/v2"} {
		wg.Add(1)
		go func(i int, p string) {
			defer wg.Done()
			start := time.Now()
			w := httptest.NewRecorder()
			Demo(w, httptest.NewRequest("GET", p, nil))
			r := Response{w.Code, w.Header(), w.Body.String(), w.Body.Len(), float64(time.Since(start).Microseconds()) / 1000}
			if i == 0 {
				out.Old = r
			} else {
				out.New = r
			}
		}(i, p)
	}
	wg.Wait()
	a, e := diff.Parse([]byte(out.Old.Body), ".json", false)
	if e != nil {
		return out, e
	}
	b, e := diff.Parse([]byte(out.New.Body), ".json", false)
	if e != nil {
		return out, e
	}
	out.Changes, e = diff.Compare(a, b)
	return out, e
}
