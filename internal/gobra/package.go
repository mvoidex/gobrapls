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

// PackageForFile selects the file and its same-package siblings. It includes
// test siblings only when the selected file is a test. If the selected file's
// package clause cannot be read or parsed, Gobra receives just that file.
func PackageForFile(ctx context.Context, path string) (Package, error) {
	dir := filepath.Dir(path)
	sources, err := discoverSources(ctx, dir)
	if err != nil {
		return Package{}, err
	}
	filesToVerify := sources.filesForSave(path)
	return withModule(ctx, dir, filesToVerify, sources.listed.Module)
}

func packageForDirectory(ctx context.Context, dir string) (Package, error) {
	sources, err := discoverSources(ctx, dir)
	if err != nil {
		return Package{}, err
	}
	files := sources.nonTestFiles()
	if len(files) == 0 {
		return Package{}, fmt.Errorf("no non-test .go or .gobra files to verify in %s", dir)
	}
	return withModule(ctx, dir, files, sources.listed.Module)
}

// packageSources holds candidate paths, including tests, and the Go metadata
// used to identify same-package siblings and resolve imports.
type packageSources struct {
	listed goPackage
	paths  []string
}

func discoverSources(ctx context.Context, dir string) (packageSources, error) {
	listed, err := listGoPackage(ctx, dir)
	if err != nil {
		return packageSources{}, err
	}
	specs, err := gobraFiles(dir)
	if err != nil {
		return packageSources{}, err
	}
	paths := slices.Concat(listed.GoFiles, listed.CgoFiles, specs, listed.TestGoFiles, listed.XTestGoFiles)
	for i, name := range paths {
		paths[i] = filepath.Join(dir, name)
	}
	return packageSources{listed: listed, paths: paths}, nil
}

func (s packageSources) nonTestFiles() []string {
	var files []string
	for _, path := range s.paths {
		if !isTest(path) {
			files = append(files, path)
		}
	}
	slices.Sort(files)
	return files
}

// filesForSave returns the sorted paths to verify when selected is saved.
// It includes selected even if discovery omitted it. Siblings must share its
// package name, and test siblings are included only when selected is a test.
func (s packageSources) filesForSave(selected string) []string {
	files := []string{selected}
	name := packageName(selected)
	if name == "" {
		return files
	}
	withTests := isTest(selected)
	for _, path := range s.paths {
		if path == selected || (!withTests && isTest(path)) {
			continue
		}
		if s.listed.sourcePackage(path) == name {
			files = append(files, path)
		}
	}
	slices.Sort(files)
	return files
}

// withModule returns the selected files with their module name and import
// search paths. If module.Dir is empty, it looks up the module containing dir.
// Imports use the module root and its optional specs subdirectory. Outside a
// module, the search paths are dir and the working directory when available.
func withModule(ctx context.Context, dir string, files []string, module goModule) (Package, error) {
	if module.Dir == "" {
		// go list . omits Module in .gobra-only directories. Disable workspace
		// mode so go list -m reports only the module containing dir.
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

func (p goPackage) sourcePackage(path string) string {
	// Go groups its own files unless the package is malformed (e.g. mid-edit).
	if filepath.Ext(path) == ".gobra" || p.Error != nil {
		return packageName(path)
	}
	if isTest(path) && slices.Contains(p.XTestGoFiles, filepath.Base(path)) {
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
