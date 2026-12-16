// Package compiler type-checks a Dotmat program and emits SM83 code.
//
// Every expression leaves its value in HL. All variables, including locals
// and parameters, live at fixed WRAM addresses, so recursion is rejected.
package compiler

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/rimsky-yamatov/dotmat/internal/parser"
	"github.com/rimsky-yamatov/dotmat/internal/rom"
	"github.com/rimsky-yamatov/dotmat/internal/sm83"
)

// Types of numeric constants, named after what they can be assigned to.
const (
	untyped  = "const"    // 0..127: any integer type
	byteLit  = "byte"     // 128..255: u8 or u16
	negative = "negative" // -128..-1: i8 only
)

type symbol struct {
	kind  string // "var", "const", "tile", "func"
	typ   string
	addr  int
	len   int
	value int
	fn    *function
	rec   *record
	bank  int
}

type field struct {
	typ    string
	offset int
	len    int
}

type record struct {
	fields map[string]field
	size   int
}

type function struct {
	decl   *parser.Func
	params []*symbol
	calls  map[string]bool
	result *symbol // buffer for a struct return value
}

type loop struct{ start, end string }

// blob is constant bytes placed in ROM after the code.
type blob struct {
	label string
	bank  int
	bytes []byte
}

type compiler struct {
	asm     *sm83.Asm
	records map[string]*record
	blobs   []blob
	save    bool // the program uses cartridge RAM
	globals map[string]*symbol
	scopes  []map[string]*symbol
	fn      *function
	loops   []loop
	ram     int
	labels  int
}

type failure struct{ error }

func fail(line int, format string, args ...any) {
	panic(failure{fmt.Errorf("line %d: "+format, append([]any{line}, args...)...)})
}

var builtins = map[string]int{
	"lcd_on": 0, "lcd_off": 0, "wait_vblank": 0, "load_tile": 2,
	"set_bg": 3, "sprite": 4, "peek": 1, "poke": 2, "save_read": 1, "save_write": 2, "load_map": 1, "tone": 1, "noise": 0, "sound_off": 0, "i8": 1, "u8": 1, "u16": 1,
}

var buttons = map[string]byte{
	"right": 0, "left": 1, "up": 2, "down": 3, "a": 4, "b": 5, "select": 6, "start": 7,
}

// Compile turns source code into a ROM image.
func Compile(title, src string) (image []byte, err error) {
	prog, err := parser.Parse(src)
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
	c := &compiler{asm: sm83.New(rom.Start), globals: map[string]*symbol{}, records: map[string]*record{}, ram: ramStart}
	funcs := c.declare(prog)

	c.boot()
	for _, v := range prog.Vars {
		if v.List != nil {
			c.initArray(c.globals[v.Name], v)
		} else if v.Init != nil {
			s := c.globals[v.Name]
			c.assignable(s.typ, c.expr(v.Init), v.Line)
			c.store(s)
		}
	}
	c.asm.Abs(0xCD, "fn_main")
	c.asm.Label("halt")
	c.asm.Rel(0x18, "halt")

	var banks []*sm83.Asm
	home := c.asm
	for _, f := range funcs {
		if n := f.decl.Bank; n > 0 {
			for len(banks) < n {
				banks = append(banks, home.Bank(rom.BankSize))
			}
			c.asm = banks[n-1]
		}
		c.function(f)
		c.asm = home
		if f.decl.Bank > 0 {
			c.farStub(f.decl)
		}
	}
	checkRecursion(funcs)
	c.runtime()
	for _, t := range prog.Tiles {
		out := c.asm
		if t.Bank > 0 {
			for len(banks) < t.Bank {
				banks = append(banks, c.asm.Bank(rom.BankSize))
			}
			out = banks[t.Bank-1]
		}
		out.Label("tile_" + t.Name)
		out.B(t.Data[:]...)
	}
	for _, b := range c.blobs {
		out := c.asm
		if b.bank > 0 {
			for len(banks) < b.bank {
				banks = append(banks, c.asm.Bank(rom.BankSize))
			}
			out = banks[b.bank-1]
		}
		out.Label(b.label)
		out.B(b.bytes...)
	}
	if err := c.asm.Link(); err != nil {
		return nil, err
	}
	var code [][]byte
	for _, b := range banks {
		if err := b.Link(); err != nil {
			return nil, err
		}
		code = append(code, b.Code)
	}
	return rom.Build(title, c.save, c.asm.Code, code...)
}

