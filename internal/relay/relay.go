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
	"slices"
	"strconv"
	"strings"
	"time"

	"gobrapls/internal/gobra"
	"gobrapls/internal/install"
)

const (
	protocolVersion = 3
	verifyID        = "gobrapls/verify"
	editorPrefix    = "editor/"
)

// Run starts a Gobra server and relays the editor's LSP session over stdio.
func Run(ctx context.Context, tools install.Tools) error {
	stdout, cleanup, err := gobra.Pipe(ctx, tools.Java, "-jar", tools.Server, "--port", "0")
	if err != nil {
		return err
	}
	defer cleanup()

	port, err := waitPort(ctx, stdout, time.Minute)
	if err != nil {
		return err
	}
	conn, disconnect, err := dialServer(ctx, port)
	if err != nil {
		return err
	}
	defer disconnect()

	s := session{
		editor: os.Stdout, server: conn, z3: tools.Z3, boogie: tools.Boogie,
		documents: make(goDocuments),
	}
	return s.serve(ctx, os.Stdin, conn)
}

// waitPort forwards other stdout lines to stderr for the life of the process.
// The caller must release the process even if the wait ends early.
func waitPort(ctx context.Context, stdout io.Reader, timeout time.Duration) (string, error) {
	ports := make(chan string, 1) // Allow a late announcement after the wait ends.
	go forwardServerLogs(stdout, os.Stderr, ports)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(timeout):
		return "", errors.New("timed out waiting for Gobra to announce its TCP port")
	case port, ok := <-ports:
		if !ok {
			return "", errors.New("the Gobra server exited before announcing its TCP port")
		}
		return port, nil
	}
}

// Gobra writes the port announcement among its stdout logs. Keep forwarding
// logs after the first announcement so the server can continue writing.
func forwardServerLogs(stdout io.Reader, logs io.Writer, ports chan<- string) {
	defer close(ports)
	r := bufio.NewReader(stdout)
	for {
		line, err := r.ReadString('\n')
		if port, ok := parsePort(line); ok {
			ports <- port
			_, _ = io.Copy(logs, r)
			return
		}
		if line != "" {
			_, _ = io.WriteString(logs, line)
		}
		if err != nil {
			return
		}
	}
}

// parsePort recognizes a complete <GobraServerPort:N> line and preserves the decimal spelling of N.
func parsePort(line string) (string, bool) {
	value, ok := strings.CutPrefix(strings.TrimSpace(line), "<GobraServerPort:")
	if !ok {
		return "", false
	}
	port, ok := strings.CutSuffix(value, ">")
	if !ok {
		return "", false
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", false
	}
	return port, true
}

// dialServer returns a stream that closes on context cancellation. The caller
// must disconnect when the session finishes.
func dialServer(ctx context.Context, port string) (io.ReadWriter, func(), error) {
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, nil, fmt.Errorf("connect to Gobra: %w", err)
	}
	closeConn := func() { _ = conn.Close() }
	stop := context.AfterFunc(ctx, closeConn)
	return conn, func() {
		stop()
		closeConn()
	}, nil
}

type session struct {
	editor, server io.Writer
	z3, boogie     string
	initializeID   any
	verifying      bool
	stopping       bool
	pending        []gobra.Package
	documents      goDocuments
}

// The caller owns the input streams. A pending read finishes when its source closes.
func (s *session) serve(ctx context.Context, editorIn, serverIn io.Reader) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events := make(chan event)
	go readStream(ctx, editorIn, false, events)
	go readStream(ctx, serverIn, true, events)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e := <-events:
			if e.err != nil {
				return s.streamError(e)
			}
			if err := s.forward(ctx, e); err != nil {
				return err
			}
		}
	}
}

func (s *session) streamError(e event) error {
	if !errors.Is(e.err, io.EOF) {
		return e.err
	}
	if e.server && !s.stopping {
		return errors.New("the Gobra server closed the connection unexpectedly")
	}
	return nil
}

func (s *session) forward(ctx context.Context, e event) error {
	if e.server {
		return s.fromServer(e.msg)
	}
	return s.fromEditor(ctx, e.msg)
}

func object(parent message, key string) message {
	obj, ok := parent[key].(message)
	if !ok {
		obj = message{}
		parent[key] = obj
	}
	return obj
}

func (s *session) fromEditor(ctx context.Context, msg message) error {
	method, _ := msg["method"].(string)
	params, _ := msg["params"].(message)
	if method == "textDocument/semanticTokens/full" {
		return writeMessage(s.editor, message{
			"jsonrpc": "2.0", "id": msg["id"], "result": s.documents.tokens(params),
		})
	}
	// Namespace client string IDs (and their cancellations). Numeric IDs pass
	// through. Server-initiated requests and their responses use the other direction.
	if id, ok := msg["id"].(string); ok && method != "" {
		msg["id"] = editorPrefix + id
	}
	switch method {
	case "initialize":
		s.initializeID = msg["id"]
		object(object(msg, "params"), "initializationOptions")["protocolVersion"] = protocolVersion
	case "textDocument/didOpen", "textDocument/didChange", "textDocument/didClose":
		s.documents.update(method, params)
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
	check, err := gobra.PackageForFile(ctx, path)
	if err != nil {
		slog.Error("Cannot collect package files", "file", path, "error", err)
		return nil
	}
	if !slices.ContainsFunc(s.pending, func(p gobra.Package) bool { return slices.Equal(p.Files, check.Files) }) {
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
	return writeMessage(s.server, verifyRequest(check, s.z3, s.boogie))
}

func (s *session) fromServer(msg message) error {
	if _, hasMethod := msg["method"]; hasMethod {
		// Includes textDocument/publishDiagnostics and server-initiated requests.
		return writeMessage(s.editor, msg)
	}
	id := msg["id"]
	if id == verifyID {
		return s.finishVerification(msg)
	}
	if id != nil && id == s.initializeID {
		s.initializeID = nil
		addRelayCapabilities(msg)
	}
	if str, ok := id.(string); ok {
		msg["id"] = strings.TrimPrefix(str, editorPrefix)
	}
	return writeMessage(s.editor, msg)
}

func (s *session) finishVerification(reply message) error {
	s.verifying = false
	if rpcErr := reply["error"]; rpcErr != nil {
		slog.Error("Gobra verification request failed", "error", rpcErr)
	}
	return s.startNext()
}

func addRelayCapabilities(reply message) {
	result, ok := reply["result"].(message)
	if !ok {
		return
	}
	caps := object(result, "capabilities")
	caps["semanticTokensProvider"] = message{
		"documentSelector": []message{{"language": "go"}},
		"legend":           message{"tokenTypes": tokenTypes, "tokenModifiers": []string{"defaultLibrary"}},
		"full":             true,
	}
	caps["textDocumentSync"] = syncOptionsWithSave(caps["textDocumentSync"])
}

// syncOptionsWithSave enables save notifications in the server's options,
// expanding a bare change kind to an options object when needed.
func syncOptionsWithSave(sync any) message {
	options, ok := sync.(message)
	if !ok {
		options = message{"openClose": true, "change": sync}
	}
	options["save"] = true
	return options
}
