package tree

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type Entry struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

func Hash(p string) (string, error) {
	f, e := os.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), e
}
func Snapshot(root string) (map[string]string, error) {
	info, e := os.Stat(root)
	if e != nil {
		return nil, e
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory")
	}
	var paths []string
	e = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type().IsRegular() {
			paths = append(paths, p)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	out := map[string]string{}
	jobs := make(chan string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				h, e := Hash(p)
				rel, _ := filepath.Rel(root, p)
				mu.Lock()
				if e != nil {
					if first == nil {
						first = e
					}
				} else {
					out[filepath.ToSlash(rel)] = h
				}
				mu.Unlock()
			}
		}()
	}
	for _, p := range paths {
		jobs <- p
	}
	close(jobs)
	wg.Wait()
	return out, first
}
func Compare(a, b map[string]string) []Entry {
	out := []Entry{}
	for p, h := range a {
		s := "unchanged"
		if v, ok := b[p]; !ok {
			s = "deleted"
		} else if v != h {
			s = "modified"
		}
		out = append(out, Entry{p, s})
	}
	for p := range b {
		if _, ok := a[p]; !ok {
			out = append(out, Entry{p, "added"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
