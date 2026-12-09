package report

import (
	"encoding/json"
	"html/template"
	"io"
)

func Write(w io.Writer, format string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	if format == "html" {
		t := template.Must(template.New("report").Parse(`<!doctype html><html><meta charset="utf-8"><title>GoDiff report</title><style>body{font:16px system-ui;margin:3rem;background:#f4f6fa}pre{background:white;padding:2rem;white-space:pre-wrap}</style><h1>GoDiff report</h1><pre>{{.}}</pre></html>`))
		return t.Execute(w, string(b))
	}
	_, e = w.Write(append(b, '\n'))
	return e
}