func (c *compiler) declare(prog *parser.Program) []*function {
	add := func(name string, s *symbol, line int) {
		_, builtin := builtins[name]
		if c.globals[name] != nil || builtin {
			fail(line, "%q is already defined", name)
		}
		c.globals[name] = s
	}
	for _, k := range prog.Consts {
		v, ok := c.constant(k.Value)
		if !ok {
			fail(k.Line, "value of %q is not constant", k.Name)
		}
		add(k.Name, &symbol{kind: "const", value: v}, k.Line)
	}
	for _, s := range prog.Structs {
		if c.records[s.Name] != nil {
			fail(s.Line, "struct %q is already defined", s.Name)
		}
		r := &record{fields: map[string]field{}}
		for _, f := range s.Fields {
			if _, dup := r.fields[f.Name]; dup {
				fail(f.Line, "duplicate field %q", f.Name)
			}
			r.fields[f.Name] = field{f.Type, r.size, f.Len}
			switch f.Type {
			case "u8", "i8", "u16", "bool":
				r.size += sizeOf(f.Type) * max(f.Len, 1)
			default:
				if f.Len > 0 {
					fail(f.Line, "array fields must have a basic type")
				}
				inner := c.records[f.Type] // must be declared earlier
				if inner == nil {
					fail(f.Line, "unknown type %q", f.Type)
				}
				for name, x := range inner.fields {
					r.fields[f.Name+"."+name] = field{x.typ, r.size + x.offset, x.len}
				}
				r.size += inner.size
			}
		}
		if r.size == 0 {
			fail(s.Line, "struct %q is empty", s.Name)
		}
		c.records[s.Name] = r
	}
	for _, v := range prog.Vars {
		add(v.Name, c.alloc(v), v.Line)
	}
	for _, d := range prog.Data {
		add(d.Name, &symbol{kind: "data", typ: d.Type, len: len(d.Values), bank: d.Bank}, d.Line)
		c.blobs = append(c.blobs, blob{"data_" + d.Name, d.Bank, c.encode(d.Type, d.Values, d.Line)})
	}
	for _, t := range prog.Tiles {
		add(t.Name, &symbol{kind: "tile", value: t.Bank}, t.Line)
	}
	var funcs []*function
	for _, d := range prog.Funcs {
		f := &function{decl: d, calls: map[string]bool{}}
		for _, p := range d.Params {
			f.params = append(f.params, c.alloc(p))
		}
		switch d.Ret {
		case "", "u8", "i8", "u16", "bool":
		default:
			f.result = c.alloc(&parser.Var{Name: d.Name, Type: d.Ret, Line: d.Line})
		}
		add(d.Name, &symbol{kind: "func", typ: d.Ret, fn: f}, d.Line)
		funcs = append(funcs, f)
	}
	if m := c.globals["main"]; m == nil || m.kind != "func" || len(m.fn.params) > 0 || m.typ != "" || m.fn.decl.Bank != 0 {
		fail(1, "fn main() is required (outside any bank)")
	}
	return funcs
}

func sizeOf(typ string) int {
	if typ == "u16" {
		return 2
	}
	return 1
}

func (c *compiler) alloc(v *parser.Var) *symbol {
	s := &symbol{kind: "var", typ: v.Type, addr: c.ram, len: v.Len}
	size := sizeOf(v.Type)
	switch v.Type {
	case "u8", "i8", "u16", "bool":
	default:
		if s.rec = c.records[v.Type]; s.rec == nil {
			fail(v.Line, "unknown type %q", v.Type)
		}
		if v.Init != nil {
			fail(v.Line, "structs cannot have an initializer")
		}
		size = s.rec.size
	}
	c.ram += size * max(v.Len, 1)
	if c.ram > ramEnd {
		fail(v.Line, "out of RAM")
	}
	return s
}

// encode turns constant expressions into the bytes of a table.
func (c *compiler) encode(typ string, values []*parser.Expr, line int) []byte {
	var out []byte
	for _, e := range values {
		v, ok := c.constant(e)
		from := untyped
		switch {
		case e.Op == "bool":
			v, ok, from = e.Num, true, "bool"
		case v < 0:
			from = negative
		case v > 0xFF:
			from = "u16"
		case v > 127:
			from = byteLit
		}
		if !ok {
			fail(line, "table values must be constant")
		}
		c.assignable(typ, from, line)
		out = append(out, byte(v))
		if typ == "u16" {
			out = append(out, byte(v>>8))
		}
	}
	return out
}

