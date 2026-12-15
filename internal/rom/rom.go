// Package rom wraps machine code into a 32 KiB cartridge image.
package rom

import (
	"fmt"
	"strings"
)

const (
	Size  = 0x8000
	Start = 0x0150 // first address available to code
)

// The boot ROM refuses to start a cartridge without this bitmap.
var logo = []byte{
	0xCE, 0xED, 0x66, 0x66, 0xCC, 0x0D, 0x00, 0x0B, 0x03, 0x73, 0x00, 0x83,
	0x00, 0x0C, 0x00, 0x0D, 0x00, 0x08, 0x11, 0x1F, 0x88, 0x89, 0x00, 0x0E,
	0xDC, 0xCC, 0x6E, 0xE6, 0xDD, 0xDD, 0xD9, 0x99, 0xBB, 0xBB, 0x67, 0x63,
	0x6E, 0x0E, 0xEC, 0xCC, 0xDD, 0xDC, 0x99, 0x9F, 0xBB, 0xB9, 0x33, 0x3E,
}

// Build places code at Start and fills in the header and checksums.
func Build(title string, code []byte) ([]byte, error) {
	if len(code) > Size-Start {
		return nil, fmt.Errorf("program is %d bytes, the limit is %d", len(code), Size-Start)
	}
	r := make([]byte, Size)
	copy(r[0x100:], []byte{0x00, 0xC3, Start & 0xFF, Start >> 8}) // nop; jp Start
	copy(r[0x104:], logo)
	t := []byte(strings.ToUpper(title))
	if len(t) > 15 {
		t = t[:15]
	}
	copy(r[0x134:], t)
	r[0x14A] = 1 // sold outside Japan
	copy(r[Start:], code)
	var h byte
	for _, b := range r[0x134:0x14D] {
		h = h - b - 1
	}
	r[0x14D] = h
	var sum uint16
	for _, b := range r {
		sum += uint16(b)
	}
	r[0x14E], r[0x14F] = byte(sum>>8), byte(sum)
	return r, nil
}
