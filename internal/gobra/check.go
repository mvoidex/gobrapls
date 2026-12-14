package gobra

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"gobrapls/internal/install"
)

// Check verifies a source file or directory. A trailing /... selects marked
// packages recursively and returns an error if no eligible inputs are found.
func Check(ctx context.Context, tools install.Tools, target string) error {
	path, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if filepath.Base(path) == "..." {
		return checkTree(ctx, tools, filepath.Dir(path))
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return checkDirectory(ctx, tools, path)
	}
	return checkFile(ctx, tools, path, info)
}

func checkFile(ctx context.Context, tools install.Tools, path string, info os.FileInfo) error {
	if ext := filepath.Ext(path); !info.Mode().IsRegular() || (ext != ".go" && ext != ".gobra") {
		return fmt.Errorf("expected a .go or .gobra source file, got %s", path)
	}
	pkg, err := withModule(ctx, filepath.Dir(path), []string{path}, goModule{})
	if err != nil {
		return err
	}
	return verify(ctx, tools, pkg)
}

func checkDirectory(ctx context.Context, tools install.Tools, path string) error {
	dir, err := readSourceDirectory(path)
	if err != nil {
		return err
	}
	if len(dir.marked) > 0 {
		packages, err := dir.markedPackages(ctx)
		if err != nil {
			return err
		}
		return verifyMarked(ctx, tools, path, packages)
	}
	pkg, err := packageForDirectory(ctx, dir)
	if err != nil {
		return err
	}
	return verify(ctx, tools, pkg)
}

func checkTree(ctx context.Context, tools install.Tools, root string) error {
	packages, err := recursivePackages(ctx, root, root)
	if err != nil {
		return err
	}
	return verifyMarked(ctx, tools, root, packages)
}

func verifyMarked(ctx context.Context, tools install.Tools, root string, packages []markedPackage) error {
	if len(packages) == 0 {
		return fmt.Errorf("no eligible files marked // +gobra in %s", root)
	}
	for _, group := range packages {
		label := fmt.Sprintf("package %s in %s", group.name, filepath.Dir(group.inputs.Files[0]))
		// -o filters imports. Gobra verifies every explicit -i input.
		if err := verify(ctx, tools, group.inputs, "-o"); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		fmt.Printf("Verified %s\n", label)
	}
	return nil
}

func verify(ctx context.Context, tools install.Tools, pkg Package, options ...string) error {
	args := runnerArgs(tools, pkg, options...)
	cmd, cleanup, err := Command(ctx, tools.Java, args...)
	if err != nil {
		return err
	}
	defer cleanup()
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("verification failed: %w", err)
	}
	return nil
}

func runnerArgs(tools install.Tools, pkg Package, options ...string) []string {
	args := []string{"-cp", tools.Server, "viper.gobra.GobraRunner", "--z3Exe", tools.Z3}
	args = append(args, options...)
	if pkg.ModuleName != "" {
		args = append(args, "--module", pkg.ModuleName)
	}
	args = append(args, "-I")
	args = append(args, pkg.IncludeDirs...)
	args = append(args, "-i")
	return append(args, pkg.Files...)
}