// initArray copies a constant initializer from bank 0 into RAM.
func (c *compiler) initArray(s *symbol, v *parser.Var) {
	if len(v.List) != s.len || s.rec != nil {
		fail(v.Line, "%q needs exactly %d basic values", v.Name, s.len)
	}
	b := blob{"init_" + c.label(), 0, c.encode(s.typ, v.List, v.Line)}
	c.blobs = append(c.blobs, b)
	c.asm.Abs(0x21, b.label)
	c.asm.W(0x11, s.addr)
	c.copyBytes(len(b.bytes))
}

// constant evaluates an expression at compile time.
func (c *compiler) constant(e *parser.Expr) (int, bool) {
	switch e.Op {
	case "num":
		return e.Num, true
	case "name":
		if s := c.lookup(e.Name); s != nil && s.kind == "const" {
			return s.value, true
		}
		return 0, false
	}
	if e.Op == "neg" {
		v, ok := c.constant(e.Args[0])
		if ok && v > 128 {
			fail(e.Line, "constant -%d does not fit in i8", v)
		}
		return -v, ok
	}
	if len(e.Args) != 2 || e.Op == "call" {
		return 0, false
	}
	x, ok := c.constant(e.Args[0])
	y, ok2 := c.constant(e.Args[1])
	if !ok || !ok2 {
		return 0, false
	}
	var v int
	switch e.Op {
	case "+":
		v = x + y
	case "-":
		v = x - y
	case "*":
		v = x * y
	case "/", "%":
		if y == 0 {
			fail(e.Line, "division by zero")
		}
		if v = x / y; e.Op == "%" {
			v = x % y
		}
	case "&":
		v = x & y
	case "|":
		v = x | y
	case "^":
		v = x ^ y
	case "<<":
		v = x << min(y, 16)
	case ">>":
		v = x >> min(y, 16)
	default:
		return 0, false
	}
	if v < -128 || v > 0xFFFF {
		fail(e.Line, "constant %d is out of range", v)
	}
	return v, true
}

// notes are predefined period values for tone; programs may shadow them.
var notes = map[string]int{
	"NOTE_C4": 1547, "NOTE_D4": 1602, "NOTE_E4": 1650, "NOTE_F4": 1673,
	"NOTE_G4": 1714, "NOTE_A4": 1750, "NOTE_B4": 1783, "NOTE_C5": 1798,
}

func (c *compiler) lookup(name string) *symbol {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if s := c.scopes[i][name]; s != nil {
			return s
		}
	}
	if s := c.globals[name]; s != nil {
		return s
	}
	if v, ok := notes[name]; ok {
		return &symbol{kind: "const", value: v}
	}
	return nil
}

func (c *compiler) label() string {
	c.labels++
	return fmt.Sprintf("L%d", c.labels)
}

func (c *compiler) function(f *function) {
	c.fn = f
	scope := map[string]*symbol{}
	for i, p := range f.decl.Params {
		scope[p.Name] = f.params[i]
	}
	c.scopes = []map[string]*symbol{scope}
	if f.decl.Bank > 0 {
		c.asm.Label("body_" + f.decl.Name)
	} else {
		c.asm.Label("fn_" + f.decl.Name)
	}
	c.block(f.decl.Body)
	if f.decl.Ret != "" && !returns(f.decl.Body) {
		fail(f.decl.Line, "%q must end with return", f.decl.Name)
	}
	c.asm.B(0xC9)
	c.scopes = nil
}

// farStub lives in bank 0: it maps the function's bank, calls it and maps the
// caller's bank back. HL, the return value, is left alone.
func (c *compiler) farStub(f *parser.Func) {
	a := c.asm
	switchTo := func() {
		a.W(0xEA, curBank)
		a.W(0xEA, 0x2000) // MBC1 bank register
	}
	a.Label("fn_" + f.Name)
	a.W(0xFA, curBank)
	a.B(0xF5, 0x3E, byte(f.Bank)) // push af; ld a,bank
	switchTo()
	a.Abs(0xCD, "body_"+f.Name)
	a.B(0xF1) // pop af
	switchTo()
	a.B(0xC9)
}

func returns(body []*parser.Stmt) bool {
	if len(body) == 0 {
		return false
	}
	s := body[len(body)-1]
	return s.Op == "return" || s.Op == "if" && returns(s.Body) && returns(s.Else)
}

