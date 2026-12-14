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

	var reinstall bool
	var target string

	return flags.Run(
		ctx,
		flags.Cmd().Help("run LSP").Action(lspServe),
		flags.Cmd("check").Args(flags.Path(&target, "path", "directory, .go or .gobra file, or ./... for packages marked // +gobra", ".")).
			Help("verify a file, package or subtree (defaults to the current directory)").
			Action(func(ctx context.Context) error {
				return runCheck(ctx, target)
			}),
		flags.Cmd("install").Flags(flags.Flag(&reinstall, "reinstall", "force install")).
			Help("install dependencies (Java, GobraTools)").
			Action(func(ctx context.Context) error {
				return runInstall(ctx, reinstall)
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

func runInstall(ctx context.Context, reinstall bool) error {
	already, err := install.Install(ctx, reinstall)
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

func runUninstall(ctx context.Context) error {
	if err := install.Uninstall(ctx); err != nil {
		return fmt.Errorf("uninstallation failed: %w", err)
	}
	fmt.Fprintf(os.Stderr, "🧹 GobraTools uninstalled")
	return nil
}
