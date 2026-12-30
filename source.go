package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"os"
	"strings"
	"unicode/utf16"
)

type position struct{ Line, Character int }
type span struct{ Start, End position }
type documents map[string]string

// Both Zed and gopls use zero-based lines and UTF-16 code units.
func offset(text string, p position) int {
	if p.Line < 0 || p.Character < 0 {
		return -1
	}
	start := 0
	for range p.Line {
		n := strings.IndexByte(text[start:], '\n')
		if n < 0 {
			return -1
		}
		start += n + 1
	}
	for i, r := range text[start:] {
		if p.Character == 0 {
			return start + i
		}
		if r == '\n' || p.Character < 0 {
			return -1
		}
		p.Character -= utf16.RuneLen(r)
	}
	if p.Character == 0 {
		return len(text)
	}
	return -1
}

func (docs documents) update(m message) {
	var p struct {
		TextDocument   struct{ URI, Text string }
		ContentChanges []struct {
			Range *span
			Text  string
		}
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	uri := p.TextDocument.URI
	if !strings.HasSuffix(uri, ".go") {
		return
	}
	switch m.Method {
	case "textDocument/didOpen":
		docs[uri] = p.TextDocument.Text
	case "textDocument/didClose":
		delete(docs, uri)
	case "textDocument/didChange":
		text, ok := docs[uri]
		for _, c := range p.ContentChanges {
			if c.Range == nil {
				text, ok = c.Text, true
				continue
			}
			if !ok {
				return
			}
			a, b := offset(text, c.Range.Start), offset(text, c.Range.End)
			if a < 0 || b < a {
				delete(docs, uri)
				return
			}
			text = text[:a] + c.Text + text[b:]
		}
		if ok {
			docs[uri] = text
		}
	}
}

func (docs documents) source(result json.RawMessage) string {
	var locations []struct {
		URI   string
		Range span
	}
	if json.Unmarshal(result, &locations) != nil || len(locations) != 1 {
		return ""
	}
	loc := locations[0]
	u, err := url.Parse(loc.URI)
	if err != nil || u.Scheme != "file" || u.Host != "" || !strings.HasSuffix(u.Path, ".go") {
		return ""
	}
	text, ok := docs[loc.URI]
	if !ok {
		info, err := os.Stat(u.Path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
			return ""
		}
		data, err := os.ReadFile(u.Path)
		if err != nil {
			return ""
		}
		text = string(data)
	}
	at := offset(text, loc.Range.Start)
	if at < 0 {
		return ""
	}
	fs := token.NewFileSet()
	file, _ := parser.ParseFile(fs, u.Path, text, parser.SkipObjectResolution)
	if file == nil {
		return ""
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !fn.Body.Rbrace.IsValid() || fs.PositionFor(fn.Name.Pos(), false).Offset != at {
			continue
		}
		start, end := fs.PositionFor(fn.Pos(), false).Offset, fs.PositionFor(fn.End(), false).Offset
		if start >= 0 && end > start && end <= len(text) {
			return text[start:end]
		}
	}
	return ""
}

// Keep gopls documentation, range, and specialized generic signatures.
func enrich(raw []byte, src string) []byte {
	if src == "" {
		return raw
	}
	var resp map[string]json.RawMessage
	var result map[string]json.RawMessage
	var content map[string]string
	if json.Unmarshal(raw, &resp) != nil || json.Unmarshal(resp["result"], &result) != nil || json.Unmarshal(result["contents"], &content) != nil || content == nil {
		return raw
	}
	v := content["value"]
	if content["kind"] == "markdown" {
		fence := "```"
		for strings.Contains(src, fence) {
			fence += "`"
		}
		code := fence + "go\n" + src + "\n" + fence
		sig, rest, ok := strings.Cut(strings.TrimPrefix(v, "```go\n"), "\n```")
		if ok && strings.HasPrefix(v, "```go\n") {
			if !strings.HasPrefix(src, sig+" {") {
				code = "```go\n" + sig + "\n```\n\n" + code
			}
			v = code + rest
		} else {
			v += "\n\n" + code
		}
	} else {
		v += "\n\n" + src
	}
	content["value"] = v
	result["contents"], _ = json.Marshal(content)
	resp["result"], _ = json.Marshal(result)
	out, _ := json.Marshal(resp)
	return out
}