func (c *compiler) block(body []*parser.Stmt) {
	c.scopes = append(c.scopes, map[string]*symbol{})
	for _, s := range body {
		c.stmt(s)
	}
	c.scopes = c.scopes[:len(c.scopes)-1]
}

// jumpIfFalse evaluates a condition and jumps when it is false.
func (c *compiler) jumpIfFalse(e *parser.Expr, label string) {
	if t := c.expr(e); t != "bool" {
		fail(e.Line, "condition must be bool, not %s", t)
	}
	c.asm.B(0x7D, 0xB7) // ld a,l; or a
	c.asm.Abs(0xCA, label)
}

func (c *compiler) stmt(s *parser.Stmt) {
	a := c.asm
	switch s.Op {
	case "var":
		v := c.alloc(s.Var)
		if s.Var.List != nil {
			c.initArray(v, s.Var)
		} else if s.Var.Init != nil {
			c.assignable(v.typ, c.expr(s.Var.Init), s.Line)
			c.store(v)
		} else {
			c.fill(v.addr, c.ram-v.addr)
		}
		c.scopes[len(c.scopes)-1][s.Var.Name] = v
	case "expr":
		c.expr(s.Value)
	case "asm":
		value := func(name string) (int, bool) {
			sym := c.lookup(name)
			switch {
			case sym != nil && sym.kind == "var":
				return sym.addr, true
			case sym != nil && sym.kind == "const":
				return sym.value, true
			}
			return 0, false
		}
		// Labels are local to one asm block.
		prefix := c.label() + "."
		defined, used := map[string]bool{}, []string{}
		for _, line := range s.Asm {
			if name, ok := strings.CutSuffix(strings.TrimSpace(line), ":"); ok {
				if defined[name] {
					fail(s.Line, "label %q is defined twice", name)
				}
				defined[name] = true
				a.Label(prefix + name)
				continue
			}
			op, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
			returns := map[string]byte{"": 0xC9, "nz": 0xC0, "z": 0xC8, "nc": 0xD0, "c": 0xD8}
			if code, ok := returns[strings.ToLower(strings.TrimSpace(rest))]; ok && strings.EqualFold(op, "ret") {
				a.B(code)
				continue
			}
			if target := strings.TrimSpace(rest); strings.EqualFold(op, "call") {
				if slices.Contains(s.Asm, target+":") {
					a.Abs(0xCD, prefix+target)
					continue
				}
				f := c.lookup(target)
				if f == nil || f.kind != "func" || len(f.fn.params) > 0 {
					fail(s.Line, "call needs a local label or a function without parameters")
				}
				c.fn.calls[target] = true
				a.Abs(0xCD, "fn_"+target)
				continue
			}
			if op = strings.ToLower(op); op == "jr" || op == "jp" {
				cond, target, ok := strings.Cut(strings.ReplaceAll(rest, " ", ""), ",")
				if !ok {
					cond, target = "", cond
				}
				codes := map[string][2]byte{"": {0x18, 0xC3}, "nz": {0x20, 0xC2}, "z": {0x28, 0xCA}, "nc": {0x30, 0xD2}, "c": {0x38, 0xDA}}
				code, ok := codes[strings.ToLower(cond)]
				if !ok || target == "" {
					fail(s.Line, "unsupported instruction %q", line)
				}
				used = append(used, target)
				if op == "jr" {
					a.Rel(code[0], prefix+target)
				} else {
					a.Abs(code[1], prefix+target)
				}
				continue
			}
			code, err := sm83.Encode(line, value)
			if err != nil {
				fail(s.Line, "%v", err)
			}
			a.B(code...)
		}
		for _, name := range used {
			if !defined[name] {
				fail(s.Line, "undefined label %q", name)
			}
		}
	case "assign":
		c.assign(s)
	case "if":
		other, end := c.label(), c.label()
		c.jumpIfFalse(s.Value, other)
		c.block(s.Body)
		a.Abs(0xC3, end)
		a.Label(other)
		c.block(s.Else)
		a.Label(end)
	case "while":
		l := loop{c.label(), c.label()}
		a.Label(l.start)
		if s.Value != nil {
			c.jumpIfFalse(s.Value, l.end)
		}
		c.loops = append(c.loops, l)
		c.block(s.Body)
		c.loops = c.loops[:len(c.loops)-1]
		a.Abs(0xC3, l.start)
		a.Label(l.end)
	case "break", "continue":
		if len(c.loops) == 0 {
			fail(s.Line, "%s outside of a loop", s.Op)
		}
		l := c.loops[len(c.loops)-1]
		if s.Op == "break" {
			a.Abs(0xC3, l.end)
		} else {
			a.Abs(0xC3, l.start)
		}
	case "return":
		ret := c.fn.decl.Ret
		if (ret == "") != (s.Value == nil) {
			fail(s.Line, "return does not match the function type")
		}
		if r := c.fn.result; r != nil {
			c.structValue(s.Value, ret)
			a.W(0x11, r.addr)
			c.copyBytes(r.rec.size)
		} else if s.Value != nil {
			c.assignable(ret, c.expr(s.Value), s.Line)
		}
		a.B(0xC9)
	}
}

