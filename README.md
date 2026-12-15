# gobrapls

`gobrapls` is a command-line tool and language server for formally verifying Go code with [Gobra](https://github.com/viperproject/gobra). Write contracts in Go comments or in companion `.gobra` files.

- [Command line](#command-line) — verify a file, a package or a directory tree.
- [Zed](#zed) — highlight annotations, check packages on save, inspect contracts and navigate between declarations and uses.
- [Project-local specifications](#project-local-specifications) — describe the guarantees of external packages without modifying their source code.

## Installation on macOS

On Apple Silicon and Intel Macs, use Go 1.26.5 or later and [Mage](https://magefile.org/) to build `gobrapls`. The installer uses [Homebrew](https://brew.sh/) for Java.

Add `~/.local/bin` to your `PATH` and run these commands from the repository root.

```nu
mage install
gobrapls install
```

- `mage install` builds `gobrapls` and copies it to `~/.local/bin/gobrapls`.
- `gobrapls install` sets up `openjdk@21` and installs the [GobraTools v3.1.2 pre-release](https://github.com/viperproject/gobra-ide/releases/tag/v3.1.2) for your architecture at `~/.local/share/gobra`. It reuses working installations.

Both the CLI and the language server use `go` from `PATH` to locate packages and modules. GobraTools includes the Scala compiler for editor navigation.

## Command line

From the repository root, verify the [example package](internal/example).

```nu
gobrapls check ./internal/example
```

A successful check prints `Verified package example` followed by the package directory. One of the contracts Gobra checks is [`Connection.Close`](internal/example/example.go). It requires an open connection and guarantees that it is closed on return.

```go
// @ preserves conn != nil && acc(&conn.open)
// @ requires conn.open == true
// @ ensures conn.open == false
func (conn *Connection) Close() {
	conn.open = false
}
```

Without the assignment, Gobra reports that it cannot prove the `ensures` clause.

| Command | Scope |
|---|---|
| `gobrapls check` | The current directory. |
| `gobrapls check ./internal/example` | A specific directory. |
| `gobrapls check ./internal/example/example.go` | One `.go` or `.gobra` file, including a test file. No marker required. |
| `gobrapls check ./...` | Marked packages in the current directory and its descendants. |
| `gobrapls check ./internal/...` | Marked packages under `internal/`. |

### Selecting files with `// +gobra`

Use `// +gobra` to choose which files to verify together. Put the marker on its own line before `package` in every selected file, including `.gobra` companions and [imported specifications](#project-local-specifications).

```go
// +gobra

package example
```

A directory check includes all non-test sources by default. Once a non-test file has the marker, only marked files are eligible.

Recursive checks always require markers. They skip tests, `vendor`, `testdata`, nested modules and names beginning with `.` or `_`.

`gobrapls` groups marked files by directory and package name. A package can consist entirely of `.gobra` files. Go build constraints apply with the `gobra` tag enabled, so `//go:build !gobra` excludes a file.

For marked packages, the CLI lists each verified package and warns on stderr about annotated files missing the marker and marked files excluded by build constraints. `check` exits with a nonzero status on the first failure or when a recursive or marked directory check finds no eligible files.

## Zed

The [Zed extension](editors/zed) recognizes `.gobra` files automatically. Go projects opt in to annotation support through their language server settings.

1. Press `Cmd-Shift-P`, run `zed: install dev extension` and select `editors/zed` from this checkout. Keep the directory available to Zed. On first install, Zed downloads and builds the Tree-sitter grammar.
2. In your Go project, run `zed: open project settings file` and merge these settings into `.zed/settings.json`.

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

Placing `gobrapls` after `gopls` gives Gobra highlighting priority inside `//@ …`, `// @ …` and `/*@ … @*/` annotations. The `combined` setting keeps Go syntax highlighting visible.

### Verification and navigation

Saving a source file checks its package using the directory rules above. Saving a test file includes the other sources and tests in the same directory and package.

The extension provides navigation for functions, methods and predicates in `.gobra` files and Go annotations. `gopls` handles ordinary Go code.

| Action | Result |
|---|---|
| Hover | Shows the signature and contract. |
| Go to Definition | Opens the declaration in a source file or imported specification. |
| Find All References | Lists uses in the checked package. For shared specifications, it searches the most recently indexed package that uses the declaration. |

Navigation requires a saved, type-checked package. A failed proof still allows navigation. Unsaved edits hide results for affected packages. After changing a specification, save a file in the importing package to refresh its results.

### Troubleshooting

The extension runs `gobrapls` without arguments to start the language server over stdio. To inspect errors, run `dev: open language server logs` and select `gobrapls`.

- If the executable is missing, check the project's `PATH` and `~/.local/bin/gobrapls`. Zed searches in that order.
- If a global `full` setting hides Tree-sitter highlighting in `.gobra` files, set `languages.Gobra.semantic_tokens` to `combined`.
- If a particular identifier has no navigation result, Gobra may have moved it while translating a Go annotation.
- If GobraTools cannot start the navigation service, `gobrapls` logs a warning and starts the standard server with verification and highlighting.

## Project-local specifications

Create a `specs/` directory next to `go.mod` and mirror each package's import path inside it. For example, declare the contracts for `example.org/lib/queue` in `specs/example.org/lib/queue/queue.gobra` with `package queue`.

`gobrapls` adds the module root and then `specs/` to Gobra's import paths. Gobra uses the first matching directory. When running Gobra directly from the module root, include `specs` in its `-I` paths.

| Check | How Gobra selects imported files |
|---|---|
| Marked packages on the CLI | `-o` selects files by `// +gobra` alone. Even a file with `//go:build !gobra` is included if marked. |
| Single files and unmarked directories on the CLI | Gobra uses its default import rules. |
| Verification in Zed with GobraTools v3.1.2 | Gobra loads the entire imported package. Keep unsupported Go code out of specification directories. |

The examples in [`specs/fmt`](specs/fmt) and [`specs/sync`](specs/sync) provide contracts for standard library packages. The `sync` specifications adapt GobraTools' mutex and wait group stubs. In [`ExampleConnection_Run`](internal/example/example_test.go), the [`sync.Task` contract](specs/sync/go.gobra) lets Gobra prove that the caller regains ownership of the connection after a single `WaitGroup.Go` call followed by `Wait`.

## Managing GobraTools

`gobrapls` checks for updates only on request. Zed picks up changes to GobraTools when the language server restarts.

| Command | Effect |
|---|---|
| `gobrapls install --nightly` | Set up Java and install the latest nightly on a fresh machine. |
| `gobrapls update` | Upgrade to a newer numbered release, including pre-releases. |
| `gobrapls update --nightly` | Upgrade to a newer nightly build. |
| `gobrapls install --reinstall` | Replace the current bundle with the pinned version, even if this downgrades it. Add `--nightly` to force the latest nightly. |
| `gobrapls uninstall` | Remove managed GobraTools, restore any backed-up manual installation and remove Java only if `gobrapls` installed it. |

`update` only changes GobraTools. The choice of channel applies to a single command. When switching channels, `gobrapls` compares the nightly's UTC timestamp with the numbered release's publication time to the minute. If no newer build is available, `update` succeeds without changing the installation.

The installer checks the SHA-256 digest of each archive from [Gobra-IDE releases](https://github.com/viperproject/gobra-ide/releases). For a manual installation, `gobrapls install --reinstall` backs up the original and enables managed updates.

The [`sync.Task` specification](specs/sync/go.gobra) targets the pinned release. Nightly builds that use `spec` for closure contracts require `spec Task` in place of `func Task`.
