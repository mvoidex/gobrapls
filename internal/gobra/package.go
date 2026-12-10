// Package gobra selects verification inputs and runs the bundled verifier.
package gobra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Package describes the source files and import settings for one Gobra verification.
type Package struct {
	Files       []string
	ModuleName  string
	IncludeDirs []string
}

// PackageForFile includes siblings in the same package and always submits the
// selected file, even if its package clause is broken. Gobra reports the error.
func PackageForFile(ctx context.Context, path string) (Package, error) {
	return collectPackage(ctx, filepath.Dir(path), path)
}

func collectPackage(ctx context.Context, dir, selected string) (Package, error) {
	listed, err := listGoPackage(ctx, dir)
	if err != nil {
		return Package{}, err
	}
	specs, err := gobraFiles(dir)
	if err != nil {
		return Package{}, err
	}
	candidates := slices.Concat(listed.GoFiles, listed.CgoFiles, specs)
	withTests := isTest(selected)
	if withTests {
		candidates = append(candidates, listed.TestGoFiles...)
		candidates = append(candidates, listed.XTestGoFiles...)
	}
	var files []string
	var name string
	if selected != "" {
		name = packageName(selected)
		files = append(files, selected)
	}
	for _, candidate := range candidates {
		path := filepath.Join(dir, candidate)
		if path == selected || (isTest(candidate) && !withTests) {
			continue
		}
		if selected == "" || (name != "" && listed.sourcePackage(dir, candidate) == name) {
			files = append(files, path)
		}
	}
	if len(files) == 0 {
		return Package{}, fmt.Errorf("no non-test .go or .gobra files to verify in %s", dir)
	}
	slices.Sort(files)
	return withModule(ctx, dir, files, listed.Module)
}

func withModule(ctx context.Context, dir string, files []string, module goModule) (Package, error) {
	// go list . omits Module in directories containing only .gobra files.
	// Query the containing module on its own since go list -m in a workspace
	// lists all workspace modules. A single-file check uses this lookup too.
	if module.Dir == "" {
		if err := goList(ctx, dir, "on", &module, "-m", "-json"); err != nil {
			return Package{}, err
		}
	}
	if module.Dir == "" {
		roots := []string{dir}
		if cwd, err := os.Getwd(); err == nil && cwd != dir {
			roots = append(roots, cwd)
		}
		return Package{Files: files, IncludeDirs: roots}, nil
	}
	roots := []string{module.Dir}
	specs := filepath.Join(module.Dir, "specs")
	if info, err := os.Stat(specs); err == nil && info.IsDir() {
		roots = append(roots, specs)
	}
	return Package{Files: files, ModuleName: module.Path, IncludeDirs: roots}, nil
}

type goPackage struct {
	Dir          string
	Name         string
	Module       goModule
	GoFiles      []string
	CgoFiles     []string
	TestGoFiles  []string
	XTestGoFiles []string
	Error        *struct{ Err string }
}

type goModule struct{ Path, Dir string }

func listGoPackage(ctx context.Context, dir string) (goPackage, error) {
	args := []string{"-e", "-find", "-tags=gobra", "-json", "."}
	var listed goPackage
	firstErr := goList(ctx, dir, "", &listed, args...)
	var exit *exec.ExitError
	if firstErr != nil && !errors.As(firstErr, &exit) {
		return goPackage{}, firstErr
	}
	if listed.Dir == "" {
		// A standalone directory or one containing a space may have no Go
		// import path. Go can still select its local files in GOPATH mode.
		listed = goPackage{}
		if retryErr := goList(ctx, dir, "off", &listed, args...); retryErr != nil {
			// Keep the first diagnostic if cancellation prevents the retry.
			if firstErr != nil && errors.Is(retryErr, ctx.Err()) {
				return goPackage{}, firstErr
			}
			return goPackage{}, retryErr
		}
		if listed.Dir == "" && listed.Error != nil {
			return goPackage{}, fmt.Errorf("go list in %s: %s", dir, listed.Error.Err)
		}
	}
	return listed, nil
}

func (p goPackage) sourcePackage(dir, file string) string {
	// Go groups its own files unless the package is malformed (e.g. mid-edit).
	if filepath.Ext(file) == ".gobra" || p.Error != nil {
		return packageName(filepath.Join(dir, file))
	}
	if isTest(file) && slices.Contains(p.XTestGoFiles, file) {
		return p.Name + "_test"
	}
	return p.Name
}

func gobraFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && filepath.Ext(entry.Name()) == ".gobra" {
			files = append(files, entry.Name())
		}
	}
	return files, nil
}

func packageName(path string) string {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
	if err != nil {
		return ""
	}
	return file.Name.Name
}

func isTest(name string) bool {
	return strings.HasSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test")
}

func goList(ctx context.Context, dir, moduleMode string, result any, args ...string) error {
	cmd := exec.CommandContext(ctx, "go", append([]string{"list"}, args...)...)
	cmd.Dir = dir
	if moduleMode != "" {
		cmd.Env = append(cmd.Environ(), "GOWORK=off", "GO111MODULE="+moduleMode)
	}
	data, err := cmd.Output()
	if err != nil {
		if errors.Is(err, ctx.Err()) {
			return err
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("go list in %s: %w: %s", dir, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return fmt.Errorf("go list in %s: %w", dir, err)
	}
	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("decode go list output in %s: %w", dir, err)
	}
	return nil
}
