// Package parser builds a syntax tree from Dotmat source.
package parser

import (
	"fmt"

	"github.com/rimsky-yamatov/dotmat/internal/lexer"
)

type parser struct {
	toks []lexer.Token
	pos  int
}

type failure struct{ error }

// Parse parses a whole source file.
func Parse(src string) (prog *Program, err error) {
	toks, err := lexer.Lex(src)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			f, ok := r.(failure)
			if !ok {
				panic(r)
			}
			err = f.error
		}
	}()
	p := &parser{toks: toks}
	prog = &Program{}
	for p.peek().Kind != lexer.EOF {
		line := p.peek().Line
		switch {
		case p.accept("const"):
			name := p.ident()
			p.expect("=")
			prog.Consts = append(prog.Consts, &Const{name, p.expr(0), line})
		case p.accept("var"):
			prog.Vars = append(prog.Vars, p.varDecl(line))
		case p.accept("struct"):
			s := &Struct{Name: p.ident(), Line: line}
			p.expect("{")
			for !p.accept("}") {
				f := &Var{Line: p.peek().Line, Name: p.ident()}
				p.expect(":")
				if p.accept("[") {
					if p.peek().Kind != lexer.Number || p.peek().Value == 0 {
						p.fail("array length must be a positive number")
					}
					f.Len = p.next().Value
					p.expect("]")
				}
				f.Type = p.anyType()
				s.Fields = append(s.Fields, f)
				p.accept(",")
			}
			prog.Structs = append(prog.Structs, s)
		case p.accept("data"):
			prog.Data = append(prog.Data, p.data(line, 0))
		case p.accept("tile"):
			prog.Tiles = append(prog.Tiles, p.tile(line))
		case p.accept("bank"):
			n := p.next()
			if n.Kind != lexer.Number || n.Value < 1 || n.Value > 255 {
				p.fail("bank must be a number from 1 to 255")
			}
			if p.accept("tile") {
				t := p.tile(line)
				t.Bank = n.Value
				prog.Tiles = append(prog.Tiles, t)
				break
			}
			if p.accept("data") {
				prog.Data = append(prog.Data, p.data(line, n.Value))
				break
			}
			p.expect("fn")
			f := p.function(line)
			f.Bank = n.Value
			prog.Funcs = append(prog.Funcs, f)
		case p.accept("fn"):
			prog.Funcs = append(prog.Funcs, p.function(line))
		default:
			p.fail("expected const, var, tile or fn, found %q", p.peek().Text)
		}
	}
	return prog, nil
}

func (p *parser) peek() lexer.Token { return p.toks[p.pos] }

func (p *parser) next() lexer.Token {
	t := p.toks[p.pos]
	if t.Kind != lexer.EOF {
		p.pos++
	}
	return t
}

func (p *parser) fail(format string, args ...any) {
	t := p.peek()
	panic(failure{fmt.Errorf("%d:%d: "+format, append([]any{t.Line, t.Col}, args...)...)})
}

func (p *parser) accept(s string) bool {
	if t := p.peek(); t.Kind != lexer.String && t.Text == s {
		p.next()
		return true
	}
	return false
}

func (p *parser) expect(s string) {
	if !p.accept(s) {
		p.fail("expected %q, found %q", s, p.peek().Text)
	}
}

func (p *parser) ident() string {
	if p.peek().Kind != lexer.Ident {
		p.fail("expected a name, found %q", p.peek().Text)
	}
	return p.next().Text
}

func (p *parser) typeName() string {
	switch t := p.peek().Text; t {
	case "u8", "i8", "u16", "bool":
		p.next()
		return t
	}
	p.fail("unknown type %q", p.peek().Text)
	return ""
}

// anyType accepts a basic type or a struct name, which the compiler checks.
func (p *parser) anyType() string {
	switch p.peek().Text {
	case "u8", "i8", "u16", "bool":
		return p.typeName()
	}
	return p.ident()
}

func (p *parser) varDecl(line int) *Var {
	v := &Var{Name: p.ident(), Line: line}
	p.expect(":")
	if p.accept("[") {
		if p.peek().Kind != lexer.Number || p.peek().Value == 0 {
			p.fail("array length must be a positive number")
		}
		v.Len = p.next().Value
		p.expect("]")
	}
	v.Type = p.anyType()
	if p.accept("=") {
		if v.Len > 0 {
			v.List = p.list()
		} else {
			v.Init = p.expr(0)
		}
	}
	return v
}

func (p *parser) list() []*Expr {
	p.expect("[")
	var out []*Expr
	for !p.accept("]") {
		out = append(out, p.expr(0))
		if !p.accept(",") {
			p.expect("]")
			break
		}
	}
	return out
}

// data parses `name = [..]` or `name: u16 = [..]` after the "data" keyword.
func (p *parser) data(line, bank int) *Data {
	d := &Data{Name: p.ident(), Type: "u8", Bank: bank, Line: line}
	if p.accept(":") {
		d.Type = p.typeName()
	}
	p.expect("=")
	d.Values = p.list()
	if len(d.Values) == 0 {
		p.fail("data cannot be empty")
	}
	return d
}

