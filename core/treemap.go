package core

import (
	"math"
	"sort"
)

// Rect is the laid-out rectangle of one child of the zoomed folder.
type Rect struct {
	Node       NodeID
	X, Y, W, H float32
}

// Layout places the direct children of root in the bounds x, y, w, h with the
// squarified algorithm (Bruls, Huizing, van Wijk). Only children with a size
// above zero get a rectangle; the area is proportional to the size.
//
// It is the original Rust layout step for step: float32 bounds, float64 work,
// float32 results, and every product rounded where Rust rounded it (the
// explicit float64() conversions keep Go from fusing a multiply and an add).
func Layout(t *Tree, root NodeID, x, y, w, h float32) []Rect {
	if w <= 0 || h <= 0 {
		return nil
	}
	type kid struct {
		id   NodeID
		size uint64
	}
	var kids []kid
	for _, id := range t.Nodes[root].Children {
		if s := t.Nodes[id].Size; s > 0 {
			kids = append(kids, kid{id, s})
		}
	}
	if len(kids) == 0 {
		return nil
	}
	// Stable, like Rust's sort_by: equal sizes keep directory order.
	sort.SliceStable(kids, func(i, j int) bool { return kids[i].size > kids[j].size })

	var total uint64
	for _, k := range kids {
		total += k.size
	}
	if total == 0 {
		return nil
	}
	area := float64(float64(w) * float64(h))
	ids := make([]NodeID, len(kids))
	areas := make([]float64, len(kids))
	for i, k := range kids {
		ids[i] = k.id
		areas[i] = float64(float64(k.size)/float64(total)) * area
	}
	out := make([]Rect, 0, len(kids))
	return squarify(ids, areas, 0, len(ids), float64(x), float64(y), float64(w), float64(h), out)
}

func squarify(ids []NodeID, areas []float64, start, end int, x, y, w, h float64, out []Rect) []Rect {
	for {
		if start >= end || w <= 0 || h <= 0 {
			return out
		}
		if end-start == 1 {
			return append(out, Rect{ids[start], float32(x), float32(y), float32(w), float32(h)})
		}
		var total float64
		for _, a := range areas[start:end] {
			total += a
		}
		if total <= 0 {
			return out
		}

		horizontal := w >= h
		side := w
		if horizontal {
			side = h
		}

		rowEnd := start + 1
		rowArea := areas[start]
		best := worst(rowArea, 1, side)
		for rowEnd < end {
			cand := rowArea + areas[rowEnd]
			cw := worst(cand, rowEnd-start+1, side)
			if cw > best {
				break
			}
			rowArea, best = cand, cw
			rowEnd++
		}

		frac := rowArea / total
		if horizontal {
			rowW := float64(w * frac)
			out = layoutRow(ids, areas, start, rowEnd, rowArea, x, y, rowW, h, true, out)
			x += rowW
			w -= rowW
		} else {
			rowH := float64(h * frac)
			out = layoutRow(ids, areas, start, rowEnd, rowArea, x, y, w, rowH, false, out)
			y += rowH
			h -= rowH
		}
		start = rowEnd
	}
}

func layoutRow(ids []NodeID, areas []float64, start, end int, rowArea, x, y, w, h float64, horizontal bool, out []Rect) []Rect {
	offset := 0.0
	for i := start; i < end; i++ {
		frac := 0.0
		if rowArea > 0 {
			frac = areas[i] / rowArea
		}
		if horizontal {
			rh := float64(h * frac)
			out = append(out, Rect{ids[i], float32(x), float32(y + offset), float32(w), float32(rh)})
			offset += rh
		} else {
			rw := float64(w * frac)
			out = append(out, Rect{ids[i], float32(x + offset), float32(y), float32(rw), float32(h)})
			offset += rw
		}
	}
	return out
}

// worst is the worst aspect ratio in a row of n items totalling rowArea along side.
func worst(rowArea float64, n int, side float64) float64 {
	if n == 0 || side <= 0 || rowArea <= 0 {
		return math.Inf(1)
	}
	avg := rowArea / float64(n)
	if rowArea/side <= 0 {
		return math.Inf(1)
	}
	ss := float64(side * side)
	ra2 := float64(rowArea * rowArea)
	a := float64(ss*avg) / ra2
	b := ra2 / float64(ss*avg)
	return math.Max(a, b)
}
