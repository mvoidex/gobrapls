## Installation

```nu
mage install
```

## Usage

The Mage target installs the `gobrapls` executable in `~/.local/bin`. Both the CLI and the language server use `go` from `PATH` to locate the module and its sources.

### GobraTools on macOS

Run `gobrapls install` once to provision Java through Homebrew and install GobraTools for Apple Silicon or Intel. Use `gobrapls install --nightly` to start with a nightly build.

| Command | Behavior |
|---|---|
| `gobrapls install` | Keep a working installation or install the pinned [GobraTools v3.1.2 pre-release](https://github.com/viperproject/gobra-ide/releases/tag/v3.1.2). |
| `gobrapls update` | Look for a newer numbered release (`vX.Y.Z`), including previews. |
| `gobrapls update --nightly` | Look for a newer nightly build (`v-YYYY-MM-DD-HHMM`). |
| `gobrapls install --reinstall` | Force a fresh copy of the pin, including a deliberate rollback. Add `--nightly` to force the latest nightly instead. |
| `gobrapls uninstall` | Remove managed tools, restore a backed-up manual installation and remove Java if installed by `gobrapls`. |

`update` only changes GobraTools. It leaves Java and the `gobrapls` executable alone. The channel is chosen per command. Numbered releases are compared numerically, nightlies by their UTC tags. When switching channels, the nightly timestamp is compared with the numbered release's publication time to the minute. An equal or older candidate leaves the current version in place and exits successfully. Checks and editor startup never look for updates.

Archives come from [Gobra-IDE releases](https://github.com/viperproject/gobra-ide/releases). The installer checks the SHA-256 digest before unpacking. A manual installation at `~/.local/share/gobra` is preserved by default. To switch it to managed updates, run `gobrapls install --reinstall` once.

Restart the language server in Zed after replacing the tools. The December 14, 2026 nightly requires `spec Task` for the callback contract in [`specs/sync/go.gobra`](specs/sync/go.gobra). Use the pinned version to verify this repository's `func Task` declaration.

### Command line

```nu
gobrapls check
gobrapls check ./internal/example
gobrapls check ./internal/example/example.go
gobrapls check ./...
gobrapls check ./internal/...
```

`check` defaults to the current directory. A path to a `.go` or `.gobra` file verifies just that file, including an explicit `_test.go` or `_test.gobra` file. A directory without markers selects its non-test sources.

### Recursive verification

Put `// +gobra` on its own line in each source you want to verify, including companion `.gobra` files and imported specifications. Place the marker before the package declaration.

```go
// +gobra

package example
```

`gobrapls check ./...` checks marked packages in the current directory and its descendants. Use `gobrapls check ./internal/...` to limit the search to one subtree. Each directory and package name forms a separate verification, including packages made up entirely of `.gobra` files.

For each package it checks directly, `gobrapls` selects files with the `gobra` build tag active. This excludes files with `//go:build !gobra`. Discovery skips tests, `vendor`, nested modules, `testdata` and names starting with `.` or `_`. A direct directory check uses the same selection when it finds a non-test marker, even if build constraints exclude every marked file.

The CLI reports each verified package and warns on stderr about missing markers on annotated sources and build exclusions. It exits with a nonzero status on the first failure or when a recursive or marked directory check finds no eligible files.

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

Saving a non-test file uses the same marker and build rules as a directory check for that package. Saving a test file verifies it together with the other sources and tests that share its directory and package name. The extension finds the executable on the worktree's `PATH` or at `~/.local/bin/gobrapls`. To inspect startup errors and diagnostics, run `dev: open language server logs` and select `gobrapls`.

#### Navigating Gobra code

After upgrading `gobrapls` with `mage install`, restart the language server in Zed. Save a source file and wait for its package check to finish. In `.gobra` files and Go annotations you can hover over a function, method or predicate to see its signature and contracts, go to its definition, or find its references in the checked package. Ordinary Go positions stay with `gopls`.

Try saving [example_test.go](internal/example/example_test.go) with the pinned tools. Go to the definition of `sync.Task` in the proof to open [its specification](specs/sync/go.gobra). Find references on the `openConn` declaration to see the seven uses in that package.

Navigation works after a failed proof if the package still type-checks. Unsaved edits hide results for affected packages. After changing an imported specification, save a file in the importing package to refresh its results. For a shared specification, references come from the most recently indexed package that uses the declaration. Gobra rewrites Go annotations before parsing, so an identifier moved by a rewrite may have no matching editor position.

The binary includes a small Scala service compiled at server startup by GobraTools. This adds startup time and needs no separate Scala installation. If the installed tools cannot launch the service, `gobrapls` logs a warning and starts the standard server with verification and highlighting.

### Project-local Gobra specifications

If `specs/` exists next to the nearest `go.mod`, `gobrapls` adds it to Gobra's import roots. For example, put declarations for `example.org/lib/queue` under `specs/example.org/lib/queue/` in `.gobra` files with the library's package name. When invoking Gobra directly, add `specs` to the `-I` paths from the module root (or use an absolute path).

Gobra uses the first matching directory for each import. For marked packages the CLI passes `-o` to Gobra, which filters files in that directory by `// +gobra` alone. Leave the marker off files that should be excluded from an import, even if they have `//go:build !gobra`. Single-file checks and unmarked directory checks use the default import rules.

The GobraTools v3.1.2 language server loads the entire imported package. Keep unsupported Go code out of imported specification directories for verification in Zed.

[`specs/sync`](specs/sync) adapts the `mutex.gobra` and `waitgroup.gobra` stubs from GobraTools v3.1.2. The pure methods `LockInv` and `WaitMode` require any positive share of their respective predicates. The trusted specification for `sync.WaitGroup.Go` models a single `Go` followed by `Wait`. See [`ExampleConnection_Run`](internal/example/example_test.go) for the callback proof and resource transfer.
