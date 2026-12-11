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

const (
	formula       = "openjdk@21"
	javaStateFile = "java.json"
)

// javaState records the stable Homebrew paths used even when a GUI has a
// different PATH. Owned also covers an interrupted install started by gobrapls.
type javaState struct {
	Brew  string `json:"brew"`
	Java  string `json:"java"`
	Owned bool   `json:"owned"`
}

func locateJava(stateDir string) (string, error) {
	state, err := readJava(stateDir)
	if err != nil {
		return "", err
	}
	if !state.available() {
		return "", fmt.Errorf("the Homebrew formula %s is not configured; run gobrapls install", formula)
	}
	return state.Java, nil
}

func ensureJava(ctx context.Context, stateDir string) (bool, error) {
	state, err := readJava(stateDir)
	if err != nil {
		return false, err
	}
	if state.available() {
		return true, nil
	}
	if state.Brew == "" {
		state, err = discoverJava(ctx)
		if err != nil {
			return false, err
		}
	}
	return state.ensureFormula(ctx, stateDir)
}

func (s javaState) ensureFormula(ctx context.Context, stateDir string) (bool, error) {
	present, err := brewInstalled(ctx, s.Brew)
	if err != nil {
		return false, err
	}
	// Record the claim before starting brew so an interruption is recoverable.
	s.Owned = s.Owned || !present
	if err := saveJava(stateDir, s); err != nil {
		return false, err
	}

	switch {
	case !present:
		err = s.installMissing(ctx, stateDir)
	case !s.available():
		err = runBrew(ctx, s.Brew, "reinstall")
	default:
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, checkFile(s.Java, true)
}

func discoverJava(ctx context.Context) (javaState, error) {
	brew, err := exec.LookPath("brew")
	if err != nil {
		return javaState{}, errors.New("install Homebrew and run gobrapls install")
	}
	cmd := exec.CommandContext(ctx, brew, "--prefix", formula)
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	if err != nil {
		return javaState{}, fmt.Errorf("brew --prefix %s: %w", formula, err)
	}
	prefix := strings.TrimSpace(string(output))
	if !filepath.IsAbs(prefix) {
		return javaState{}, fmt.Errorf("unexpected Homebrew prefix %q", prefix)
	}
	return javaState{Brew: brew, Java: filepath.Join(prefix, "bin", "java")}, nil
}

func (s javaState) available() bool {
	return s.Java != "" && checkFile(s.Java, true) == nil
}

func (s javaState) installMissing(ctx context.Context, stateDir string) error {
	err := runBrew(ctx, s.Brew, "install")
	if err == nil || ctx.Err() != nil {
		return err
	}
	// Release the claim only if brew confirms it installed nothing. Otherwise
	// a retry or uninstall still needs to know who started the installation.
	installed, checkErr := brewInstalled(ctx, s.Brew)
	if checkErr != nil || installed {
		return err
	}
	s.Owned = false
	return errors.Join(err, saveJava(stateDir, s))
}

func uninstallJava(ctx context.Context, stateDir string) error {
	state, err := readJava(stateDir)
	if err != nil {
		return err
	}
	if err := state.uninstallOwned(ctx); err != nil {
		return err
	}
	return removeIfExists(filepath.Join(stateDir, javaStateFile))
}

func (s javaState) uninstallOwned(ctx context.Context) error {
	if !s.Owned {
		return nil
	}
	present, err := brewInstalled(ctx, s.Brew)
	if err != nil || !present {
		return err
	}
	// Let Homebrew protect any formulae that now depend on this JDK.
	return runBrew(ctx, s.Brew, "uninstall")
}

func readJava(stateDir string) (javaState, error) {
	var state javaState
	path := filepath.Join(stateDir, javaStateFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(b, &state); err != nil {
		return state, fmt.Errorf("decode %s: %w", path, err)
	}
	if !filepath.IsAbs(state.Brew) || !filepath.IsAbs(state.Java) {
		return state, fmt.Errorf("invalid paths in %s", path)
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
	return os.Rename(f.Name(), filepath.Join(stateDir, javaStateFile))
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
	return listsFormula(string(output)), nil
}

func listsFormula(list string) bool {
	for line := range strings.SplitSeq(list, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == formula {
			return true
		}
	}
	return false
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
