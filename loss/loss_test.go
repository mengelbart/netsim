package loss

import (
	"testing"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
)

func TestNode(t *testing.T) {
	for _, tc := range []struct {
		chance float64
		want   int
	}{
		{0, 100},
		{1, 0},
	} {
		forwarded := 0
		w := NewNode(tc.chance).Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
			forwarded++
			return len(b), nil
		}))
		for range 100 {
			n, err := w.WritePacket(make([]byte, 10), netsim.PacketInfo{})
			assert.NoError(t, err)
			assert.Equal(t, 10, n)
		}
		assert.Equal(t, tc.want, forwarded, "chance %v", tc.chance)
	}
}
