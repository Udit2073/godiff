package regress

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Udit2073/godiff/internal/diff"
)

type Snapshot struct {
	ID         string            `json:"id"`
	Label      string            `json:"label"`
	Source     string            `json:"source"` // capture, import, monitor
	CreatedAt  string            `json:"createdAt"`
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
	Size       int               `json:"size"`
	DurationMs float64           `json:"durationMs"`
}

type FieldChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // added, removed, modified, type_changed
	Old  any    `json:"old,omitempty"`
	New  any    `json:"new,omitempty"`
}
type HeaderChange struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
}
type Counts struct {
	Added       int `json:"added"`
	Removed     int `json:"removed"`
	Modified    int `json:"modified"`
	TypeChanged int `json:"typeChanged"`
}
type Comparison struct {
	A          string         `json:"a,omitempty"`
	B          string         `json:"b,omitempty"`
	Semantic   bool           `json:"semantic"`
	Note       string         `json:"note,omitempty"`
	StatusOld  int            `json:"statusOld"`
	StatusNew  int            `json:"statusNew"`
	Fields     []FieldChange  `json:"fields"`
	Headers    []HeaderChange `json:"headers"`
	Counts     Counts         `json:"counts"`
	SizeOld    int            `json:"sizeOld"`
	SizeNew    int            `json:"sizeNew"`
	TimeOld    float64        `json:"timeOld"`
	TimeNew    float64        `json:"timeNew"`
	Similarity float64        `json:"similarity"`
	Lines      []diff.Change  `json:"lines"`
	Identical  bool           `json:"identical"`
}

var volatileHeaders = map[string]bool{"date": true, "x-request-id": true, "request-id": true, "x-trace-id": true, "age": true, "set-cookie": true, "server-timing": true}

func decode(body string) (any, bool) {
	d := json.NewDecoder(strings.NewReader(body))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil || d.More() {
		return nil, false
	}
	return v, true
}

func kindOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number, float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

func normPath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '[' {
			j := strings.IndexByte(p[i:], ']')
			if j > 0 {
				b.WriteString("[*]")
				i += j
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

// ignored reports whether a path matches an ignore pattern: either a bare key
// name matching at any depth, or a $-rooted path (array indexes may be [*]).
func ignored(path string, ign []string) bool {
	last := path
	if i := strings.LastIndexByte(path, '.'); i >= 0 {
		last = path[i+1:]
	}
	if i := strings.IndexByte(last, '['); i >= 0 {
		last = last[:i]
	}
	np := normPath(path)
	for _, p := range ign {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == path || p == np || (!strings.ContainsAny(p, ".$[") && strings.EqualFold(p, last)) {
			return true
		}
	}
	return false
}

func numEq(a, b any) bool {
	x, e1 := strconv.ParseFloat(fmt.Sprint(a), 64)
	y, e2 := strconv.ParseFloat(fmt.Sprint(b), 64)
	return e1 == nil && e2 == nil && x == y
}

func walk(a, b any, path string, ign []string, out *[]FieldChange) {
	if ignored(path, ign) {
		return
	}
	ka, kb := kindOf(a), kindOf(b)
	if ka != kb {
		*out = append(*out, FieldChange{path, "type_changed", a, b})
		return
	}
	switch x := a.(type) {
	case map[string]any:
		y := b.(map[string]any)
		keys := map[string]bool{}
		for k := range x {
			keys[k] = true
		}
		for k := range y {
			keys[k] = true
		}
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			p := path + "." + k
			va, ina := x[k]
			vb, inb := y[k]
			switch {
			case ina && !inb:
				if !ignored(p, ign) {
					*out = append(*out, FieldChange{p, "removed", va, nil})
				}
			case !ina && inb:
				if !ignored(p, ign) {
					*out = append(*out, FieldChange{p, "added", nil, vb})
				}
			default:
				walk(va, vb, p, ign, out)
			}
		}
	case []any:
		y := b.([]any)
		for i := 0; i < len(x) || i < len(y); i++ {
			p := fmt.Sprintf("%s[%d]", path, i)
			switch {
			case i >= len(y):
				if !ignored(p, ign) {
					*out = append(*out, FieldChange{p, "removed", x[i], nil})
				}
			case i >= len(x):
				if !ignored(p, ign) {
					*out = append(*out, FieldChange{p, "added", nil, y[i]})
				}
			default:
				walk(x[i], y[i], p, ign, out)
			}
		}
	case json.Number:
		if !numEq(a, b) {
			*out = append(*out, FieldChange{path, "modified", a, b})
		}
	default:
		if a != b {
			*out = append(*out, FieldChange{path, "modified", a, b})
		}
	}
}

// strip returns a copy of v without ignored paths, for display and line diffing.
func strip(v any, path string, ign []string) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, x := range t {
			p := path + "." + k
			if !ignored(p, ign) {
				m[k] = strip(x, p, ign)
			}
		}
		return m
	case []any:
		s := make([]any, 0, len(t))
		for i, x := range t {
			p := fmt.Sprintf("%s[%d]", path, i)
			if !ignored(p, ign) {
				s = append(s, strip(x, p, ign))
			}
		}
		return s
	}
	return v
}

