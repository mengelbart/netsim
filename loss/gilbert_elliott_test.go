package loss

import (
	"math/rand/v2"
	"testing"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/require"
)

func TestGilbertElliottNodeStateOrder(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []GilbertElliottOption
		want []int
	}{
		{name: "default loss", want: []int{0, 2}},
		{
			name: "custom loss",
			opts: []GilbertElliottOption{WithDropProbabilities(1, 0)},
			want: []int{1, 3},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var forwarded []int
			w := NewGilbertElliottNode(1, 1, tc.opts...).Link(netsim.PacketWriterFunc(
				func(b []byte, _ netsim.PacketInfo) (int, error) {
					forwarded = append(forwarded, int(b[0]))
					return len(b), nil
				},
			))
			for i := range 4 {
				n, err := w.WritePacket([]byte{byte(i)}, netsim.PacketInfo{})
				require.NoError(t, err)
				require.Equal(t, 1, n)
			}
			require.Equal(t, tc.want, forwarded)
		})
	}
}

func TestGilbertElliottNodeBurstStatistics(t *testing.T) {
	const packets = 1_000_000
	node := NewGilbertElliottNode(0.01, 0.25)
	node.random = rand.New(rand.NewPCG(1, 2)).Float64

	forwarded := false
	w := node.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
		forwarded = true
		return len(b), nil
	}))

	var losses, burstLength, completeBursts, completeBurstLosses int
	for range packets {
		forwarded = false
		if _, err := w.WritePacket(nil, netsim.PacketInfo{}); err != nil {
			t.Fatal(err)
		}
		if !forwarded {
			losses++
			burstLength++
		} else if burstLength > 0 {
			completeBursts++
			completeBurstLosses += burstLength
			burstLength = 0
		}
	}

	require.InDelta(t, 0.01/(0.01+0.25), float64(losses)/packets, 0.0015)
	require.Positive(t, completeBursts)
	require.InDelta(t, 4, float64(completeBurstLosses)/float64(completeBursts), 0.15)
}
