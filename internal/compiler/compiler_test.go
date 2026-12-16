package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExamples(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*/src/main.dmt")
	if len(files) == 0 {
		t.Fatal("no examples found")
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Compile("test", string(src)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestErrors(t *testing.T) {
	cases := map[string]string{
		"":                                    "main",
		"fn main() { x = 1 }":                 "not a variable",
		"fn main() { var a: u8 = 300 }":       "cannot use u16",
		"fn main() { if 1 { } }":              "must be bool",
		"fn f() { f() } fn main() { f() }":    "recursion",
		"var a: [2]u8 fn main() { a[2] = 0 }": "out of range",
		"fn f(): u8 { } fn main() { }":        "must end with return",
		"fn main() { break }":                 "outside of a loop",
	}
	for src, want := range cases {
		_, err := Compile("test", src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", src, err, want)
		}
	}
}
