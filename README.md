# gopls-hover

See a Go function or method body in your editor's hover popup without jumping to another file. This is a local, dependency-free Go wrapper around an **unmodified** `gopls`, not a Zed extension.

![Hovering over slugify in main.go shows its Go implementation from slug.go and its doc comment without switching tabs.](docs/demo.gif)

*Illustration based on a real hover response from `gopls-hover`.*

## Install

You need Go 1.24 or newer and a separate installation of [`gopls`](https://go.dev/gopls/).

```sh
go install github.com/gubsky90/gopls-hover@latest
```

Go installs `gopls-hover` in `GOBIN`, or `$(go env GOPATH)/bin` if `GOBIN` is unset. To check the installation and print the absolute path for your editor:

```sh
bin=$(go env GOBIN)
bin=${bin:-$(go env GOPATH)/bin}
"$bin/gopls-hover" version
printf '%s\n' "$bin/gopls-hover"
```

`version` reports the version of the underlying `gopls`.

### Build from source

From the repository root:

```sh
go test ./...
go build -o gopls-hover .
./gopls-hover version
```

Keep the wrapper separate from `gopls`. It looks for a Go-built `gopls` on `PATH`, in `~/go/bin` and in Zed's Linux cache, and selects the highest numeric version it finds. If your editor normally downloads `gopls`, overriding the executable may disable its automatic updates. Update `gopls` independently and restart the language server.

## Zed

Merge this into `settings.json`, replacing the path with the absolute path to the executable:

```json
{
  "lsp": {
    "gopls": {
      "binary": {
        "path": "/absolute/path/to/gopls-hover",
        "arguments": ["-mode=stdio"]
      }
    }
  }
}
```

Restart the language server, then hover over a function call. For an optional keyboard shortcut, add this object to the array in `keymap.json`:

```json
{
  "context": "Editor && extension == go",
  "bindings": { "alt-z": "editor::Hover" }
}
```

To revert, remove the binary override and the optional keybinding, then restart the language server.

## VS Code

Install the official [Go extension](https://marketplace.visualstudio.com/items?itemName=golang.Go). In the Command Palette, run **Preferences: Open User Settings (JSON)** and merge in the following, replacing the path with the absolute path to the wrapper:

```json
{
  "go.alternateTools": {
    "gopls": "/absolute/path/to/gopls-hover"
  }
}
```

Run **Go: Restart Language Server** from the Command Palette, then hover over a function call in a `.go` file to see its implementation. Use **Go: Locate Configured Go Tools** to check which executable the extension is using. To revert, remove only the `gopls` entry from `go.alternateTools` and restart the language server.

## Other editors

The wrapper uses the Language Server Protocol over standard input/output. If your client lets you set the `gopls` command, point it at the wrapper instead and keep the Go language server settings. For example, in Neovim 0.11+ with an existing `gopls` configuration, set the command before enabling it:

```lua
vim.lsp.config('gopls', { cmd = { '/absolute/path/to/gopls-hover' } })
```

The Neovim example is illustrative. Protocol-level testing used Linux and `gopls` v0.25.0, not every editor. The wrapper expects local `file:` URIs, UTF-16 positions and standard `gopls` Markdown or plaintext hovers. In a remote workspace, run it alongside `gopls` where it can read the source files.

## How it works

For function hovers the wrapper requests `textDocument/definition` from the same server. It reads the declaration from open document buffers (including unsaved edits) or a local Go file and extracts the function using `go/parser`. It preserves documentation and specialized signatures. Missing bodies, ambiguous definitions and timed-out lookups fall back to the original hover. Interface methods without bodies do not trigger a search for implementations.

## License

[MIT](LICENSE)
