package gobra

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"syscall"
)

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
