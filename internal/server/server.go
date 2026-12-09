package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"github.com/Udit2073/godiff/internal/api"
	"github.com/Udit2073/godiff/internal/diff"
	"github.com/Udit2073/godiff/internal/regress"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed dashboard.html
var dashboard string

//go:embed assets
var assetFS embed.FS

// dataFile is where API regression sessions persist (non-sensitive data only).
func dataFile() string {
	d := os.Getenv("GODIFF_DATA_DIR")
	if d == "" {
		d = "data"
	}
	return filepath.Join(d, "regress.json")
}

func assetHandler() http.Handler {
	sub, err := fs.Sub(assetFS, "assets")
	if err != nil {
		panic(err)
	}
	fsrv := http.StripPrefix("/assets/", http.FileServer(http.FS(sub)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		fsrv.ServeHTTP(w, r)
	})
}

func Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("ok"))
	})
	regress.NewService(dataFile()).Register(m)
	m.Handle("GET /assets/", assetHandler())
	m.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		b, err := assetFS.ReadFile("assets/favicon-32.png")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Write(b)
	})
	m.HandleFunc("GET /api/demo/v1", api.Demo)
	m.HandleFunc("GET /api/demo/v2", api.Demo)
	m.HandleFunc("GET /api/demo/live", api.Live)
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

// ResolveAddr picks the listen address. An explicit -addr wins; otherwise a
// PORT environment variable (set by Render and similar platforms) binds all
// interfaces; otherwise the safe local default is used.
func ResolveAddr(flagAddr, port string) string {
	if flagAddr != "" {
		return flagAddr
	}
	if port != "" {
		return "0.0.0.0:" + port
	}
	return "127.0.0.1:8080"
}

func Run(addr string) error {
	s := &http.Server{Addr: addr, Handler: Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- s.ListenAndServe() }()
	log.Printf("GoDiff Studio listening on %s (health: /health)", addr)
	select {
	case e := <-errc:
		return e
	case <-ctx.Done():
		log.Println("shutting down")
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if e := s.Shutdown(c); e != nil {
			return e
		}
		if e := <-errc; e != nil && !errors.Is(e, http.ErrServerClosed) {
			return e
		}
		return nil
	}
}
