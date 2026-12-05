package netsim

import "errors"

type Path struct {
	nodes []Node
}

// NewPath creates a path whose nodes are traversed in slice order, so nodes[0]
// sees each packet first.
func NewPath(nodes []Node) *Path {
	return &Path{
		nodes: nodes,
	}
}

func (p *Path) Connect(writer PacketWriter) PacketWriter {
	for i := len(p.nodes) - 1; i >= 0; i-- {
		writer = p.nodes[i].Link(writer)
	}
	return writer
}

func (p *Path) Close() (err error) {
	for _, n := range p.nodes {
		err = errors.Join(err, n.Close())
	}
	return
}
