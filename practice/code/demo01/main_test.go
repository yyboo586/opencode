package main

import "testing"

func TestRoot_ReturnsTopAncestor(t *testing.T) {
	root := &Node{ID: "root"}
	child := &Node{ID: "child"}
	grandChild := &Node{ID: "grandchild"}
	mustSetParent(t, child, root)
	mustSetParent(t, grandChild, child)

	if got := root.Root(); got != root {
		t.Fatalf("root.Root() = %v, want root %v", got, root)
	}
	if got := child.Root(); got != root {
		t.Fatalf("child.Root() = %v, want root %v", got, root)
	}
	if got := grandChild.Root(); got != root {
		t.Fatalf("grandChild.Root() = %v, want root %v", got, root)
	}
}

func TestGetChildren_ReturnsOriginalPointersAndIsolatedSlice(t *testing.T) {
	parent := &Node{ID: "parent"}
	first := &Node{ID: "first"}
	second := &Node{ID: "second"}
	mustSetParent(t, first, parent)
	mustSetParent(t, second, parent)

	kids := parent.GetChildren()
	if len(kids) != 2 {
		t.Fatalf("len(GetChildren()) = %d, want 2", len(kids))
	}
	if countNode(kids, first) != 1 || countNode(kids, second) != 1 {
		t.Fatalf("GetChildren() = %v, want original nodes first=%v second=%v", kids, first, second)
	}

	fake := &Node{ID: "fake"}
	kids[0] = fake
	kids = append(kids, fake)

	fresh := parent.GetChildren()
	if len(fresh) != 2 {
		t.Fatalf("len(parent.GetChildren()) after caller mutation = %d, want 2", len(fresh))
	}
	if countNode(fresh, first) != 1 || countNode(fresh, second) != 1 {
		t.Fatalf("parent children changed by caller slice mutation: %v", fresh)
	}
	if countNode(fresh, fake) != 0 {
		t.Fatalf("parent children contains fake node after caller mutation: %v", fresh)
	}
}

func TestSetParent_AttachRootChild(t *testing.T) {
	parent := &Node{ID: "parent"}
	child := &Node{ID: "child"}

	mustSetParent(t, child, parent)

	requireChildCount(t, parent, child, 1)
	if got := len(parent.GetChildren()); got != 1 {
		t.Fatalf("len(parent.GetChildren()) = %d, want 1", got)
	}
	if got := child.Root(); got != parent {
		t.Fatalf("child.Root() = %v, want parent %v", got, parent)
	}
}

func TestSetParent_ReparentBetweenParentsKeepsSiblingsAndSubtree(t *testing.T) {
	oldParent := &Node{ID: "old"}
	newParent := &Node{ID: "new"}
	n := &Node{ID: "n"}
	sibling := &Node{ID: "sibling"}
	grandChild := &Node{ID: "grandchild"}
	mustSetParent(t, n, oldParent)
	mustSetParent(t, sibling, oldParent)
	mustSetParent(t, grandChild, n)

	mustSetParent(t, n, newParent)

	requireChildCount(t, oldParent, n, 0)
	if got := len(oldParent.GetChildren()); got != 1 {
		t.Fatalf("len(oldParent.GetChildren()) = %d, want 1", got)
	}
	requireChildCount(t, oldParent, sibling, 1)
	if got := sibling.Root(); got != oldParent {
		t.Fatalf("sibling.Root() = %v, want oldParent %v", got, oldParent)
	}
	requireChildCount(t, newParent, n, 1)
	if got := len(newParent.GetChildren()); got != 1 {
		t.Fatalf("len(newParent.GetChildren()) = %d, want 1", got)
	}
	requireChildCount(t, n, grandChild, 1)
	if got := grandChild.Root(); got != newParent {
		t.Fatalf("grandChild.Root() = %v, want newParent %v", got, newParent)
	}
}

func TestSetParent_DetachToRoot(t *testing.T) {
	parent := &Node{ID: "parent"}
	n := &Node{ID: "n"}
	sibling := &Node{ID: "sibling"}
	mustSetParent(t, n, parent)
	mustSetParent(t, sibling, parent)

	mustSetParent(t, n, nil)

	if got := n.Root(); got != n {
		t.Fatalf("n.Root() = %v, want n %v", got, n)
	}
	requireChildCount(t, parent, n, 0)
	if got := len(parent.GetChildren()); got != 1 {
		t.Fatalf("len(parent.GetChildren()) = %d, want 1", got)
	}
	requireChildCount(t, parent, sibling, 1)
	if got := sibling.Root(); got != parent {
		t.Fatalf("sibling.Root() = %v, want parent %v", got, parent)
	}
}

