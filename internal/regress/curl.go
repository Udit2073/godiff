// Package regress implements API snapshot and regression comparison:
// cURL parsing (never executed through a shell), snapshot storage, semantic
// JSON comparison and optional monitoring of approved in-process demo endpoints.
package regress

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const Redacted = "[REDACTED]"

// Request is a parsed, already-redacted request description. Secrets are
// removed at parse time so they can never reach storage or the UI.
type Request struct {
	Method   string            `json:"method"`
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers"`
	Body     string            `json:"body,omitempty"`
	Redacted []string          `json:"redacted,omitempty"`
	Warnings []string          `json:"warnings,omitempty"`
}

var sensitiveName = regexp.MustCompile(`(?i)(authorization|cookie|token|secret|passw|api[-_]?key|apikey|auth|credential|session|signature|csrf|xsrf|bearer|private)`)
var sensitiveInline = regexp.MustCompile(`(?i)("?[\w.-]*(passw|token|secret|api[-_]?key|apikey|authorization|credential|cookie)[\w.-]*"?\s*[:=]\s*)("[^"]*"|[^&\s,}]+)`)

// tokenize splits a cURL command like a POSIX shell would, without executing
// anything. Unquoted shell operators are rejected outright.
func tokenize(s string) ([]string, error) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var toks []string
	var cur strings.Builder
	has := false
	flush := func() {
		if has {
			toks = append(toks, cur.String())
			cur.Reset()
			has = false
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '\\' && i+1 < len(rs) && rs[i+1] == '\n':
			i++
		case c == '^' && i+1 < len(rs) && rs[i+1] == '\n':
			i++
		case c == ' ' || c == '\t' || c == '\n':
			flush()
		case c == '\\':
			if i+1 < len(rs) {
				i++
				cur.WriteRune(rs[i])
				has = true
			}
		case c == '\'':
			has = true
			i++
			for ; i < len(rs) && rs[i] != '\''; i++ {
				cur.WriteRune(rs[i])
			}
			if i >= len(rs) {
				return nil, errors.New("unterminated single quote")
			}
		case c == '"':
			has = true
			i++
			for ; i < len(rs) && rs[i] != '"'; i++ {
				if rs[i] == '\\' && i+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[i+1]) {
					i++
				} else if rs[i] == '\\' && i+1 < len(rs) && rs[i+1] == '\n' {
					i++
					continue
				}
				cur.WriteRune(rs[i])
			}
			if i >= len(rs) {
				return nil, errors.New("unterminated double quote")
			}
		case strings.ContainsRune(";|&<>`", c) || (c == '$' && i+1 < len(rs) && rs[i+1] == '('):
			return nil, fmt.Errorf("shell operator %q is not allowed; paste a single cURL command", string(c))
		default:
			cur.WriteRune(c)
			has = true
		}
	}
	flush()
	return toks, nil
}

var valueOpts = map[string]bool{"-X": true, "--request": true, "-H": true, "--header": true, "-d": true, "--data": true, "--data-raw": true, "--data-binary": true, "--data-ascii": true, "--data-urlencode": true, "--json": true, "-u": true, "--user": true, "-b": true, "--cookie": true, "-A": true, "--user-agent": true, "-e": true, "--referer": true, "--url": true, "-m": true, "--max-time": true, "--connect-timeout": true, "-o": true, "--output": true, "-F": true, "--form": true, "-x": true, "--proxy": true, "--resolve": true, "--connect-to": true, "-w": true, "--write-out": true, "--retry": true, "-T": true, "--upload-file": true, "-K": true, "--config": true, "-c": true, "--cookie-jar": true, "--cacert": true, "--cert": true, "--key": true, "-E": true}