func (c *compiler) assignable(dst, src string, line int) {
	ok := dst == src ||
		src == untyped && dst != "bool" ||
		src == byteLit && (dst == "u8" || dst == "u16") ||
		src == negative && dst == "i8" ||
		src == "u8" && dst == "u16"
	if !ok {
		if src == "" {
			src = "no value"
		}
		fail(line, "cannot use %s as %s", src, dst)
	}
}

// store writes HL to a scalar variable.
func (c *compiler) store(s *symbol) {
	c.asm.B(0x7D)
	c.asm.W(0xEA, s.addr)
	if s.typ == "u16" {
		c.asm.B(0x7C)
		c.asm.W(0xEA, s.addr+1)
	}
}

// address leaves the address of a variable, element or field in HL and
// returns the type stored there.
func (c *compiler) address(e *parser.Expr) string {
	s := c.lookup(e.Name)
	if s == nil || s.kind != "var" {
		fail(e.Line, "%q is not a variable", e.Name)
	}
	if (e.Op == "index") != (s.len > 0) {
		fail(e.Line, "wrong use of %q: arrays need an index, scalars take none", e.Name)
	}
	typ, size, offset := s.typ, sizeOf(s.typ), 0
	var member field
	if s.rec != nil {
		size = s.rec.size
		if e.Field != "" {
			f, ok := s.rec.fields[e.Field]
			if !ok {
				fail(e.Line, "struct %s has no field %q", s.typ, e.Field)
			}
			typ, offset, member = f.typ, f.offset, f
		}
	} else if e.Field != "" {
		fail(e.Line, "%q has no fields", e.Name)
	}
	if (e.Sub != nil) != (member.len > 0) {
		fail(e.Line, "only array fields are indexed, and they must be")
	}
	if e.Op != "index" {
		c.asm.W(0x21, s.addr+offset)
	} else {
		c.scaled(e.Args[0], s.len, size, e)
		c.asm.W(0x11, s.addr+offset)
		c.asm.B(0x19)
	}
	if e.Sub != nil {
		c.asm.B(0xE5)
		c.scaled(e.Sub, member.len, sizeOf(typ), e)
		c.asm.B(0xD1, 0x19) // pop de; add hl,de
	}
	return typ
}

// scaled leaves index*size in HL after checking a constant index.
func (c *compiler) scaled(i *parser.Expr, n, size int, e *parser.Expr) {
	if v, ok := c.constant(i); ok && (v < 0 || v >= n) {
		fail(e.Line, "index %d out of range for %q", v, e.Name)
	}
	if t := c.expr(i); t == "bool" || t == "i8" || t == "" {
		fail(e.Line, "index must be an unsigned number")
	}
	switch size {
	case 1:
	case 2:
		c.asm.B(0x29) // add hl,hl
	default:
		c.asm.W(0x11, size)
		c.asm.Abs(0xCD, "mul")
	}
}

// structValue leaves the address of a struct of the wanted type in HL.
func (c *compiler) structValue(e *parser.Expr, want string) {
	if e.Op == "call" {
		if typ := c.call(e); typ != want {
			fail(e.Line, "cannot use %s as %s", typ, want)
		}
		return
	}
	if e.Op != "name" && e.Op != "index" {
		fail(e.Line, "expected a %s", want)
	}
	if typ := c.address(e); typ != want {
		fail(e.Line, "cannot use %s as %s", typ, want)
	}
}

// copyBytes copies n bytes from HL to DE.
func (c *compiler) copyBytes(n int) {
	a, label := c.asm, c.label()
	a.W(0x01, n)
	a.Label(label)
	a.B(0x2A, 0x12, 0x13, 0x0B, 0x78, 0xB1) // ld a,(hl+); ld (de),a; inc de; dec bc
	a.Rel(0x20, label)
}

