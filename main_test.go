package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEditorProbes(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"-json", "version"}, {"version", "-json"}, {"api-json"}, {"help", "serve"}, {"-h"}} {
		if !isCLI(args) {
			t.Errorf("%q must bypass LSP framing", args)
		}
	}
	for _, args := range [][]string{nil, {"serve"}, {"-mode=stdio"}, {"-remote=auto", "serve"}, {"-mode", "stdio"}} {
		if isCLI(args) {
			t.Errorf("%q must use the LSP relay", args)
		}
	}
}

func TestUnsavedMethod(t *testing.T) {
	docs := documents{}
	docs.update(message{Method: "textDocument/didOpen", Params: json.RawMessage(`{"textDocument":{"uri":"file:///test.go","text":"package p\ntype T struct{}\nfunc (T) F() string { return \"😀x}\" }\nfunc G(){}"}}`)})
	docs.update(message{Method: "textDocument/didChange", Params: json.RawMessage(`{"textDocument":{"uri":"file:///test.go"},"contentChanges":[{"range":{"start":{"line":2,"character":32},"end":{"line":2,"character":33}},"text":"y"}]}`)})
	got := docs.source(json.RawMessage(`[{"uri":"file:///test.go","range":{"start":{"line":2,"character":9}}}]`))
	if got != `func (T) F() string { return "😀y}" }` {
		t.Fatalf("unexpected method: %q", got)
	}
}

func TestHover(t *testing.T) {
	raw := []byte("{\"jsonrpc\":\"2.0\",\"id\":42,\"result\":{\"contents\":{\"kind\":\"markdown\",\"value\":\"```go\\nfunc F()\\n```\\n\\nDocs\"},\"range\":{}}}")
	if string(enrich(raw, "")) != string(raw) {
		t.Fatal("missing source should leave the response alone")
	}
	var got struct {
		ID     int
		Result struct {
			Contents struct{ Value string }
			Range    json.RawMessage
		}
	}
	if err := json.Unmarshal(enrich(raw, "func F() { println(\"```\") }"), &got); err != nil {
		t.Fatal(err)
	}
	v := got.Result.Contents.Value
	if got.ID != 42 || got.Result.Range == nil || strings.Count(v, "func F()") != 1 || !strings.HasPrefix(v, "````go\n") || !strings.HasSuffix(v, "\n````\n\nDocs") {
		t.Fatalf("unexpected hover: %+v", got)
	}
}
