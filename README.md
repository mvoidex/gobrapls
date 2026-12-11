## Installation

```nu
mage install
```

## Usage

Run `gobrapls install` once to install GobraTools and Java. The Mage target installs the `gobrapls` executable in `~/.local/bin`. Both the CLI and the language server use `go` from `PATH` to locate the module and its sources.

### Command line

```nu
gobrapls check
gobrapls check ./internal/example
gobrapls check ./internal/example/example.go
```

`check` runs Gobra once and prints its diagnostics. The exit code is zero on success and nonzero on failure. It uses the Java, Gobra and Z3 installed by `gobrapls install`.

A directory selects the package's non-test sources. The default is the current directory. A path to a `.go` or `.gobra` file verifies just that file, including when the filename ends in `_test.go` or `_test.gobra`. Imports use the module root and its `specs/` directory in both cases.

### Zed

1. Open the command palette with `Cmd-Shift-P`, run `zed: install dev extension`, and select the [editors/zed](editors/zed) directory from this checkout. Keep that directory available to Zed. It contains the compiled LSP adapter. Zed downloads and builds the pinned Tree-sitter grammar on first install, fetching its WASI SDK as needed.
2. Open the Go project you want to verify. Run `zed: open project settings file` and add `gobrapls` after `gopls` in the Go language servers in `.zed/settings.json`. This gives Gobra tokens priority inside annotations when both servers highlight a comment. Use `combined` semantic tokens for Go to overlay annotation highlighting on Go syntax.

   ```json
   {
     "languages": {
       "Go": {
         "language_servers": ["gopls", "gobrapls", "..."],
         "semantic_tokens": "combined"
       }
     }
   }
   ```

3. Save an annotated `.go` file to verify its package. For example, add this function to a Go file in a package you use for testing. Gobra reports a failed assertion on save. Change `false` to `true` and save again to clear it.

   ```go
   func checkGobra() {
       //@ assert false
   }
   ```

Files ending in `.gobra` use Tree-sitter highlighting and the Gobra server automatically. In `.go` files, `gobrapls` highlights individual tokens inside `//@ …`, `// @ …` and `/*@ … @*/` as you type. If a global `full` semantic token setting hides the colors in `.gobra`, set `languages.Gobra.semantic_tokens` to `combined` to keep Tree-sitter highlighting active.

Saving a test file verifies it together with the other sources and tests that share its directory and package name. The extension finds the executable on the worktree's `PATH` or at `~/.local/bin/gobrapls`. To inspect startup errors and diagnostics, run `dev: open language server logs` and select `gobrapls`.

### Project-local Gobra specifications

If `specs/` exists next to the nearest `go.mod`, `gobrapls` adds it to Gobra's import roots. For example, put declarations for `example.org/lib/queue` under `specs/example.org/lib/queue/` in `.gobra` files with the library's package name. When invoking Gobra directly, add `specs` to the `-I` paths from the module root (or use an absolute path). Gobra loads the whole imported package from the first matching directory.

[`specs/sync`](specs/sync) includes the `mutex.gobra` and `waitgroup.gobra` stubs from GobraTools v3.1.2 and adds a trusted specification for `sync.WaitGroup.Go`. It models one `Go` followed by `Wait`, not multiple concurrent submissions. See [`ExampleConnection_Run`](internal/example/example_test.go) for the callback proof and resource transfer.
