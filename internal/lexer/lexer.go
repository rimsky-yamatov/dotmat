// Package lexer splits Dotmat source into tokens.
package lexer

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type Kind int

const (
	EOF Kind = iota
	Ident
	Number
	String
	Punct
)

type Token struct {
	Kind      Kind
	Text      string
	Value     int
	Line, Col int
}

// Longest operators first so that prefixes do not win.
var puncts = []string{
	"<<=", ">>=", "==", "!=", "<=", ">=", "&&", "||", "<<", ">>",
	"+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=",
	"+", "-", "*", "/", "%", "&", "|", "^", "!", "<", ">", "=",
	"(", ")", "{", "}", "[", "]", ",", ":", ".",
}

func Lex(src string) ([]Token, error) {
	var out []Token
	line, col, i := 1, 1, 0
	advance := func(n int) {
		for _, c := range src[i : i+n] {
			if c == '\n' {
				line, col = line+1, 1
			} else {
				col++
			}
		}
		i += n
	}
	word := func(c byte) bool {
		return c == '_' || c < 128 && (unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c)))
	}
next:
	for i < len(src) {
		c := src[i]
		t := Token{Line: line, Col: col}
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			advance(1)
			continue
		case strings.HasPrefix(src[i:], "//"):
			n := strings.IndexByte(src[i:], '\n')
			if n < 0 {
				n = len(src) - i
			}
			advance(n)
			continue
		case word(c):
			j := i
			for j < len(src) && word(src[j]) {
				j++
			}
			t.Kind, t.Text = Ident, src[i:j]
			if c >= '0' && c <= '9' {
				v, err := strconv.ParseUint(t.Text, 0, 16)
				if err != nil {
					return nil, fmt.Errorf("%d:%d: invalid number %q", line, col, t.Text)
				}
				t.Kind, t.Value = Number, int(v)
			}
			out = append(out, t)
			advance(j - i)
			continue
		case c == '"':
			n := strings.IndexAny(src[i+1:], "\"\n")
			if n < 0 || src[i+1+n] != '"' {
				return nil, fmt.Errorf("%d:%d: unterminated string", line, col)
			}
			t.Kind, t.Text = String, src[i+1:i+1+n]
			out = append(out, t)
			advance(n + 2)
			continue
		}
		for _, p := range puncts {
			if strings.HasPrefix(src[i:], p) {
				t.Kind, t.Text = Punct, p
				out = append(out, t)
				advance(len(p))
				continue next
			}
		}
		return nil, fmt.Errorf("%d:%d: unexpected character %q", line, col, c)
	}
	return append(out, Token{Kind: EOF, Text: "end of file", Line: line, Col: col}), nil
}
