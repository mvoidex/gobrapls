## Installation

```nu
mage install
```

## Usage

Run `gobrapls install` once to install GobraTools and Java. The Mage target installs the `gobrapls` executable in `~/.local/bin`.

### Zed

1. Open the command palette with `Cmd-Shift-P`, run `zed: install dev extension`, and select the [editors/zed](editors/zed) directory from this checkout. Keep that directory available to Zed. It contains the compiled extension.
2. Open the Go project you want to verify. Run `zed: open project settings file` and add `gobrapls` to the Go language servers in `.zed/settings.json`. If you already have a list, add `gobrapls` to it.

   ```json
   {
     "languages": {
       "Go": {
         "language_servers": ["gopls", "gobrapls", "..."]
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

Files ending in `.gobra` use the Gobra server automatically. The extension finds the executable on the worktree's `PATH` or at `~/.local/bin/gobrapls`. To inspect startup errors and diagnostics, run `dev: open language server logs` and select `gobrapls`.

### Project-local Gobra specifications

If `specs/` exists next to the nearest `go.mod`, `gobrapls` adds it to Gobra's import roots. For a CLI verification, pass `-I specs` from the module root. Gobra selects an entire package from the first matching directory; local specs are not merged with the built-in ones.

[`specs/sync`](specs/sync) includes the `mutex.gobra` and `waitgroup.gobra` stubs from GobraTools v3.1.2 and adds a trusted specification for `sync.WaitGroup.Go`. It models one `Go` followed by `Wait`, not multiple concurrent submissions. See [`ExampleConnection_Run`](internal/example/example_test.go) for the callback proof and resource transfer.
