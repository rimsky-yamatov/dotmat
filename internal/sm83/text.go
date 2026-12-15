package sm83

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

var (
	regs  = []string{"b", "c", "d", "e", "h", "l", "(hl)", "a"}
	pairs = []string{"bc", "de", "hl", "sp"}
	stack = []string{"bc", "de", "hl", "af"}
	alu   = []string{"add", "adc", "sub", "sbc", "and", "xor", "or", "cp"}
	shift = []string{"rlc", "rrc", "rl", "rr", "sla", "sra", "swap", "srl"}
	plain = map[string]byte{
		"nop": 0x00, "rlca": 0x07, "rrca": 0x0F, "rla": 0x17, "rra": 0x1F,
		"daa": 0x27, "cpl": 0x2F, "scf": 0x37, "ccf": 0x3F, "halt": 0x76,
		"di": 0xF3, "ei": 0xFB,
	}
	// Loads that go through A.
	indirect = map[string]byte{
		"(bc),a": 0x02, "a,(bc)": 0x0A, "(de),a": 0x12, "a,(de)": 0x1A,
		"(hl+),a": 0x22, "a,(hl+)": 0x2A, "(hl-),a": 0x32, "a,(hl-)": 0x3A,
		"(c),a": 0xE2, "a,(c)": 0xF2,
	}
)

// Encode assembles one instruction. value resolves numbers and names.
// Jumps, calls and returns are not available.
func Encode(line string, value func(string) (int, bool)) ([]byte, error) {
	bad := fmt.Errorf("unsupported instruction %q", line)
	op, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	op = strings.ToLower(op)
	var args []string
	if rest = strings.ReplaceAll(rest, " ", ""); rest != "" {
		args = strings.Split(rest, ",")
	}
	// Registers are case-insensitive, names are not.
	low := make([]string, len(args))
	for i, a := range args {
		low[i] = strings.ToLower(a)
	}
	num := func(s string, lo, hi int) (int, bool) {
		n, err := strconv.ParseInt(s, 0, 32)
		v, ok := int(n), err == nil
		if !ok {
			v, ok = value(s)
		}
		return v, ok && v >= lo && v <= hi
	}
	mem := func(s string) (int, bool) {
		if len(s) < 3 || s[0] != '(' || s[len(s)-1] != ')' {
			return 0, false
		}
		return num(s[1:len(s)-1], 0, 0xFFFF)
	}
	if b, ok := plain[op]; ok && len(args) == 0 {
		return []byte{b}, nil
	}
	if i := slices.Index(alu, op); i >= 0 && len(args) > 0 {
		x := low[len(low)-1]
		if len(args) == 2 && low[0] == "hl" && op == "add" {
			if p := slices.Index(pairs, x); p >= 0 {
				return []byte{byte(0x09 + p*16)}, nil
			}
			return nil, bad
		}
		if len(args) == 2 && low[0] != "a" {
			return nil, bad
		}
		if r := slices.Index(regs, x); r >= 0 {
			return []byte{byte(0x80 + i*8 + r)}, nil
		}
		if n, ok := num(args[len(args)-1], -128, 255); ok {
			return []byte{byte(0xC6 + i*8), byte(n)}, nil
		}
		return nil, bad
	}
	if i := slices.Index(shift, op); i >= 0 && len(args) == 1 {
		if r := slices.Index(regs, low[0]); r >= 0 {
			return []byte{0xCB, byte(i*8 + r)}, nil
		}
	}
	bits := map[string]int{"bit": 0x40, "res": 0x80, "set": 0xC0}
	if base, ok := bits[op]; ok && len(args) == 2 {
		n, ok := num(args[0], 0, 7)
		if r := slices.Index(regs, low[1]); ok && r >= 0 {
			return []byte{0xCB, byte(base + n*8 + r)}, nil
		}
	}
	if (op == "inc" || op == "dec") && len(args) == 1 {
		d := byte(0)
		if op == "dec" {
			d = 1
		}
		if r := slices.Index(regs, low[0]); r >= 0 {
			return []byte{byte(0x04+r*8) + d}, nil
		}
		if p := slices.Index(pairs, low[0]); p >= 0 {
			return []byte{byte(0x03+p*16) + d*8}, nil
		}
	}
	if (op == "push" || op == "pop") && len(args) == 1 {
		if p := slices.Index(stack, low[0]); p >= 0 {
			b := byte(0xC1 + p*16)
			if op == "push" {
				b += 4
			}
			return []byte{b}, nil
		}
	}
	if op == "ldh" && len(args) == 2 {
		if low[1] == "a" {
			if n, ok := mem(args[0]); ok && n >= 0xFF00 {
				return []byte{0xE0, byte(n)}, nil
			}
		}
		if low[0] == "a" {
			if n, ok := mem(args[1]); ok && n >= 0xFF00 {
				return []byte{0xF0, byte(n)}, nil
			}
		}
	}
	if op == "ld" && len(args) == 2 {
		if b, ok := indirect[low[0]+","+low[1]]; ok {
			return []byte{b}, nil
		}
		d, s := slices.Index(regs, low[0]), slices.Index(regs, low[1])
		if d >= 0 && s >= 0 && !(d == 6 && s == 6) {
			return []byte{byte(0x40 + d*8 + s)}, nil
		}
		if low[1] == "a" {
			if n, ok := mem(args[0]); ok {
				return []byte{0xEA, byte(n), byte(n >> 8)}, nil
			}
		}
		if low[0] == "a" {
			if n, ok := mem(args[1]); ok {
				return []byte{0xFA, byte(n), byte(n >> 8)}, nil
			}
		}
		if d >= 0 {
			if n, ok := num(args[1], -128, 255); ok {
				return []byte{byte(0x06 + d*8), byte(n)}, nil
			}
		}
		if p := slices.Index(pairs, low[0]); p >= 0 {
			if n, ok := num(args[1], 0, 0xFFFF); ok {
				return []byte{byte(0x01 + p*16), byte(n), byte(n >> 8)}, nil
			}
		}
	}
	return nil, bad
}