func pretty(v any) []string {
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	e.Encode(v)
	return strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
}

// Compare performs a semantic comparison of two snapshots (a = baseline).
func Compare(a, b Snapshot, ign []string) (*Comparison, error) {
	c := &Comparison{A: a.ID, B: b.ID, StatusOld: a.Status, StatusNew: b.Status, SizeOld: a.Size, SizeNew: b.Size, TimeOld: a.DurationMs, TimeNew: b.DurationMs, Fields: []FieldChange{}, Headers: []HeaderChange{}}
	ha, hb := lower(a.Headers), lower(b.Headers)
	names := map[string]bool{}
	for k := range ha {
		names[k] = true
	}
	for k := range hb {
		names[k] = true
	}
	hn := make([]string, 0, len(names))
	for k := range names {
		if !volatileHeaders[k] && !ignored("."+k, ign) {
			hn = append(hn, k)
		}
	}
	sort.Strings(hn)
	for _, k := range hn {
		va, ina := ha[k]
		vb, inb := hb[k]
		switch {
		case ina && !inb:
			c.Headers = append(c.Headers, HeaderChange{k, "removed", va, ""})
		case !ina && inb:
			c.Headers = append(c.Headers, HeaderChange{k, "added", "", vb})
		case va != vb:
			c.Headers = append(c.Headers, HeaderChange{k, "modified", va, vb})
		}
	}
	ja, oka := decode(a.Body)
	jb, okb := decode(b.Body)
	var la, lb []string
	if oka && okb {
		c.Semantic = true
		walk(ja, jb, "$", ign, &c.Fields)
		la, lb = pretty(strip(ja, "$", ign)), pretty(strip(jb, "$", ign))
	} else {
		c.Note = "Response is not valid JSON on both sides; compared as plain text lines."
		la, lb = strings.Split(a.Body, "\n"), strings.Split(b.Body, "\n")
	}
	for _, f := range c.Fields {
		switch f.Kind {
		case "added":
			c.Counts.Added++
		case "removed":
			c.Counts.Removed++
		case "modified":
			c.Counts.Modified++
		case "type_changed":
			c.Counts.TypeChanged++
		}
	}
	lines, err := diff.Compare(la, lb)
	if err != nil {
		return nil, err
	}
	c.Lines = lines
	same := 0
	for _, l := range lines {
		if l.Type == "unchanged" {
			same++
		}
	}
	c.Similarity = 100
	if t := len(la) + len(lb); t > 0 {
		c.Similarity = float64(int(float64(2*same)/float64(t)*1000+.5)) / 10
	}
	c.Identical = len(c.Fields) == 0 && len(c.Headers) == 0 && a.Status == b.Status && (c.Semantic || a.Body == b.Body)
	return c, nil
}

func lower(m map[string]string) map[string]string {
	o := make(map[string]string, len(m))
	for k, v := range m {
		o[strings.ToLower(k)] = v
	}
	return o
}
