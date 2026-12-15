package relay

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"
)

// goDocuments mirrors the editor's open Go buffers. Gobra still receives its
// original incremental notifications, including changes to .gobra files.
type goDocuments map[string]goBuffer

type goBuffer struct {
	text   string
	synced bool
}

// localResult returns true when the relay should reply without forwarding.
// For ordinary Go positions an empty answer leaves navigation to gopls.
func (docs goDocuments) localResult(method string, params message) (any, bool) {
	doc, _ := params["textDocument"].(message)
	uri, _ := doc["uri"].(string)
	switch method {
	case "textDocument/semanticTokens/full":
		if buf := docs[uri]; buf.synced {
			return message{"data": annotationTokens(buf.text)}, true
		}
		return nil, true
	case "textDocument/hover", "textDocument/definition", "textDocument/references":
		if !strings.HasSuffix(uri, ".gobra") && !docs[uri].inAnnotation(params["position"]) {
			return nil, true
		}
	}
	return nil, false
}

func (buf goBuffer) inAnnotation(position any) bool {
	if !buf.synced || !strings.ContainsRune(buf.text, '@') {
		return false
	}
	offset, ok := editOffset(buf.text, position)
	if !ok {
		return false
	}
	for start, body := range annotations(buf.text) {
		if offset < start+len(body) {
			return start <= offset
		}
	}
	return false
}

func (docs goDocuments) update(method string, params message) {
	doc, _ := params["textDocument"].(message)
	uri, _ := doc["uri"].(string)
	if uri == "" {
		return
	}
	switch method {
	case "textDocument/didOpen":
		lang, _ := doc["languageId"].(string)
		text, ok := doc["text"].(string)
		if ok && (strings.EqualFold(lang, "go") || strings.HasSuffix(uri, ".go")) {
			docs[uri] = goBuffer{text: text, synced: true}
		}
	case "textDocument/didChange":
		buf, open := docs[uri]
		if open {
			changes, _ := params["contentChanges"].([]any)
			docs[uri] = buf.applyChanges(changes)
		}
	case "textDocument/didClose":
		delete(docs, uri)
	}
}

func (buf goBuffer) applyChanges(changes []any) goBuffer {
	for _, raw := range changes {
		change, _ := raw.(message)
		buf = buf.applyChange(change)
	}
	return buf
}

func (buf goBuffer) applyChange(change message) goBuffer {
	replacement, ok := change["text"].(string)
	if !ok {
		return goBuffer{}
	}
	if change["range"] == nil {
		return goBuffer{text: replacement, synced: true}
	}
	if !buf.synced {
		return buf
	}
	span, _ := change["range"].(message)
	start, startOK := editOffset(buf.text, span["start"])
	end, endOK := editOffset(buf.text, span["end"])
	if !startOK || !endOK || end < start {
		// Wait for a full replacement or reopen before serving offsets again.
		return goBuffer{}
	}
	buf.text = buf.text[:start] + replacement + buf.text[end:]
	return buf
}

// LSP positions count UTF-16 code units within each logical line.
func editOffset(text string, position any) (int, bool) {
	p, _ := position.(message)
	line, lineOK := indexValue(p["line"])
	column, columnOK := indexValue(p["character"])
	if !lineOK || !columnOK {
		return 0, false
	}
	start := lineStart(text, line)
	columnBytes, ok := columnOffset(text[start:], column)
	if !ok {
		return 0, false
	}
	return start + columnBytes, true
}

func lineStart(text string, line int) int {
	offset := 0
	for range line {
		newline := strings.IndexAny(text[offset:], "\r\n")
		if newline < 0 {
			return len(text)
		}
		offset += newline + 1
		if text[offset-1] == '\r' && strings.HasPrefix(text[offset:], "\n") {
			offset++
		}
	}
	return offset
}

// Columns beyond the line clamp to its end. Half a surrogate pair has no
// corresponding byte boundary in the original UTF-8 string.
func columnOffset(text string, column int) (int, bool) {
	for offset, r := range text {
		if column == 0 || r == '\n' || r == '\r' {
			return offset, true
		}
		column -= utf16.RuneLen(r)
		if column < 0 {
			return 0, false
		}
	}
	return len(text), true
}

func indexValue(raw any) (int, bool) {
	number, _ := raw.(json.Number)
	n, err := strconv.Atoi(number.String())
	return n, err == nil && n >= 0
}
