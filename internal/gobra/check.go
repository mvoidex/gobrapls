package gobra

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"gobrapls/internal/install"
)

// Check verifies a package or a single source file with the bundled Gobra CLI.
func Check(ctx context.Context, tools install.Tools, target string) error {
	pkg, err := checkInputs(ctx, target)
	if err != nil {
		return err
	}
	args := []string{"-cp", tools.Server, "viper.gobra.GobraRunner", "--z3Exe", tools.Z3}
	if pkg.ModuleName != "" {
		args = append(args, "--module", pkg.ModuleName)
	}
	args = append(args, "-I")
	args = append(args, pkg.IncludeDirs...)
	args = append(args, "-i")
	args = append(args, pkg.Files...)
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

func checkInputs(ctx context.Context, target string) (Package, error) {
	path, err := filepath.Abs(target)
	if err != nil {
		return Package{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Package{}, err
	}
	if info.IsDir() {
		return packageForDirectory(ctx, path)
	}
	if ext := filepath.Ext(path); !info.Mode().IsRegular() || (ext != ".go" && ext != ".gobra") {
		return Package{}, fmt.Errorf("expected a .go or .gobra source file, got %s", path)
	}
	return withModule(ctx, filepath.Dir(path), []string{path}, goModule{})
}
