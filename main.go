// gopls-hover relays stdio LSP to one unmodified gopls. Only function
// hovers need a second request; all other responses pass through verbatim.
package main

import (
	"bufio"
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Prefer the newest release in the user's normal Go and Zed locations.
func serverPath() string {
	home, _ := os.UserHomeDir()
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local/share")
	}
	paths, _ := filepath.Glob(filepath.Join(data, "zed/languages/gopls/gopls_*_go_*"))
	paths = append(paths, filepath.Join(home, "go/bin/gopls"))
	if path, err := exec.LookPath("gopls"); err == nil {
		paths = append(paths, path)
	}
	var best string
	var version [3]int
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			continue
		}
		if _, err := exec.LookPath(path); err != nil {
			continue
		}
		info, err := buildinfo.ReadFile(path)
		if err != nil || info.Main.Path != "golang.org/x/tools/gopls" {
			continue
		}
		var v [3]int
		fmt.Sscanf(info.Main.Version, "v%d.%d.%d", &v[0], &v[1], &v[2])
		if best == "" || slices.Compare(v[:], version[:]) >= 0 {
			best, version = path, v
		}
	}
	return best
}

func readFrames(r io.Reader, out chan<- []byte) {
	defer close(out)
	br := bufio.NewReader(r)
	headers := textproto.NewReader(br)
	for {
		h, err := headers.ReadMIMEHeader()
		if err != nil {
			return
		}
		n, err := strconv.Atoi(h.Get("Content-Length"))
		if err != nil || n <= 0 || n > 256<<20 {
			return
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(br, body); err != nil {
			return
		}
		out <- body
	}
}

func send(w io.Writer, body []byte) {
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		log.Fatal(err)
	}
	if _, err := w.Write(body); err != nil {
		log.Fatal(err)
	}
}

type message struct {
	Method             string
	ID, Params, Result json.RawMessage
}

type pending struct {
	id       string
	original []byte
	deadline time.Time
}

func relay(client, server <-chan []byte, toClient, toServer io.Writer) {
	docs := documents{}
	hovers := map[string]json.RawMessage{}
	waiting := map[string]pending{}
	var seq uint64
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case raw, ok := <-client:
			if !ok {
				return
			}
			var m message
			json.Unmarshal(raw, &m)
			switch m.Method {
			case "textDocument/didOpen", "textDocument/didChange", "textDocument/didClose":
				docs.update(m)
			case "textDocument/hover":
				hovers[string(m.ID)] = m.Params
			case "$/cancelRequest":
				var cancel struct{ ID json.RawMessage }
				json.Unmarshal(m.Params, &cancel)
				delete(hovers, string(cancel.ID))
				for key, p := range waiting {
					if p.id == string(cancel.ID) {
						send(toClient, p.original)
						delete(waiting, key)
					}
				}
			}
			send(toServer, raw)
		case raw, ok := <-server:
			if !ok {
				return
			}
			var m message
			json.Unmarshal(raw, &m)
			id := string(m.ID)
			if m.Method == "" && strings.HasPrefix(id, `"gopls-hover:`) {
				if p, ok := waiting[id]; ok {
					delete(waiting, id)
					send(toClient, enrich(p.original, docs.source(m.Result)))
				}
				continue // including late replies to cancelled requests
			}
			if params, ok := hovers[id]; ok && m.Method == "" {
				delete(hovers, id)
				var hover struct{ Contents struct{ Value string } }
				json.Unmarshal(m.Result, &hover)
				text := strings.TrimSpace(strings.TrimPrefix(hover.Contents.Value, "```go\n"))
				if strings.HasPrefix(text, "func ") {
					seq++
					key := fmt.Sprintf(`"gopls-hover:%d"`, seq)
					waiting[key] = pending{id, raw, time.Now().Add(time.Second)}
					send(toServer, fmt.Appendf(nil, `{"jsonrpc":"2.0","id":%s,"method":"textDocument/definition","params":%s}`, key, params))
					continue
				}
			}
			send(toClient, raw)
		case now := <-tick.C:
			for key, p := range waiting {
				if now.After(p.deadline) {
					send(toClient, p.original)
					delete(waiting, key)
				}
			}
		}
	}
}

// Editors may probe the executable before opening an LSP session. Those
// commands produce ordinary text or JSON, not Content-Length frames.
func isCLI(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "version", "help", "api-json", "licenses", "-h", "-help", "--help":
			return true
		}
	}
	return len(args) > 0 && !strings.HasPrefix(args[0], "-") && args[0] != "serve"
}

func main() {
	path := serverPath()
	if path == "" {
		log.Fatal("gopls not found in Zed cache, ~/go/bin or PATH")
	}
	cmd := exec.Command(path, os.Args[1:]...)
	cmd.Stderr = os.Stderr
	if isCLI(os.Args[1:]) {
		cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
		if err := cmd.Run(); err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				os.Exit(exit.ExitCode())
			}
			log.Fatal(err)
		}
		return
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		log.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		log.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}
	client, server := make(chan []byte), make(chan []byte)
	go readFrames(os.Stdin, client)
	go readFrames(out, server)
	relay(client, server, os.Stdout, in)
	in.Close()
	out.Close()
	if err := cmd.Wait(); err != nil {
		log.Fatal(err)
	}
}