func (p *parser) tile(line int) *Tile {
	t := &Tile{Name: p.ident(), Line: line}
	p.expect("{")
	for y := 0; y < 8; y++ {
		row := p.peek()
		if row.Kind != lexer.String || len(row.Text) != 8 {
			p.fail("a tile needs 8 strings of 8 pixels")
		}
		for x, c := range row.Text {
			var v int
			switch {
			case c == '.':
			case c >= '0' && c <= '3':
				v = int(c - '0')
			default:
				p.fail("pixel must be one of . 0 1 2 3")
			}
			t.Data[y*2] |= byte((v & 1) << (7 - x))
			t.Data[y*2+1] |= byte((v >> 1) << (7 - x))
		}
		p.next()
	}
	p.expect("}")
	return t
}

func (p *parser) function(line int) *Func {
	f := &Func{Name: p.ident(), Line: line}
	p.expect("(")
	for !p.accept(")") {
		v := &Var{Line: p.peek().Line, Name: p.ident()}
		p.expect(":")
		v.Type = p.anyType()
		f.Params = append(f.Params, v)
		if !p.accept(",") {
			p.expect(")")
			break
		}
	}
	if p.accept(":") {
		f.Ret = p.anyType()
	}
	f.Body = p.block()
	return f
}

func (p *parser) block() []*Stmt {
	p.expect("{")
	var out []*Stmt
	for !p.accept("}") {
		out = append(out, p.stmt())
	}
	return out
}

func (p *parser) stmt() *Stmt {
	s := &Stmt{Line: p.peek().Line}
	switch {
	case p.accept("var"):
		s.Op, s.Var = "var", p.varDecl(s.Line)
	case p.accept("if"):
		s.Op, s.Value, s.Body = "if", p.expr(0), p.block()
		if p.accept("else") {
			if p.peek().Text == "if" {
				s.Else = []*Stmt{p.stmt()}
			} else {
				s.Else = p.block()
			}
		}
	case p.accept("while"):
		s.Op, s.Value, s.Body = "while", p.expr(0), p.block()
	case p.accept("loop"):
		s.Op, s.Body = "while", p.block()
	case p.accept("break"):
		s.Op = "break"
	case p.accept("continue"):
		s.Op = "continue"
	case p.accept("asm"):
		s.Op = "asm"
		p.expect("{")
		for p.peek().Kind == lexer.String {
			s.Asm = append(s.Asm, p.next().Text)
		}
		p.expect("}")
	case p.accept("return"):
		s.Op = "return"
		// A value must start on the same line as "return".
		if t := p.peek(); t.Line == s.Line && t.Text != "}" {
			s.Value = p.expr(0)
		}
	default:
		e := p.expr(0)
		switch op := p.peek().Text; op {
		case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=":
			p.next()
			if e.Op != "name" && e.Op != "index" {
				p.fail("cannot assign to this expression")
			}
			s.Op, s.Target, s.Assign, s.Value = "assign", e, op, p.expr(0)
		default:
			if e.Op != "call" {
				p.fail("expression is not a statement")
			}
			s.Op, s.Value = "expr", e
		}
	}
	return s
}

var precedence = map[string]int{
	"||": 1, "&&": 2,
	"==": 3, "!=": 3, "<": 3, "<=": 3, ">": 3, ">=": 3,
	"+": 4, "-": 4, "|": 4, "^": 4,
	"*": 5, "/": 5, "%": 5, "<<": 5, ">>": 5, "&": 5,
}

func (p *parser) expr(min int) *Expr {
	left := p.unary()
	for {
		t := p.peek()
		prec := precedence[t.Text]
		if t.Kind != lexer.Punct || prec <= min {
			return left
		}
		p.next()
		left = &Expr{Op: t.Text, Args: []*Expr{left, p.expr(prec)}, Line: t.Line}
	}
}

func (p *parser) unary() *Expr {
	t := p.peek()
	e := &Expr{Line: t.Line}
	switch {
	case p.accept("!"):
		e.Op, e.Args = "!", []*Expr{p.unary()}
	case p.accept("-"):
		e.Op, e.Args = "neg", []*Expr{p.unary()}
	case p.accept("("):
		e = p.expr(0)
		p.expect(")")
	case t.Kind == lexer.Number:
		p.next()
		e.Op, e.Num = "num", t.Value
	case p.accept("true"):
		e.Op, e.Name = "bool", "true"
		e.Num = 1
	case p.accept("false"):
		e.Op = "bool"
	case p.accept("pad"):
		p.expect(".")
		e.Op, e.Name = "pad", p.ident()
	default:
		e.Op, e.Name = "name", p.ident()
		if p.accept("(") {
			e.Op = "call"
			for !p.accept(")") {
				e.Args = append(e.Args, p.expr(0))
				if !p.accept(",") {
					p.expect(")")
					break
				}
			}
		} else if p.accept("[") {
			e.Op, e.Args = "index", []*Expr{p.expr(0)}
			p.expect("]")
		}
		if e.Op != "call" && p.accept(".") {
			e.Field = p.ident()
			for p.accept(".") {
				e.Field += "." + p.ident()
			}
			if p.accept("[") {
				e.Sub = p.expr(0)
				p.expect("]")
			}
		}
	}
	return e
}