func (c *compiler) readData(s *symbol, e *parser.Expr) string {
	if e.Op != "index" || e.Field != "" {
		fail(e.Line, "data %q needs an index", e.Name)
	}
	i := e.Args[0]
	if n, ok := c.constant(i); ok && (n < 0 || n >= s.len) {
		fail(e.Line, "index %d out of range for %q", n, e.Name)
	}
	if t := c.expr(i); t == "bool" || t == "i8" || t == "" {
		fail(e.Line, "index must be an unsigned number")
	}
	if s.typ == "u16" {
		c.asm.B(0x29)
	}
	c.asm.Abs(0x11, "data_"+e.Name)
	c.asm.B(0x19)
	if s.bank == 0 {
		c.load(s.typ)
		return s.typ
	}
	c.asm.B(0x3E, byte(s.bank))
	c.asm.Abs(0xCD, "far_read")
	if s.typ != "u16" {
		c.asm.B(0x26, 0x00)
	}
	return s.typ
}

// load replaces the address in HL with the value stored there.
func (c *compiler) load(typ string) {
	if typ == "u16" {
		c.asm.B(0x2A, 0x66, 0x6F)
	} else {
		c.asm.B(0x6E, 0x26, 0x00)
	}
}

func (c *compiler) assign(s *parser.Stmt) {
	a := c.asm
	typ := c.address(s.Target)
	a.B(0xE5) // keep the address
	if r := c.records[typ]; r != nil {
		if s.Assign != "=" {
			fail(s.Line, "cannot use %s on a struct", s.Assign)
		}
		c.structValue(s.Value, typ)
		a.B(0xD1) // pop de
		c.copyBytes(r.size)
		return
	}
	if s.Assign == "=" {
		c.assignable(typ, c.expr(s.Value), s.Line)
	} else {
		if typ == "bool" {
			fail(s.Line, "cannot use %s on bool", s.Assign)
		}
		c.load(typ)
		a.B(0xE5)
		t := c.expr(s.Value)
		c.assignable(typ, t, s.Line)
		a.B(0x54, 0x5D, 0xE1)
		c.operate(strings.TrimSuffix(s.Assign, "="), typ, s.Line)
	}
	a.B(0xD1, 0x7D, 0x12) // pop de; ld a,l; ld (de),a
	if typ == "u16" {
		a.B(0x13, 0x7C, 0x12)
	}
}

// operate combines HL (left) and DE (right) into HL.
func (c *compiler) operate(op, typ string, line int) {
	a := c.asm
	bytewise := func(x, y byte) { a.B(0x7D, x, 0x6F, 0x7C, y, 0x67) }
	compare := func(swap bool, jr byte) {
		if swap {
			a.B(0xE5, 0xD5, 0xE1, 0xD1)
		}
		if typ == "i8" && op != "==" && op != "!=" {
			// Flipping the sign bits turns a signed order into an unsigned one.
			a.B(0x7D, 0xEE, 0x80, 0x6F, 0x7B, 0xEE, 0x80, 0x5F)
		}
		bytewise(0x93, 0x9A)
		if op == "==" || op == "!=" {
			a.B(0xB5) // or l
		}
		a.W(0x21, 0)
		a.B(jr, 0x01, 0x2C)
	}
	switch op {
	case "+":
		a.B(0x19)
	case "-":
		bytewise(0x93, 0x9A)
	case "&":
		bytewise(0xA3, 0xA2)
	case "|":
		bytewise(0xB3, 0xB2)
	case "^":
		bytewise(0xAB, 0xAA)
	case "*":
		a.Abs(0xCD, "mul")
	case "/", "%":
		if typ == "i8" {
			a.Abs(0xCD, "sdivmod")
		} else {
			a.Abs(0xCD, "divmod")
		}
		if op == "%" {
			a.B(0x60, 0x69) // the remainder is in BC
		}
	case "<<", ">>":
		start, end := c.label(), c.label()
		a.B(0x7B, 0xB7)
		a.Rel(0x28, end)
		a.Label(start)
		if op == "<<" {
			a.B(0x29)
		} else if typ == "i8" {
			a.B(0xCB, 0x2D) // sra l
		} else {
			a.B(0xCB, 0x3C, 0xCB, 0x1D)
		}
		a.B(0x3D)
		a.Rel(0x20, start)
		a.Label(end)
	case "==":
		compare(false, 0x20)
	case "!=":
		compare(false, 0x28)
	case "<":
		compare(false, 0x30)
	case ">=":
		compare(false, 0x38)
	case ">":
		compare(true, 0x30)
	case "<=":
		compare(true, 0x38)
	default:
		fail(line, "unsupported operator %s", op)
	}
	if typ == "u8" || typ == "i8" {
		a.B(0x26, 0x00) // wrap to 8 bits
	}
}

