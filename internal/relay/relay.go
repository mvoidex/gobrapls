// Package relay connects an LSP client over stdio to one Gobra server over TCP.
package relay

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gobrapls/internal/install"
)

const (
	protocolVersion = 3
	verifyID        = "gobrapls/verify"
	editorPrefix    = "editor/"
)

// Gobra writes its port announcement and logs to stdout. Only its TCP stream
// carries LSP frames. Keep draining stdout after the announcement.
func announcedPort(stdout io.Reader) <-chan string {
	result := make(chan string, 1)
	go func() {
		defer close(result)
		r := bufio.NewReader(stdout)
		for {
			line, err := r.ReadString('\n')
			if port, ok := strings.CutPrefix(strings.TrimSpace(line), "<GobraServerPort:"); ok {
				if port, ok = strings.CutSuffix(port, ">"); ok {
					if n, err := strconv.ParseUint(port, 10, 16); err == nil && n > 0 {
						result <- port
						_, _ = io.Copy(os.Stderr, r)
						return
					}
				}
			}
			if line != "" {
				fmt.Fprint(os.Stderr, line)
			}
			if err != nil {
				return
			}
		}
	}()
	return result
}

func Run(ctx context.Context, tools install.Tools) error {
	// The bundled logback configuration opens logger.log with append=false.
	// Give each JVM its own working directory to keep editor projects intact.
	workDir, err := os.MkdirTemp("", "gobrapls-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(workDir); err != nil {
			slog.Warn("Cannot remove JVM working directory", "path", workDir, "error", err)
		}
	}()
	cmd := exec.CommandContext(ctx, tools.Java, "-Xss128m", "-jar", tools.Server, "--port", "0")
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Gobra: %w", err)
	}
	defer func() {
		// Also reap Z3 processes if the editor disappears mid-verification.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}()
	var port string
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Minute):
		return errors.New("timed out waiting for Gobra to announce its TCP port")
	case port = <-announcedPort(stdout):
		if port == "" {
			return errors.New("the Gobra server exited before announcing its TCP port")
		}
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return fmt.Errorf("connect to Gobra: %w", err)
	}
	defer func() { _ = conn.Close() }()
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	s := session{editor: os.Stdout, server: conn, z3: tools.Z3, boogie: tools.Boogie}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events := make(chan event)
	go readStream(ctx, os.Stdin, false, events)
	go readStream(ctx, conn, true, events)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e := <-events:
			if e.err != nil {
				if errors.Is(e.err, io.EOF) {
					if !e.server || s.stopping {
						return nil
					}
					return errors.New("the Gobra server closed the connection unexpectedly")
				}
				return e.err
			}
			if e.server {
				err = s.fromServer(e.msg)
			} else {
				err = s.fromEditor(e.msg)
			}
			if err != nil {
				return err
			}
		}
	}
}

type session struct {
	editor, server io.Writer
	z3, boogie     string
	initializeID   any
	verifying      bool
	stopping       bool
	pending        []verification
}

func object(parent message, key string) message {
	obj, ok := parent[key].(message)
	if !ok {
		obj = message{}
		parent[key] = obj
	}
	return obj
}

func (s *session) fromEditor(msg message) error {
	method, _ := msg["method"].(string)
	// Namespace client string IDs (and their cancellations). Numeric IDs pass
	// through. Server-initiated requests and their responses use the other direction.
	if id, ok := msg["id"].(string); ok && method != "" {
		msg["id"] = editorPrefix + id
	}
	switch method {
	case "initialize":
		s.initializeID = msg["id"]
		object(object(msg, "params"), "initializationOptions")["protocolVersion"] = protocolVersion
	case "$/cancelRequest":
		params := object(msg, "params")
		if id, ok := params["id"].(string); ok {
			params["id"] = editorPrefix + id
		}
	case "shutdown", "exit":
		s.stopping = true
	}
	if err := writeMessage(s.server, msg); err != nil {
		return err
	}
	if method != "textDocument/didSave" || s.stopping {
		return nil
	}
	path := savedPath(msg)
	if path == "" {
		return nil
	}
	check, err := packageToVerify(path)
	if err != nil {
		slog.Error("Cannot collect package files", "file", path, "error", err)
		return nil
	}
	if !slices.ContainsFunc(s.pending, func(v verification) bool { return slices.Equal(v.files, check.files) }) {
		s.pending = append(s.pending, check)
	}
	return s.startNext()
}

func (s *session) startNext() error {
	if s.verifying || s.stopping || len(s.pending) == 0 {
		return nil
	}
	check := s.pending[0]
	s.pending = s.pending[1:]
	s.verifying = true
	return writeMessage(s.server, check.request(s.z3, s.boogie))
}

func (s *session) fromServer(msg message) error {
	if _, hasMethod := msg["method"]; hasMethod {
		// Includes textDocument/publishDiagnostics and server-initiated requests.
		return writeMessage(s.editor, msg)
	}
	id := msg["id"]
	if id == verifyID {
		s.verifying = false
		if rpcErr := msg["error"]; rpcErr != nil {
			slog.Error("Gobra verification request failed", "error", rpcErr)
		}
		return s.startNext()
	}
	if id != nil && id == s.initializeID {
		s.initializeID = nil
		if result, ok := msg["result"].(message); ok {
			caps := object(result, "capabilities")
			sync, ok := caps["textDocumentSync"].(message)
			if !ok {
				sync = message{"openClose": true, "change": caps["textDocumentSync"]}
				caps["textDocumentSync"] = sync
			}
			sync["save"] = true
		}
	}
	if str, ok := id.(string); ok {
		msg["id"] = strings.TrimPrefix(str, editorPrefix)
	}
	return writeMessage(s.editor, msg)
}
