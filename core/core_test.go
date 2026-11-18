package core

import (
	"encoding/json"
	"math"
	"os"
	"runtime"
	"strconv"
	"testing"
)

// The formats against what the original Rust code printed for the same input
// (testdata/rust-formats.json was written by it).
func TestFormatsMatchRust(t *testing.T) {
	var g struct {
		Bytes     [][2]any    `json:"bytes"`
		Durations [][2]any    `json:"durations"`
		Exts      [][2]string `json:"exts"`
	}
	b, err := os.ReadFile("testdata/rust-formats.json")
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytesReader(b))
	dec.UseNumber()
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	for _, c := range g.Bytes {
		n, _ := strconv.ParseUint(string(c[0].(json.Number)), 10, 64)
		if got := FormatBytes(n); got != c[1] {
			t.Errorf("FormatBytes(%d) = %q, Rust %q", n, got, c[1])
		}
	}
	for _, c := range g.Durations {
		n, _ := strconv.ParseUint(string(c[0].(json.Number)), 10, 64)
		if got := FormatDuration(n); got != c[1] {
			t.Errorf("FormatDuration(%d) = %q, Rust %q", n, got, c[1])
		}
	}
	for _, c := range g.Exts {
		if got := ExtensionOf(c[0]); got != c[1] {
			t.Errorf("ExtensionOf(%q) = %q, Rust %q", c[0], got, c[1])
		}
	}
	if len(g.Bytes) < 600 || len(g.Durations) < 10 || len(g.Exts) < 10 {
		t.Fatal("golden file too short")
	}
}

// The treemap against the original Rust layout, bit for bit
// (testdata/rust-treemap.json: 30 trees, 5 bounds each).
func TestLayoutMatchesRust(t *testing.T) {
	var cases []struct {
		Sizes   []json.Number
		Layouts []struct {
			Bounds [4]uint32
			Rects  [][5]uint32
		}
	}
	b, err := os.ReadFile("testdata/rust-treemap.json")
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytesReader(b))
	dec.UseNumber()
	if err := dec.Decode(&cases); err != nil {
		t.Fatal(err)
	}
	n := 0
	for ci, c := range cases {
		tr := NewTree("/t")
		for i, s := range c.Sizes {
			v, _ := s.Int64()
			tr.AddChild(0, "n"+itoa(i), uint64(v), false, "")
		}
		tr.RecomputeSizes()
		for _, l := range c.Layouts {
			f := func(i int) float32 { return math.Float32frombits(l.Bounds[i]) }
			got := Layout(tr, 0, f(0), f(1), f(2), f(3))
			if len(got) != len(l.Rects) {
				t.Fatalf("case %d: %d rects, Rust %d", ci, len(got), len(l.Rects))
			}
			for i, r := range got {
				want := l.Rects[i]
				have := [5]uint32{r.Node, math.Float32bits(r.X), math.Float32bits(r.Y), math.Float32bits(r.W), math.Float32bits(r.H)}
				if have != want {
					t.Fatalf("case %d rect %d: %v, Rust %v", ci, i, have, want)
				}
				n++
			}
		}
	}
	if n < 1000 {
		t.Fatalf("only %d rects compared", n)
	}
}

func TestLayoutCoversArea(t *testing.T) {
	tr := NewTree("/tmp")
	tr.AddChild(0, "big", 600, false, "bin")
	tr.AddChild(0, "med", 300, false, "txt")
	tr.AddChild(0, "small", 100, false, "log")
	tr.AddChild(0, "zero", 0, false, "log")
	tr.RecomputeSizes()
	rects := Layout(tr, 0, 0, 0, 100, 50)
	if len(rects) != 3 {
		t.Fatalf("%d rects, want 3 (the empty file gets none)", len(rects))
	}
	var area float32
	for _, r := range rects {
		area += r.W * r.H
		if r.W <= 0 || r.H <= 0 {
			t.Errorf("empty rect %+v", r)
		}
	}
	if math.Abs(float64(area-5000)) > 1 {
		t.Errorf("area %v, want 5000", area)
	}
	if Layout(NewTree("/x"), 0, 0, 0, 100, 100) != nil {
		t.Error("an empty folder has rects")
	}
	if Layout(tr, 0, 0, 0, 0, 100) != nil {
		t.Error("zero width has rects")
	}
}

func TestTreePathsAndSizes(t *testing.T) {
	tr := NewTree("/tmp/root")
	a := tr.AddChild(0, "a", 0, true, "")
	tr.AddChild(a, "one.txt", 100, false, "txt")
	tr.AddChild(a, "two.bin", 50, false, "bin")
	tr.RecomputeSizes()
	if tr.Get(a).Size != 150 || tr.Get(0).Size != 150 {
		t.Errorf("sizes %d %d", tr.Get(a).Size, tr.Get(0).Size)
	}
	if runtime.GOOS != "windows" {
		if p := tr.PathOf(a); p != "/tmp/root/a" {
			t.Errorf("PathOf = %q", p)
		}
		if p := NewTree("/").PathOf(0); p != "/" {
			t.Errorf("root PathOf = %q", p)
		}
		if n := NewTree("/").Nodes[0].Name; n != "/" {
			t.Errorf("root name = %q", n)
		}
		r := NewTree("/")
		x := r.AddChild(0, "usr", 0, true, "")
		if p := r.PathOf(x); p != "/usr" {
			t.Errorf("PathOf under / = %q", p)
		}
	}
	if bc := tr.Breadcrumbs(tr.Get(a).Children[1]); len(bc) != 3 || bc[0] != 0 || bc[1] != a {
		t.Errorf("breadcrumbs %v", bc)
	}
	kids := tr.ChildrenBySize(a)
	if tr.Get(kids[0]).Name != "one.txt" {
		t.Errorf("children by size %v", kids)
	}
}
