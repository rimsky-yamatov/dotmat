package rom

import "testing"

func TestBuild(t *testing.T) {
	r, err := Build("test", false, []byte{0x76})
	if err != nil {
		t.Fatal(err)
	}
	if len(r) != Size || r[Start] != 0x76 || string(r[0x134:0x138]) != "TEST" {
		t.Fatal("unexpected image")
	}
	var h byte
	for _, b := range r[0x134:0x14D] {
		h = h - b - 1
	}
	if h != r[0x14D] {
		t.Fatal("bad header checksum")
	}
	if _, err := Build("x", false, make([]byte, Size)); err == nil {
		t.Fatal("expected size error")
	}
}
