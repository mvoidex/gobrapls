// Command gobrapls runs the Gobra language server and manages its dependencies.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"gobrapls/internal/flags"
	"gobrapls/internal/gobra"
	"gobrapls/internal/install"
	"gobrapls/internal/relay"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "❌ %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	signal.Ignore(syscall.SIGPIPE) // If the editor closes its pipe, let the write fail so Run can stop the JVM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var opts install.Options
	nightly := flags.Flag(&opts.Nightly, "nightly", "use the latest GobraTools nightly")
	reinstall := flags.Flag(&opts.Reinstall, "reinstall", "force GobraTools replacement")
	var target string

	return flags.Run(
		ctx,
		flags.Cmd().Help("run LSP").Action(lspServe),
		flags.Cmd("check").Args(flags.Path(&target, "path", "directory, .go or .gobra file, or ./... for packages marked // +gobra", ".")).
			Help("verify a file, package or subtree (defaults to the current directory)").
			Action(func(ctx context.Context) error {
				return runCheck(ctx, target)
			}),
		flags.Cmd("install").Flags(nightly, reinstall).
			Help("install dependencies (Java, GobraTools)").
			Action(func(ctx context.Context) error {
				return runInstall(ctx, opts)
			}),
		flags.Cmd("update").Flags(nightly).
			Help("update GobraTools to the latest numbered release, including previews").
			Action(func(ctx context.Context) error {
				return runUpdate(ctx, opts.Nightly)
			}),
		flags.Cmd("uninstall").Help("remove dependencies").Action(runUninstall),
	)
}

func runCheck(ctx context.Context, target string) error {
	tools, err := install.Locate()
	if err != nil {
		return err
	}
	return gobra.Check(ctx, tools, target)
}

func lspServe(ctx context.Context) error {
	tools, err := install.Locate()
	if err != nil {
		return fmt.Errorf("unable to locate GobraTools: %w", err)
	}
	return relay.Run(ctx, tools)
}

func runInstall(ctx context.Context, opts install.Options) error {
	already, err := install.Install(ctx, opts)
	if err != nil {
		return fmt.Errorf("installation failed: %w", err)
	}

	if already {
		fmt.Println("⏩ GobraTools and Java are already installed.")
		return nil
	}
	fmt.Println("✅ GobraTools and Java installed.")
	return nil
}

func runUpdate(ctx context.Context, nightly bool) error {
	result, err := install.Update(ctx, nightly)
	if err != nil {
		return fmt.Errorf("update failed: %w", err)
	}
	if result.Previous == result.Current {
		fmt.Printf("⏩ No newer GobraTools available. Keeping %s.\n", result.Current)
		return nil
	}
	fmt.Printf("✅ GobraTools updated from %s to %s.\n", result.Previous, result.Current)
	return nil
}

func runUninstall(ctx context.Context) error {
	if err := install.Uninstall(ctx); err != nil {
		return fmt.Errorf("uninstallation failed: %w", err)
	}
	fmt.Fprintf(os.Stderr, "🧹 GobraTools uninstalled")
	return nil
}
