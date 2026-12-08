package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const formula = "openjdk@21"

// Keep the opt path across JDK patch upgrades and GUI launches with a different PATH.
type javaState struct {
	Brew  string `json:"brew"`
	Java  string `json:"java"`
	Owned bool   `json:"owned"`
}

func readJava(stateDir string) (javaState, error) {
	var state javaState
	b, err := os.ReadFile(filepath.Join(stateDir, "java.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(b, &state); err != nil {
		return state, err
	}
	if !filepath.IsAbs(state.Brew) || !filepath.IsAbs(state.Java) {
		return state, errors.New("invalid paths in java.json")
	}
	return state, nil
}

func saveJava(stateDir string, state javaState) error {
	f, err := os.CreateTemp(stateDir, ".java-*")
	if err != nil {
		return err
	}
	defer removeTemp(f.Name())
	err = json.NewEncoder(f).Encode(state)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(stateDir, "java.json"))
}

func brewInstalled(ctx context.Context, brew string) (bool, error) {
	// Without a formula argument an empty list is a success, so a failed brew
	// invocation can never be mistaken for an absent JDK.
	cmd := exec.CommandContext(ctx, brew, "list", "--formula", "--versions")
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("brew list: %w", err)
	}
	for line := range strings.SplitSeq(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == formula {
			return true, nil
		}
	}
	return false, nil
}

func runBrew(ctx context.Context, brew, action string) error {
	slog.Info("Running Homebrew", "action", action, "formula", formula)
	cmd := exec.CommandContext(ctx, brew, action, formula)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("brew %s %s: %w", action, formula, err)
	}
	return nil
}

func ensureJava(ctx context.Context, stateDir string, state javaState) (already bool, err error) {
	if state.Java != "" && checkFile(state.Java, true) == nil {
		return true, nil
	}
	if state.Brew == "" {
		state.Brew, err = exec.LookPath("brew")
		if err != nil {
			return false, errors.New("install Homebrew and run gobrapls install")
		}
		prefix := exec.CommandContext(ctx, state.Brew, "--prefix", formula)
		prefix.Stderr = os.Stderr
		output, err := prefix.Output()
		if err != nil {
			return false, fmt.Errorf("brew --prefix %s: %w", formula, err)
		}
		dir := strings.TrimSpace(string(output))
		if !filepath.IsAbs(dir) {
			return false, fmt.Errorf("unexpected Homebrew prefix %q", dir)
		}
		state.Java = filepath.Join(dir, "bin", "java")
	}
	present, err := brewInstalled(ctx, state.Brew)
	if err != nil {
		return false, err
	}
	state.Owned = state.Owned || !present
	// Record ownership before starting brew. An interrupted install can be
	// retried or uninstalled even if brew already finished installing Java.
	if err := saveJava(stateDir, state); err != nil {
		return false, err
	}
	switch {
	case !present:
		err = runBrew(ctx, state.Brew, "install")
	case checkFile(state.Java, true) != nil:
		err = runBrew(ctx, state.Brew, "reinstall")
	}
	if err != nil {
		// If brew failed before installing anything, a later installation
		// made by the user must not be attributed to gobrapls.
		if !present && ctx.Err() == nil {
			if installed, checkErr := brewInstalled(ctx, state.Brew); checkErr == nil && !installed {
				state.Owned = false
				err = errors.Join(err, saveJava(stateDir, state))
			}
		}
		return false, err
	}
	return present, checkFile(state.Java, true)
}

func uninstallJava(ctx context.Context, state javaState) error {
	if !state.Owned {
		return nil
	}
	present, err := brewInstalled(ctx, state.Brew)
	if err != nil || !present {
		return err
	}
	// Let Homebrew protect any formulae that now depend on this JDK.
	return runBrew(ctx, state.Brew, "uninstall")
}
