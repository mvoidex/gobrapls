package relay

import (
	"go/token"
	"iter"
	"strings"
	"text/scanner"
	"unicode/utf16"
)

const (
	keywordToken = iota
	functionToken
	methodToken
	propertyToken
	variableToken
	typeToken
	operatorToken
	stringToken
	numberToken
)

var tokenTypes = [...]string{
	keywordToken: "keyword", functionToken: "function", methodToken: "method",
	propertyToken: "property", variableToken: "variable", typeToken: "type",
	operatorToken: "operator", stringToken: "string", numberToken: "number",
}

const defaultLibrary = 1 << 0 // First token modifier in the LSP legend.

func annotationTokens(text string) []int {
	if !strings.ContainsRune(text, '@') {
		return []int{}
	}
	if strings.ContainsRune(text, '\r') {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	}
	encoder := tokenEncoder{source: text, data: []int{}}
	for start, body := range annotations(text) {
		scanAnnotation(body, start, encoder.add)
	}
	return encoder.data
}

// annotationToken covers [start, end) in bytes of the normalized Go source.
type annotationToken struct {
	start, end      int
	kind, modifiers int
}

// annotations yields each Gobra comment body at its byte offset in source.
func annotations(source string) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		s := newScanner(source)
		for kind := s.Scan(); kind != scanner.EOF; kind = s.Scan() {
			if kind != scanner.Comment {
				continue
			}
			start, body := annotationBody(s.TokenText())
			if body != "" && !yield(s.Offset+start, body) {
				return
			}
		}
	}
}

func newScanner(text string) *scanner.Scanner {
	s := new(scanner.Scanner).Init(strings.NewReader(text))
	s.Mode = scanner.GoTokens &^ scanner.SkipComments
	s.Error = func(*scanner.Scanner, string) {} // Incomplete source is normal while typing.
	return s
}

// Gobra permits one optional space between a comment delimiter and @.
func annotationBody(comment string) (int, string) {
	start := 2
	if start < len(comment) && strings.ContainsRune(" \t\f\v\n", rune(comment[start])) {
		start++
	}
	if start == len(comment) || comment[start] != '@' {
		return 0, ""
	}
	start++
	body := comment[start:]
	if strings.HasPrefix(comment, "/*") && strings.HasSuffix(body, "*/") {
		tail := strings.TrimSuffix(body, "*/")
		var ok bool
		body, ok = strings.CutSuffix(strings.TrimRight(tail, " \t\f\v\n"), "@")
		if !ok {
			return 0, ""
		}
	}
	return start, body
}

func scanAnnotation(body string, base int, emit func(annotationToken)) {
	s := newScanner(body)
	afterDot := false
	for kind := s.Scan(); kind != scanner.EOF; kind = s.Scan() {
		start := base + s.Offset
		scanned := s.TokenText()
		// In 1..n the Go scanner has consumed the first dot as part of a float.
		if kind == scanner.Float && strings.HasSuffix(scanned, ".") && s.Peek() == '.' {
			dot := start + len(scanned) - 1
			emit(annotationToken{start: start, end: dot, kind: numberToken})
			s.Next()
			emit(annotationToken{start: dot, end: dot + 2, kind: operatorToken})
			afterDot = false
			continue
		}
		word, typ, modifiers := classifyToken(kind, scanned, body[s.Offset:], afterDot)
		if word == "" {
			afterDot = kind == '.' // A lone dot qualifies the next identifier.
			continue
		}
		afterDot = false
		for range len(word) - len(scanned) {
			s.Next()
		}
		emit(annotationToken{start: start, end: start + len(word), kind: typ, modifiers: modifiers})
	}
}

