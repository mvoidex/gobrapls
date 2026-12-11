package gobra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"syscall"
)

// Pipe starts Gobra and returns its stdout. Call cleanup once to stop the
// process group, wait for the JVM and remove its working directory.
func Pipe(ctx context.Context, java string, args ...string) (io.Reader, func(), error) {
	cmd, removeDir, err := Command(ctx, java, args...)
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		removeDir()
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		removeDir()
		return nil, nil, fmt.Errorf("start Gobra: %w", err)
	}
	return stdout, func() {
		_ = cmd.Cancel()
		_ = cmd.Wait()
		removeDir()
	}, nil
}

// Command gives Gobra its own working directory for its JVM logs. Cancel also
// stops any solver processes that Gobra has started.
func Command(ctx context.Context, java string, args ...string) (*exec.Cmd, func(), error) {
	dir, err := os.MkdirTemp("", "gobrapls-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("Cannot remove JVM working directory", "path", dir, "error", err)
		}
	}
	cmd := exec.CommandContext(ctx, java, append([]string{"-Xss128m"}, args...)...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return cmd, cleanup, nil
}
