package loss

import (
	"math/rand/v2"
	"sync"

	"github.com/mengelbart/netsim"
)

// GilbertElliottNode models bursty packet loss with good and bad states.
type GilbertElliottNode struct {
	goodToBad float64
	badToGood float64
	goodDrop  float64
	badDrop   float64
	random    func() float64

	mu  sync.Mutex
	bad bool
}

// GilbertElliottOption configures a GilbertElliottNode.
type GilbertElliottOption func(*GilbertElliottNode)

// WithDropProbabilities sets the probabilities of dropping a packet in the
// good and bad states, respectively. Both probabilities must be in [0, 1].
func WithDropProbabilities(good, bad float64) GilbertElliottOption {
	return func(n *GilbertElliottNode) {
		n.goodDrop = good
		n.badDrop = bad
	}
}

// NewGilbertElliottNode returns a node that starts in the good state. Each
// packet's drop decision uses the current state, then a state transition is
// sampled for the next packet, regardless of whether the current packet was
// dropped. goodToBad and badToGood are per-packet probabilities in [0, 1].
// The default drop probabilities are 0 in the good state and 1 in the bad state.
func NewGilbertElliottNode(goodToBad, badToGood float64, opts ...GilbertElliottOption) *GilbertElliottNode {
	n := &GilbertElliottNode{
		goodToBad: goodToBad,
		badToGood: badToGood,
		badDrop:   1,
		random:    rand.Float64,
	}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

// Link implements netsim.Node. Writers linked to the same node share its state.
func (n *GilbertElliottNode) Link(pw netsim.PacketWriter) netsim.PacketWriter {
	return netsim.PacketWriterFunc(func(b []byte, pi netsim.PacketInfo) (int, error) {
		n.mu.Lock()
		var drop bool
		if n.bad {
			drop = n.random() < n.badDrop
			n.bad = n.random() >= n.badToGood
		} else {
			drop = n.random() < n.goodDrop
			n.bad = n.random() < n.goodToBad
		}
		n.mu.Unlock()

		if drop {
			return len(b), nil
		}
		return pw.WritePacket(b, pi)
	})
}

// Close implements netsim.Node.
func (n *GilbertElliottNode) Close() error {
	return nil
}
