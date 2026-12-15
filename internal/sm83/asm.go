// Package sm83 is a tiny assembler for the Game Boy CPU.
package sm83

import "fmt"

type fixup struct {
	at       int
	label    string
	relative bool
}

// Asm collects machine code that will be placed at Origin.
type Asm struct {
	Origin int
	Code   []byte
	labels map[string]int
	fixups []fixup
}

func New(origin int) *Asm { return &Asm{Origin: origin, labels: map[string]int{}} }

// B appends raw bytes.
func (a *Asm) B(b ...byte) { a.Code = append(a.Code, b...) }

// W appends an opcode followed by a little-endian 16-bit operand.
func (a *Asm) W(op byte, v int) { a.B(op, byte(v), byte(v>>8)) }

// Label marks the current position.
func (a *Asm) Label(name string) { a.labels[name] = a.Origin + len(a.Code) }

// Abs appends an opcode with the absolute address of a label.
func (a *Asm) Abs(op byte, label string) {
	a.fixups = append(a.fixups, fixup{len(a.Code) + 1, label, false})
	a.W(op, 0)
}

// Rel appends a relative jump to a label.
func (a *Asm) Rel(op byte, label string) {
	a.fixups = append(a.fixups, fixup{len(a.Code) + 1, label, true})
	a.B(op, 0)
}

// Bank returns a second assembler placed at origin that shares a's labels.
func (a *Asm) Bank(origin int) *Asm { return &Asm{Origin: origin, labels: a.labels} }

// Link resolves all label references.
func (a *Asm) Link() error {
	for _, f := range a.fixups {
		target, ok := a.labels[f.label]
		if !ok {
			return fmt.Errorf("undefined label %q", f.label)
		}
		if f.relative {
			d := target - (a.Origin + f.at + 1)
			if d < -128 || d > 127 {
				return fmt.Errorf("relative jump to %q out of range", f.label)
			}
			a.Code[f.at] = byte(d)
		} else {
			a.Code[f.at], a.Code[f.at+1] = byte(target), byte(target>>8)
		}
	}
	return nil
}
