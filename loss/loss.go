// Package loss provides nodes that simulate independent and bursty packet loss.
package loss

import (
	"math/rand/v2"

	"github.com/mengelbart/netsim"
)

// Node drops each packet independently with a fixed probability.
type Node struct {
	chance float64
}

// NewNode returns a node that drops each packet with probability chance.
func NewNode(chance float64) *Node {
	return &Node{
		chance: chance,
	}
}

// Link implements netsim.Node.
func (n *Node) Link(pw netsim.PacketWriter) netsim.PacketWriter {
	return netsim.PacketWriterFunc(func(b []byte, pi netsim.PacketInfo) (int, error) {
		x := rand.Float64()
		if x < n.chance {
			return len(b), nil
		}
		return pw.WritePacket(b, pi)
	})
}

// Close implements netsim.Node.
func (n *Node) Close() error {
	return nil
}
