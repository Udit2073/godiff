package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/Udit2073/godiff/internal/diff"
	"github.com/Udit2073/godiff/internal/report"
	"github.com/Udit2073/godiff/internal/server"
	"github.com/Udit2073/godiff/internal/tree"
	"os"
)

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: godiff compare|dir|hash|snapshot|verify|serve [options]")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	format := f.String("format", "text", "text, json or html")
	ignore := f.Bool("ignore-space", false, "normalize text whitespace")
	color := f.Bool("color", false, "ANSI colors")
	addr := f.String("addr", "", "server address (default: 0.0.0.0:$PORT if PORT is set, else 127.0.0.1:8080)")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	p := f.Args()
	if *format != "text" && *format != "json" && *format != "html" {
		return fmt.Errorf("invalid format")
	}
	switch args[0] {
	case "compare":
		if len(p) != 2 {
			return fmt.Errorf("provide two files")
		}
		a, e := diff.Read(p[0], *ignore)
		if e != nil {
			return e
		}
		b, e := diff.Read(p[1], *ignore)
		if e != nil {
			return e
		}
		v, e := diff.Compare(a, b)
		if e != nil {
			return e
		}
		if *format != "text" {
			return report.Write(os.Stdout, *format, v)
		}
		counts := map[string]int{}
		for _, c := range v {
			counts[c.Type]++
			prefix, ansi := " ", ""
			if c.Type == "added" {
				prefix, ansi = "+", "\x1b[32m"
			}
			if c.Type == "deleted" {
				prefix, ansi = "-", "\x1b[31m"
			}
			if *color && ansi != "" {
				fmt.Printf("%s%s %s\x1b[0m\n", ansi, prefix, c.Text)
			} else {
				fmt.Println(prefix, c.Text)
			}
		}
		fmt.Printf("%d added, %d deleted, %d unchanged\n", counts["added"], counts["deleted"], counts["unchanged"])
	case "dir", "verify":
		if len(p) != 2 {
			return fmt.Errorf("provide two paths")
		}
		var a map[string]string
		var e error
		if args[0] == "verify" {
			var b []byte
			b, e = os.ReadFile(p[0])
			if e == nil {
				e = json.Unmarshal(b, &a)
			}
		} else {
			a, e = tree.Snapshot(p[0])
		}
		if e != nil {
			return e
		}
		b, e := tree.Snapshot(p[1])
		if e != nil {
			return e
		}
		return report.Write(os.Stdout, *format, tree.Compare(a, b))
	case "hash":
		if len(p) != 1 {
			return fmt.Errorf("provide file")
		}
		h, e := tree.Hash(p[0])
		if e != nil {
			return e
		}
		fmt.Println(h)
	case "snapshot":
		if len(p) != 1 {
			return fmt.Errorf("provide directory")
		}
		v, e := tree.Snapshot(p[0])
		if e != nil {
			return e
		}
		return report.Write(os.Stdout, "json", v)
	case "serve":
		return server.Run(server.ResolveAddr(*addr, os.Getenv("PORT")))
	default:
		return fmt.Errorf("unknown command: %s", args[0])
	}
	return nil
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
