package ui

import (
	"encoding/json"
	"os"
	"testing"
)

// The colours against the original Rust code's output
// (testdata/rust-colors.json: extension, colour, border at 0.55).
func TestColorsMatchRust(t *testing.T) {
	b, err := os.ReadFile("testdata/rust-colors.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct{ Colors [][3]json.RawMessage }
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Colors) < 300 {
		t.Fatal("golden file too short")
	}
	for _, c := range g.Colors {
		var ext string
		var col, border [3]uint8
		json.Unmarshal(c[0], &ext)
		json.Unmarshal(c[1], &col)
		json.Unmarshal(c[2], &border)
		if got := colorForExtension(ext); [3]uint8(got) != col {
			t.Errorf("colour of %q = %v, Rust %v", ext, got, col)
		}
		// The page darkens borders with the same float32 product; check the rule here.
		var d [3]uint8
		for i, v := range col {
			d[i] = toU8(float32(v) * float32(0.55))
		}
		if d != border {
			t.Errorf("border of %q = %v, Rust %v", ext, d, border)
		}
	}
}
