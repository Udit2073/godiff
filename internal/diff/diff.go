package diff

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type Change struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func Read(path string, ignore bool) ([]string, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	return Parse(b, path, ignore)
}
func Parse(b []byte, path string, ignore bool) ([]string, error) {
	switch {
	case strings.HasSuffix(strings.ToLower(path), ".json"):
		var v any
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if e := d.Decode(&v); e != nil {
			return nil, e
		}
		if !json.Valid(b) {
			return nil, fmt.Errorf("invalid JSON")
		}
		b, _ = json.MarshalIndent(v, "", "  ")
	case strings.HasSuffix(strings.ToLower(path), ".csv"):
		r := csv.NewReader(bytes.NewReader(b))
		rows, e := r.ReadAll()
		if e != nil {
			return nil, e
		}
		out := make([]string, 0, len(rows))
		for _, row := range rows {
			v, _ := json.Marshal(row)
			out = append(out, string(v))
		}
		return out, nil
	}
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(make([]byte, 4096), 8*1024*1024)
	var lines []string
	for s.Scan() {
		t := s.Text()
		if ignore {
			t = strings.Join(strings.Fields(t), " ")
		}
		lines = append(lines, t)
	}
	return lines, s.Err()
}

// Compare computes a shortest insertion/deletion edit script using LCS.
func Compare(a, b []string) ([]Change, error) {
	n, m := len(a), len(b)
	if n > 200000 || m > 200000 || int64(n+1)*int64(m+1) > 10000000 {
		return nil, fmt.Errorf("comparison exceeds LCS memory limit")
	}
	d := make([][]int, n+1)
	for i := range d {
		d[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				d[i][j] = 1 + d[i+1][j+1]
			} else {
				d[i][j] = max(d[i+1][j], d[i][j+1])
			}
		}
	}
	out := make([]Change, 0)
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && a[i] == b[j]:
			out = append(out, Change{"unchanged", a[i]})
			i++
			j++
		case i < n && (j == m || d[i+1][j] >= d[i][j+1]):
			out = append(out, Change{"deleted", a[i]})
			i++
		default:
			out = append(out, Change{"added", b[j]})
			j++
		}
	}
	return out, nil
}
