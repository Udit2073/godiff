package server

import (
	_ "embed"
	"encoding/json"
	"github.com/Udit2073/godiff/internal/api"
	"github.com/Udit2073/godiff/internal/diff"
	"net/http"
	"time"
)

//go:embed dashboard.html
var dashboard string

func Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/demo/v1", api.Demo)
	m.HandleFunc("GET /api/demo/v2", api.Demo)
	m.HandleFunc("POST /api/demo/compare", func(w http.ResponseWriter, r *http.Request) {
		v, e := api.Run()
		if e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	})
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(dashboard))
	})
	m.HandleFunc("POST /api/compare", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Old    string `json:"old"`
			New    string `json:"new"`
			Format string `json:"format"`
			Ignore bool   `json:"ignore"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		path := ""
		if q.Format == "json" || q.Format == "csv" {
			path = "." + q.Format
		}
		a, e := diff.Parse([]byte(q.Old), path, q.Ignore)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		b, e := diff.Parse([]byte(q.New), path, q.Ignore)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		v, e := diff.Compare(a, b)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	})
	return m
}
func Run(addr string) error {
	s := http.Server{Addr: addr, Handler: Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	return s.ListenAndServe()
}
