package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type message = map[string]any

func readMessage(r *bufio.Reader) (message, error) {
	body, err := readFrame(r)
	if err != nil {
		return nil, err
	}
	return decodeMessage(body)
}

func readFrame(r *bufio.Reader) ([]byte, error) {
	size, err := readContentLength(r)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	if _, err := io.CopyN(&body, r, size); err != nil {
		return nil, io.ErrUnexpectedEOF
	}
	return body.Bytes(), nil
}

// readContentLength consumes the header block through its terminating blank line.
func readContentLength(r *bufio.Reader) (int64, error) {
	size := int64(-1)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return 0, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return 0, errors.New("invalid LSP header")
		}
		if !strings.EqualFold(name, "Content-Length") {
			continue
		}
		if size >= 0 {
			return 0, errors.New("duplicate Content-Length")
		}
		size, err = strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		if err != nil || size < 0 {
			return 0, errors.New("invalid Content-Length")
		}
	}
	if size < 0 {
		return 0, errors.New("missing Content-Length")
	}
	return size, nil
}

func decodeMessage(body []byte) (message, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // Preserve forwarded request IDs and extension payloads.
	var msg message
	if err := dec.Decode(&msg); err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, errors.New("expected an LSP message object")
	}
	switch msg["id"].(type) {
	case nil, string, json.Number:
		return msg, nil
	default:
		return nil, errors.New("invalid JSON-RPC ID")
	}
}

func writeMessage(w io.Writer, msg message) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

type event struct {
	msg    message
	server bool
	err    error
}

func readStream(ctx context.Context, r io.Reader, server bool, events chan<- event) {
	reader := bufio.NewReader(r)
	for {
		msg, err := readMessage(reader)
		select {
		case events <- event{msg, server, err}:
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
	}
}
