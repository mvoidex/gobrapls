package relay

import (
	"go/token"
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
	out := tokenStream{source: text, data: []int{}}
	goSource := newScanner(text)
	for kind := goSource.Scan(); kind != scanner.EOF; kind = goSource.Scan() {
		if kind == scanner.Comment {
			start, body := annotationBody(goSource.TokenText())
			if body != "" {
				out.annotation(goSource.Offset+start, body)
			}
		}
	}
	return out.data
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

type tokenStream struct {
	source   string
	previous int // Byte offset of the previous token's start.
	data     []int
}

func (out *tokenStream) annotation(base int, body string) {
	s := newScanner(body)
	var previous rune
	for kind := s.Scan(); kind != scanner.EOF; kind = s.Scan() {
		start := s.Offset
		word := s.TokenText()
		scanned := len(word)
		selector := previous == '.'
		previous = kind
		var typ, modifiers int
		switch kind {
		case scanner.Ident:
			if word == "ghost" {
				for _, directive := range []string{"ghost-parameters", "ghost-results"} {
					if strings.HasPrefix(body[start:], directive+":") {
						word = directive
						break
					}
				}
			}
			rest := strings.TrimLeft(body[start+len(word):], " \t\n")
			typ, modifiers = wordToken(word, selector, strings.HasPrefix(rest, "("))
		case scanner.Float:
			// The Go scanner reads the first dot of 1..n as part of a float.
			if digits, ok := strings.CutSuffix(word, "."); ok && s.Peek() == '.' {
				out.add(base+start, digits, numberToken, 0)
				s.Next()
				out.add(base+start+len(digits), "..", operatorToken, 0)
				continue
			}
			typ = numberToken
		case scanner.Int:
			typ = numberToken
		case scanner.String, scanner.RawString, scanner.Char:
			typ = stringToken
		default:
			if kind < 0 {
				continue
			}
			word = operator(body[start:])
			if word == "" {
				continue
			}
			previous = 0
			typ = operatorToken
		}
		for range len(word) - scanned {
			s.Next()
		}
		out.add(base+start, word, typ, modifiers)
	}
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

// The LSP encodes each token relative to the preceding token's start. Split
// multiline literals so every token also works with single-line-only clients.
func (out *tokenStream) add(start int, word string, typ, modifiers int) {
	for part := range strings.SplitSeq(word, "\n") {
		if part != "" {
			gap := out.source[out.previous:start]
			lines := strings.Count(gap, "\n")
			column := utf16Length(gap[strings.LastIndexByte(gap, '\n')+1:])
			out.data = append(out.data, lines, column, utf16Length(part), typ, modifiers)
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
