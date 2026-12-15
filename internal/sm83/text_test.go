package sm83

import (
	"bytes"
	"testing"
)

func TestEncode(t *testing.T) {
	value := func(s string) (int, bool) { return 0xC100, s == "score" }
	cases := map[string][]byte{
		"ld a, 5":         {0x3E, 5},
		"ld (score), a":   {0xEA, 0x00, 0xC1},
		"LD B, A":         {0x47},
		"add a, b":        {0x80},
		"xor a":           {0xAF},
		"swap a":          {0xCB, 0x37},
		"bit 7, h":        {0xCB, 0x7C},
		"inc hl":          {0x23},
		"push af":         {0xF5},
		"ldh (0xFF47), a": {0xE0, 0x47},
	}
	for line, want := range cases {
		got, err := Encode(line, value)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%q: got % X, %v", line, got, err)
		}
	}
	for _, line := range []string{"jp 0", "ld (hl), (hl)", "ld a, 999", ""} {
		if _, err := Encode(line, value); err == nil {
			t.Errorf("%q: expected an error", line)
		}
	}
}
