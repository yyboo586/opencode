package main

import "errors"

type Node struct {
	ID       string
	parent   *Node
	children []*Node
}

func (n *Node) Root() (root *Node) {
	if n.parent == nil {
		root = n
		return
	}

	return n.parent.Root()
}

func (n *Node) GetChildren() (children []*Node) {
	for _, v := range n.children {
		children = append(children, v)
	}
	return
}

func (n *Node) SetParent(p *Node) error {
	if n.parent == p {
		return nil
	}

	if n.wouldCreateCycle(p) {
		return errors.New("would create cycle")
	}

	if p == nil {
		n.removeFromParent()
		n.parent = nil
		return nil
	}

	n.removeFromParent()
	n.parent = p
	p.children = append(p.children, n)
	return nil
}

func (n *Node) wouldCreateCycle(p *Node) bool {
	for cur := p; cur != nil; cur = cur.parent {
		if cur == n {
			return true
		}
	}
	return false
}

func (n *Node) removeFromParent() {
	if n.parent == nil {
		return
	}
	for i, v := range n.parent.children {
		if v == n {
			n.parent.children = append(n.parent.children[:i], n.parent.children[i+1:]...)
			break
		}
	}
}
