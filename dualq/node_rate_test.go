package dualq

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
)

type sink struct {
	mtx   sync.Mutex
	sizes []int
}

func (s *sink) WritePacket(b []byte, _ netsim.PacketInfo) (int, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.sizes = append(s.sizes, len(b))
	return len(b), nil
}

func (s *sink) received() (packets, bytes int) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	for _, n := range s.sizes {
		bytes += n
	}
	return len(s.sizes), bytes
}

func TestNodeForwardsWithBurstBelowMTU(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nd := netsim.NewQueueNode(NewQueue(1_000_000, 1000))
		s := &sink{}
		w := nd.Link(s)

		for range 5 {
			n, err := w.WritePacket(make([]byte, 500), netsim.PacketInfo{})
			assert.NoError(t, err)
			assert.Equal(t, 500, n)
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		packets, bytes := s.received()
		assert.Equal(t, 5, packets)
		assert.Equal(t, 2500, bytes)
		assert.NoError(t, nd.Close())
	})
}

func TestNodeDropsPacketsLargerThanBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nd := netsim.NewQueueNode(NewQueue(1_000_000, 1000))
		s := &sink{}
		w := nd.Link(s)

		n, err := w.WritePacket(make([]byte, 1500), netsim.PacketInfo{})
		assert.NoError(t, err)
		assert.Equal(t, 1500, n)
		n, err = w.WritePacket(make([]byte, 500), netsim.PacketInfo{})
		assert.NoError(t, err)
		assert.Equal(t, 500, n)
		time.Sleep(100 * time.Millisecond)

		s.mtx.Lock()
		assert.Equal(t, []int{500}, s.sizes)
		s.mtx.Unlock()
		assert.NoError(t, nd.Close())
	})
}

func TestNodeThroughputMatchesBitrate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bitrate := 1_000_000.0
		pktSize := 1000
		nd := netsim.NewQueueNode(NewQueue(bitrate, 1200))
		s := &sink{}
		w := nd.Link(s)

		// Send at twice the link rate for 1s.
		interval := time.Duration(float64(pktSize*8) / (2 * bitrate) * float64(time.Second))
		start := time.Now()
		for time.Since(start) < time.Second {
			_, err := w.WritePacket(make([]byte, pktSize), netsim.PacketInfo{})
			assert.NoError(t, err)
			time.Sleep(interval)
		}

		_, bytes := s.received()
		expected := bitrate / 8
		assert.InDelta(t, expected, float64(bytes), 0.05*expected)
		assert.NoError(t, nd.Close())
	})
}