// classifyToken returns the full Gobra spelling and its highlight, or an empty
// spelling for punctuation and comments that do not produce a semantic token.
func classifyToken(kind rune, scanned, rest string, selector bool) (string, int, int) {
	switch kind {
	case scanner.Ident:
		word := identifierSpelling(scanned, rest)
		after := strings.TrimLeft(rest[len(word):], " \t\n")
		typ, modifiers := wordToken(word, selector, strings.HasPrefix(after, "("))
		return word, typ, modifiers
	case scanner.Float, scanner.Int:
		return scanned, numberToken, 0
	case scanner.String, scanner.RawString, scanner.Char:
		return scanned, stringToken, 0
	}
	if kind < 0 {
		return "", 0, 0
	}
	return operator(rest), operatorToken, 0
}

func identifierSpelling(word, rest string) string {
	if word == "ghost" {
		for _, directive := range []string{"ghost-parameters", "ghost-results"} {
			if strings.HasPrefix(rest, directive+":") {
				return directive
			}
		}
	}
	return word
}

func wordToken(word string, selector, call bool) (int, int) {
	if selector {
		if call {
			return methodToken, 0
		}
		return propertyToken, 0
	}
	if token.IsKeyword(word) {
		return keywordToken, 0
	}
	switch word {
	case "requires", "ensures", "preserves", "invariant", "decreases", "pure", "trusted", "opaque",
		"assert", "refute", "assume", "inhale", "exhale", "fold", "unfold", "unfolding", "asserting",
		"pred", "predicate", "ghost", "ghost-parameters", "ghost-results", "proof", "implements", "as", "with", "addressable", "share",
		"shared", "exclusive", "forall", "exists", "let", "elem", "adt", "axiom", "match", "apply",
		"outline", "reveal", "by", "contra", "dup", "pkgInvariant", "importRequires", "initEnsures",
		"mayInit", "atomic", "critical", "opensInvariants", "friendPkg", "rel", "true", "false", "nil", "iota":
		return keywordToken, 0
	case "in", "union", "intersection", "setminus", "subset":
		return operatorToken, 0
	case "seq", "set", "mset", "dict", "option", "gpointer", "perm", "bool", "byte", "rune",
		"int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64",
		"uintptr", "float32", "float64", "complex64", "complex128", "string", "error", "any", "comparable":
		return typeToken, defaultLibrary
	case "acc", "old", "before", "typeOf", "isComparable", "low", "lowContext", "some", "none", "get",
		"domain", "writePerm", "noPerm", "openDupPkgInv", "append", "cap", "clear", "close", "complex",
		"copy", "delete", "imag", "len", "make", "max", "min", "new", "panic", "print", "println", "real", "recover":
		return functionToken, defaultLibrary
	}
	if call {
		return functionToken, 0
	}
	return variableToken, 0
}

// Prefer the longest spelling, e.g. Gobra's implication over Go's equality.
func operator(text string) string {
	for _, op := range [...]string{
		"--*=", "==>", "===", "!==", "--*", "<<=", ">>=", "&^=", "...",
		"==", "!=", ":=", "<=", ">=", "<-", "<<", ">>", "&&", "||", "++", "--",
		"+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "&^", "..",
	} {
		if strings.HasPrefix(text, op) {
			return op
		}
	}
	if strings.ContainsRune("+-*/%&|^<>=!~?#@", rune(text[0])) {
		return text[:1]
	}
	return ""
}

type tokenEncoder struct {
	source   string
	previous int // Byte offset of the previous emitted token's start.
	data     []int
}

// The LSP encodes each token relative to the preceding token's start. Split
// multiline literals so every token also works with single-line-only clients.
func (out *tokenEncoder) add(token annotationToken) {
	start := token.start
	for part := range strings.SplitSeq(out.source[start:token.end], "\n") {
		if part != "" {
			gap := out.source[out.previous:start]
			lines := strings.Count(gap, "\n")
			column := utf16Length(gap[strings.LastIndexByte(gap, '\n')+1:])
			out.data = append(out.data, lines, column, utf16Length(part), token.kind, token.modifiers)
			out.previous = start
		}
		start += len(part) + 1
	}
}

func utf16Length(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}
