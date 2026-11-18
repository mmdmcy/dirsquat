// Package core holds dirsquat's engine without any UI: the arena tree, the
// parallel scanner, the squarified treemap layout and the size formats.
package core

import (
	"path/filepath"
	"sort"
	"strings"
)

// NodeID is an index into Tree.Nodes. IDs never change once given out, so a
// later snapshot of the same scan keeps every earlier ID valid.
type NodeID = uint32

// Node is one file or folder.
type Node struct {
	Name     string
	Parent   NodeID // meaningless for the root; see HasParent
	Children []NodeID
	// Size is the logical size in bytes; for folders the sum of the children.
	Size  uint64
	IsDir bool
	// Ext is the lowercased extension without the dot ("" for folders or none).
	Ext       string
	HasParent bool
}

// Tree is an arena of nodes; node 0 is the scanned folder itself.
type Tree struct {
	RootPath string
	Nodes    []Node
	Root     NodeID
}

// NewTree starts a tree whose root is rootPath. The root's name is the last
// path element, or the whole path for a volume root such as "/" or "C:\".
func NewTree(rootPath string) *Tree {
	return &Tree{
		RootPath: rootPath,
		Nodes:    []Node{{Name: rootName(rootPath), IsDir: true}},
	}
}

func rootName(p string) string {
	_, file := filepath.Split(p)
	if file == "" {
		return p
	}
	return file
}

// Get returns the node with this ID.
func (t *Tree) Get(id NodeID) *Node { return &t.Nodes[id] }

// AddChild appends a node under parent and returns its ID.
func (t *Tree) AddChild(parent NodeID, name string, size uint64, isDir bool, ext string) NodeID {
	id := NodeID(len(t.Nodes))
	t.Nodes = append(t.Nodes, Node{Name: name, Parent: parent, HasParent: true, Size: size, IsDir: isDir, Ext: ext})
	t.Nodes[parent].Children = append(t.Nodes[parent].Children, id)
	return id
}

// PathOf is the full filesystem path of a node.
func (t *Tree) PathOf(id NodeID) string {
	var parts []string
	for cur := id; cur != t.Root; cur = t.Nodes[cur].Parent {
		parts = append(parts, t.Nodes[cur].Name)
		if !t.Nodes[cur].HasParent {
			break
		}
	}
	p := t.RootPath
	for i := len(parts) - 1; i >= 0; i-- {
		p = joinPath(p, parts[i])
	}
	return p
}

// joinPath appends one element the way Rust's PathBuf::push does for a plain
// name: one separator, none doubled after a root such as "/".
func joinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	if strings.HasSuffix(dir, string(filepath.Separator)) || strings.HasSuffix(dir, "/") {
		return dir + name
	}
	return dir + string(filepath.Separator) + name
}

// RecomputeSizes sets every folder's size to the sum of its children, bottom up.
func (t *Tree) RecomputeSizes() {
	order := make([]NodeID, 0, len(t.Nodes))
	stack := []NodeID{t.Root}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		order = append(order, id)
		stack = append(stack, t.Nodes[id].Children...)
	}
	for i := len(order) - 1; i >= 0; i-- {
		n := &t.Nodes[order[i]]
		if !n.IsDir {
			continue
		}
		var sum uint64
		for _, c := range n.Children {
			sum += t.Nodes[c].Size
		}
		n.Size = sum
	}
}

// ChildrenBySize lists the children of id, largest first, then by name.
func (t *Tree) ChildrenBySize(id NodeID) []NodeID {
	kids := append([]NodeID(nil), t.Nodes[id].Children...)
	sort.Slice(kids, func(i, j int) bool {
		a, b := &t.Nodes[kids[i]], &t.Nodes[kids[j]]
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		return a.Name < b.Name
	})
	return kids
}

// Breadcrumbs is the chain from the root to id, both included.
func (t *Tree) Breadcrumbs(id NodeID) []NodeID {
	var chain []NodeID
	for cur := id; ; cur = t.Nodes[cur].Parent {
		chain = append(chain, cur)
		if !t.Nodes[cur].HasParent {
			break
		}
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

// clone copies the arena. Children slices are shared: the scanner only ever
// appends to them, and a copy reads only up to its own length.
func (t *Tree) clone() *Tree {
	return &Tree{RootPath: t.RootPath, Nodes: append([]Node(nil), t.Nodes...), Root: t.Root}
}

// ExtensionOf is the lowercased extension of a file name, without the dot,
// following Rust's Path::extension: none for ".bashrc" or "name.".
func ExtensionOf(name string) string {
	if name == ".." {
		return ""
	}
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	return asciiLower(name[i+1:])
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