func TestSetParent_SameParentIsNoOp(t *testing.T) {
	parent := &Node{ID: "parent"}
	n := &Node{ID: "n"}
	sibling := &Node{ID: "sibling"}
	mustSetParent(t, n, parent)
	mustSetParent(t, sibling, parent)

	mustSetParent(t, n, parent)

	requireChildCount(t, parent, n, 1)
	if got := len(parent.GetChildren()); got != 2 {
		t.Fatalf("len(parent.GetChildren()) = %d, want 2", got)
	}
	if got := n.Root(); got != parent {
		t.Fatalf("n.Root() = %v, want parent %v", got, parent)
	}
}

func TestSetParent_DetachRootIsNoOp(t *testing.T) {
	root := &Node{ID: "root"}

	mustSetParent(t, root, nil)

	if got := root.Root(); got != root {
		t.Fatalf("root.Root() = %v, want root %v", got, root)
	}
	if got := len(root.GetChildren()); got != 0 {
		t.Fatalf("len(root.GetChildren()) = %d, want 0", got)
	}
}

func TestSetParent_SelfParentRejected(t *testing.T) {
	n := &Node{ID: "n"}

	err := n.SetParent(n)

	if err == nil {
		t.Fatal("SetParent(self) error = nil, want error")
	}
	if got := n.Root(); got != n {
		t.Fatalf("n.Root() = %v, want n %v", got, n)
	}
	if got := len(n.GetChildren()); got != 0 {
		t.Fatalf("len(n.GetChildren()) = %d, want 0", got)
	}
}

func TestSetParent_DirectChildRejected(t *testing.T) {
	root, child, grandChild := newChain(t)

	err := root.SetParent(child)

	if err == nil {
		t.Fatal("SetParent(direct child) error = nil, want error")
	}
	assertChainUnchanged(t, root, child, grandChild)
}

func TestSetParent_GrandChildRejected(t *testing.T) {
	root, child, grandChild := newChain(t)

	err := root.SetParent(grandChild)

	if err == nil {
		t.Fatal("SetParent(grandchild) error = nil, want error")
	}
	assertChainUnchanged(t, root, child, grandChild)
}

func TestSetParent_MoveToGrandparentAllowed(t *testing.T) {
	root, child, grandChild := newChain(t)

	mustSetParent(t, grandChild, root)

	if got := grandChild.Root(); got != root {
		t.Fatalf("grandChild.Root() = %v, want root %v", got, root)
	}
	requireChildCount(t, child, grandChild, 0)
	requireChildCount(t, root, child, 1)
	requireChildCount(t, root, grandChild, 1)
	if got := len(root.GetChildren()); got != 2 {
		t.Fatalf("len(root.GetChildren()) = %d, want 2", got)
	}
}

func newChain(t *testing.T) (root, child, grandChild *Node) {
	t.Helper()
	root = &Node{ID: "root"}
	child = &Node{ID: "child"}
	grandChild = &Node{ID: "grandchild"}
	mustSetParent(t, child, root)
	mustSetParent(t, grandChild, child)
	return root, child, grandChild
}

func assertChainUnchanged(t *testing.T, root, child, grandChild *Node) {
	t.Helper()
	if got := root.Root(); got != root {
		t.Fatalf("root.Root() = %v, want root %v", got, root)
	}
	if got := child.Root(); got != root {
		t.Fatalf("child.Root() = %v, want root %v", got, root)
	}
	if got := grandChild.Root(); got != root {
		t.Fatalf("grandChild.Root() = %v, want root %v", got, root)
	}
	requireChildCount(t, root, child, 1)
	requireChildCount(t, root, grandChild, 0)
	requireChildCount(t, child, grandChild, 1)
	requireChildCount(t, grandChild, root, 0)
	requireChildCount(t, grandChild, child, 0)
}

func mustSetParent(t *testing.T, n *Node, p *Node) {
	t.Helper()
	if err := n.SetParent(p); err != nil {
		t.Fatalf("%q.SetParent(%v) error: %v", n.ID, p, err)
	}
}

func requireChildCount(t *testing.T, parent *Node, target *Node, want int) {
	t.Helper()
	if got := countNode(parent.GetChildren(), target); got != want {
		t.Fatalf("parent %q contains target %q %d times, want %d", parent.ID, target.ID, got, want)
	}
}

func countNode(nodes []*Node, target *Node) int {
	count := 0
	for _, n := range nodes {
		if n == target {
			count++
		}
	}
	return count
}