// expr emits code for an expression and returns its type.
func (c *compiler) expr(e *parser.Expr) string {
	a := c.asm
	if v, ok := c.constant(e); ok {
		switch {
		case v < 0:
			a.W(0x21, v&0xFF)
			return negative
		case v > 0xFF:
			a.W(0x21, v)
			return "u16"
		}
		a.W(0x21, v)
		if v > 127 {
			return byteLit
		}
		return untyped
	}
	switch e.Op {
	case "bool":
		a.W(0x21, e.Num)
		return "bool"
	case "pad":
		bit, ok := buttons[e.Name]
		if !ok {
			fail(e.Line, "unknown button pad.%s", e.Name)
		}
		a.W(0xFA, padState)
		a.W(0x21, 0)
		a.B(0xCB, 0x47+bit*8, 0x28, 0x01, 0x2C) // bit n,a; jr z; inc l
		return "bool"
	case "name", "index":
		if s := c.lookup(e.Name); s != nil && s.kind == "data" {
			return c.readData(s, e)
		}
		typ := c.address(e)
		if c.records[typ] != nil {
			fail(e.Line, "a struct can only be assigned or passed to a function")
		}
		c.load(typ)
		return typ
	case "call":
		return c.call(e)
	case "!":
		if c.expr(e.Args[0]) != "bool" {
			fail(e.Line, "! needs a bool")
		}
		a.B(0x7D, 0xEE, 0x01, 0x6F)
		return "bool"
	case "neg":
		t := c.expr(e.Args[0])
		if t == "bool" {
			fail(e.Line, "- needs a number")
		}
		if t == untyped || t == byteLit {
			t = "u8"
		}
		a.B(0x54, 0x5D)
		a.W(0x21, 0)
		c.operate("-", t, e.Line)
		return t
	case "&&", "||":
		end := c.label()
		left := c.expr(e.Args[0])
		a.B(0x7D, 0xB7)
		if e.Op == "&&" {
			a.Abs(0xCA, end)
		} else {
			a.Abs(0xC2, end)
		}
		if left != "bool" || c.expr(e.Args[1]) != "bool" {
			fail(e.Line, "%s needs bools", e.Op)
		}
		a.Label(end)
		return "bool"
	}
	left := c.expr(e.Args[0])
	a.B(0xE5)
	right := c.expr(e.Args[1])
	a.B(0x54, 0x5D, 0xE1)
	equality := e.Op == "==" || e.Op == "!="
	if (left == "bool") != (right == "bool") || left == "bool" && !equality || left == "" || right == "" {
		fail(e.Line, "invalid operands for %s", e.Op)
	}
	typ := c.common(left, right, e.Line)
	shift := e.Op == "<<" || e.Op == ">>"
	if shift && left == "i8" {
		typ = "i8"
	}
	switch e.Op {
	case "==", "!=", "<", "<=", ">", ">=":
		c.operate(e.Op, typ, e.Line)
		return "bool"
	}
	c.operate(e.Op, typ, e.Line)
	return typ
}

// common returns the type two numeric operands are combined in.
func (c *compiler) common(x, y string, line int) string {
	if x == "bool" {
		return "bool"
	}
	signed := func(t string) bool { return t == "i8" || t == negative }
	if signed(x) || signed(y) {
		ok := func(t string) bool { return signed(t) || t == untyped }
		if !ok(x) || !ok(y) {
			fail(line, "cannot mix i8 with %s and %s; convert first", x, y)
		}
		return "i8"
	}
	if x == "u16" || y == "u16" {
		return "u16"
	}
	return "u8"
}