// ParseCurl parses one cURL command. The command is never executed.
func ParseCurl(cmd string) (*Request, error) {
	if len(cmd) > 64*1024 {
		return nil, errors.New("cURL command is too long")
	}
	toks, err := tokenize(strings.TrimSpace(cmd))
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return nil, errors.New("paste a cURL command")
	}
	if n := strings.ToLower(toks[0]); n != "curl" && n != "curl.exe" {
		return nil, errors.New("command must start with curl")
	}
	r := &Request{Headers: map[string]string{}}
	var rawURL, method string
	var data []string
	var getMode, head bool
	redact := func(what string) { r.Redacted = append(r.Redacted, what) }
	warn := func(w string) { r.Warnings = append(r.Warnings, w) }
	apply := func(opt, val string) error {
		switch opt {
		case "-X", "--request":
			method = strings.ToUpper(val)
		case "-H", "--header":
			k, v, ok := strings.Cut(val, ":")
			if !ok {
				if strings.HasSuffix(val, ";") {
					return nil
				}
				return fmt.Errorf("invalid header %q", val)
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if k == "" {
				return errors.New("empty header name")
			}
			if sensitiveName.MatchString(k) {
				v = Redacted
				redact("header " + k)
			}
			r.Headers[k] = v
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii", "--data-urlencode":
			data = append(data, val)
		case "--json":
			data = append(data, val)
			r.Headers["Content-Type"] = "application/json"
		case "-u", "--user":
			redact("basic-auth credentials")
		case "-b", "--cookie":
			redact("cookies")
		case "-A", "--user-agent":
			r.Headers["User-Agent"] = val
		case "-e", "--referer":
			r.Headers["Referer"] = val
		case "--url":
			rawURL = val
		case "-x", "--proxy", "--resolve", "--connect-to", "-K", "--config", "-T", "--upload-file":
			return fmt.Errorf("option %s is not supported", opt)
		case "-F", "--form":
			warn("multipart form data is not supported and was ignored")
		case "-c", "--cookie-jar", "--cert", "--key", "-E":
			redact("client credential option " + opt)
		}
		return nil
	}
	for i := 1; i < len(toks); i++ {
		t := toks[i]
		switch {
		case strings.HasPrefix(t, "--"):
			opt, val, hasVal := strings.Cut(t, "=")
			if valueOpts[opt] {
				if !hasVal {
					if i+1 >= len(toks) {
						return nil, fmt.Errorf("option %s needs a value", opt)
					}
					i++
					val = toks[i]
				}
				if err := apply(opt, val); err != nil {
					return nil, err
				}
			} else if opt == "--get" {
				getMode = true
			} else if opt == "--head" {
				head = true
			}
		case strings.HasPrefix(t, "-") && len(t) > 1:
			for j := 1; j < len(t); j++ {
				opt := "-" + string(t[j])
				if valueOpts[opt] {
					val := t[j+1:]
					if val == "" {
						if i+1 >= len(toks) {
							return nil, fmt.Errorf("option %s needs a value", opt)
						}
						i++
						val = toks[i]
					}
					if err := apply(opt, val); err != nil {
						return nil, err
					}
					break
				}
				switch opt {
				case "-G":
					getMode = true
				case "-I":
					head = true
				}
			}
		default:
			if rawURL == "" {
				rawURL = t
			} else {
				warn("extra argument ignored: " + t)
			}
		}
	}
	if rawURL == "" {
		return nil, errors.New("no URL found")
	}
	if !strings.Contains(rawURL, "://") {
		rawURL = "http://" + rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("only http and https URLs are supported")
	}
	if u.User != nil {
		redact("credentials in URL")
		u.User = nil
	}
	q := u.Query()
	changed := false
	for k := range q {
		if sensitiveName.MatchString(k) {
			q.Set(k, Redacted)
			redact("query parameter " + k)
			changed = true
		}
	}
	body := strings.Join(data, "&")
	if getMode && body != "" {
		u.RawQuery = joinQuery(u.RawQuery, body)
		q = u.Query()
		for k := range q {
			if sensitiveName.MatchString(k) {
				q.Set(k, Redacted)
				changed = true
			}
		}
		body = ""
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	switch {
	case method != "":
	case head:
		method = "HEAD"
	case body != "":
		method = "POST"
	default:
		method = "GET"
	}
	r.Method, r.URL = method, u.String()
	r.Body = redactBody(body, r)
	if len(r.Body) > 64*1024 {
		return nil, errors.New("request body is too large")
	}
	return r, nil
}

func joinQuery(a, b string) string {
	if a == "" {
		return b
	}
	return a + "&" + b
}

func redactBody(b string, r *Request) string {
	if b == "" {
		return ""
	}
	var v any
	if json.Unmarshal([]byte(b), &v) == nil {
		n := 0
		v = redactTree(v, &n)
		if n > 0 {
			r.Redacted = append(r.Redacted, fmt.Sprintf("%d body field(s)", n))
		}
		out, _ := json.Marshal(v)
		return string(out)
	}
	n := 0
	out := sensitiveInline.ReplaceAllStringFunc(b, func(m string) string {
		n++
		g := sensitiveInline.FindStringSubmatch(m)
		return g[1] + Redacted
	})
	if n > 0 {
		r.Redacted = append(r.Redacted, fmt.Sprintf("%d body field(s)", n))
	}
	return out
}

// redactTree masks values of sensitive keys, counting masked fields.
func redactTree(v any, n *int) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if sensitiveName.MatchString(k) {
				t[k] = Redacted
				*n++
			} else {
				t[k] = redactTree(x, n)
			}
		}
	case []any:
		for i := range t {
			t[i] = redactTree(t[i], n)
		}
	}
	return v
}

// Approval decides whether the application may itself fetch a request.
// Only GET/HEAD to the built-in demo endpoints are fetched, and they run
// in-process; no outbound network connection is ever made.
func Approved(r *Request, selfHost string) (bool, string) {
	if r.Method != "GET" && r.Method != "HEAD" {
		return false, "Only GET and HEAD requests can be fetched; state-changing methods are never repeated automatically."
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return false, "Invalid URL."
	}
	h := strings.ToLower(u.Hostname())
	ok := h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "godiff-studio.onrender.com" || (selfHost != "" && h == strings.ToLower(selfHost))
	if !ok || !isDemoPath(u.Path) {
		return false, "This endpoint is not an approved demo endpoint. Run the request in your own authorized environment and import the response."
	}
	return true, ""
}

func isDemoPath(p string) bool {
	return p == "/api/demo/v1" || p == "/api/demo/v2" || p == "/api/demo/live"
}
