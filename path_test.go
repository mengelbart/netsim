package netsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type recordingNode struct {
	name  string
	trace *[]string
}

func (n *recordingNode) Link(pw PacketWriter) PacketWriter {
	return PacketWriterFunc(func(b []byte, info PacketInfo) (int, error) {
		*n.trace = append(*n.trace, n.name)
		return pw.WritePacket(b, info)
	})
}

func (n *recordingNode) Close() error {
	return nil
}

func TestPathTraversalOrder(t *testing.T) {
	var trace []string
	path := NewPath([]Node{
		&recordingNode{name: "a", trace: &trace},
		&recordingNode{name: "b", trace: &trace},
		&recordingNode{name: "c", trace: &trace},
	})
	w := path.Connect(PacketWriterFunc(func(b []byte, _ PacketInfo) (int, error) {
		trace = append(trace, "dst")
		return len(b), nil
	}))

	n, err := w.WritePacket([]byte("x"), PacketInfo{})
	assert.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, []string{"a", "b", "c", "dst"}, trace)
}