func (c *compiler) call(e *parser.Expr) string {
	a := c.asm
	if n, ok := builtins[e.Name]; ok {
		if len(e.Args) != n {
			fail(e.Line, "%s takes %d arguments", e.Name, n)
		}
		return c.builtin(e)
	}
	s := c.lookup(e.Name)
	if s == nil || s.kind != "func" {
		fail(e.Line, "%q is not a function", e.Name)
	}
	f := s.fn
	if len(e.Args) != len(f.params) {
		fail(e.Line, "%s takes %d arguments", e.Name, len(f.params))
	}
	// Push everything first so nested calls cannot overwrite parameters.
	for i, arg := range e.Args {
		if p := f.params[i]; p.rec != nil {
			c.structValue(arg, p.typ)
		} else {
			c.assignable(p.typ, c.expr(arg), e.Line)
		}
		a.B(0xE5)
	}
	for i := len(e.Args) - 1; i >= 0; i-- {
		a.B(0xE1)
		if p := f.params[i]; p.rec != nil {
			a.W(0x11, p.addr)
			c.copyBytes(p.rec.size)
		} else {
			c.store(p)
		}
	}
	c.fn.calls[e.Name] = true
	a.Abs(0xCD, "fn_"+e.Name)
	if r := f.result; r != nil {
		// Copy out, so another call cannot overwrite this value.
		tmp := c.alloc(&parser.Var{Name: e.Name, Type: s.typ, Line: e.Line})
		a.W(0x21, r.addr)
		a.W(0x11, tmp.addr)
		c.copyBytes(r.rec.size)
		a.W(0x21, tmp.addr)
	}
	return s.typ
}

func (c *compiler) builtin(e *parser.Expr) string {
	a := c.asm
	number := func(arg *parser.Expr) {
		if t := c.expr(arg); t == "bool" || t == "" {
			fail(arg.Line, "%s needs a number", e.Name)
		}
	}
	numbers := func(args []*parser.Expr) {
		for _, arg := range args {
			number(arg)
			a.B(0xE5)
		}
		for i := len(args) - 1; i >= 0; i-- {
			a.B(0xE1, 0x7D)
			a.W(0xEA, arg0+i)
		}
	}
	switch e.Name {
	case "tone":
		number(e.Args[0])
		a.Abs(0xCD, "tone")
		return ""
	case "i8", "u8", "u16":
		from := c.expr(e.Args[0])
		if from == "" {
			fail(e.Line, "nothing to convert")
		}
		if e.Name != "u16" {
			a.B(0x26, 0x00)
		} else if from == "i8" || from == negative {
			a.B(0x7D, 0x87, 0x9F, 0x67) // sign extend into H
		}
		return e.Name
	case "peek":
		number(e.Args[0])
		c.load("u8")
		return "u8"
	case "poke":
		number(e.Args[0])
		a.B(0xE5)
		number(e.Args[1])
		a.B(0xD1, 0x7D, 0x12)
		return ""
	case "save_read":
		c.save = true
		number(e.Args[0])
		a.Abs(0xCD, "save_read")
		return "u8"
	case "save_write":
		c.save = true
		number(e.Args[0])
		a.B(0xE5)
		number(e.Args[1])
		a.B(0xD1)
		a.Abs(0xCD, "save_write")
		return ""
	case "load_map":
		s := c.lookup(e.Args[0].Name)
		if e.Args[0].Op != "name" || s == nil || s.kind != "data" || s.typ != "u8" || s.len != 360 {
			fail(e.Line, "load_map needs u8 data with 20*18 = 360 values")
		}
		a.Abs(0x11, "data_"+e.Args[0].Name)
		a.B(0x3E, byte(s.bank))
		a.Abs(0xCD, "load_map")
		return ""
	case "load_tile":
		t := c.lookup(e.Args[1].Name)
		if e.Args[1].Op != "name" || t == nil || t.kind != "tile" {
			fail(e.Line, "load_tile needs a tile name")
		}
		numbers(e.Args[:1])
		a.Abs(0x11, "tile_"+e.Args[1].Name)
		if t.value > 0 {
			a.B(0x3E, byte(t.value)) // ld a,bank
			a.Abs(0xCD, "load_tile_far")
			return ""
		}
	default:
		numbers(e.Args)
	}
	a.Abs(0xCD, e.Name)
	return ""
}

func checkRecursion(funcs []*function) {
	byName := map[string]*function{}
	for _, f := range funcs {
		byName[f.decl.Name] = f
	}
	state := map[string]int{} // 1 = on the current path, 2 = done
	var visit func(f *function)
	visit = func(f *function) {
		name := f.decl.Name
		if state[name] == 1 {
			fail(f.decl.Line, "recursion is not supported (%q)", name)
		}
		if state[name] == 2 {
			return
		}
		state[name] = 1
		var next []string
		for n := range f.calls {
			next = append(next, n)
		}
		sort.Strings(next)
		for _, n := range next {
			visit(byName[n])
		}
		state[name] = 2
	}
	for _, f := range funcs {
		visit(f)
	}
}
