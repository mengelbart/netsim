package dualq

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
)

type ecnSink struct {
	mtx   sync.Mutex
	bytes map[netsim.ECN]int
	count map[netsim.ECN]int
}

func newECNSink() *ecnSink {
	return &ecnSink{bytes: map[netsim.ECN]int{}, count: map[netsim.ECN]int{}}
}

func (s *ecnSink) WritePacket(b []byte, i netsim.PacketInfo) (int, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.bytes[i.ECN] += len(b)
	s.count[i.ECN]++
	return len(b), nil
}

func (s *ecnSink) snapshot() (bytes, count map[netsim.ECN]int) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	bytes, count = map[netsim.ECN]int{}, map[netsim.ECN]int{}
	for k, v := range s.bytes {
		bytes[k] = v
	}
	for k, v := range s.count {
		count[k] = v
	}
	return bytes, count
}

// overload sends packets with the given ECN codepoints in turn at twice the
// link rate for d.
func overload(t *testing.T, w netsim.PacketWriter, bitrate float64, pktSize int, d time.Duration, ecns ...netsim.ECN) {
	interval := time.Duration(float64(pktSize*8) / (2 * bitrate) * float64(time.Second))
	start := time.Now()
	for i := 0; time.Since(start) < d; i++ {
		_, err := w.WritePacket(make([]byte, pktSize), netsim.PacketInfo{ECN: ecns[i%len(ecns)]})
		assert.NoError(t, err)
		time.Sleep(interval)
	}
}

func TestNodeL4SThroughputAndMarking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bitrate := 1_000_000.0
		nd := netsim.NewQueueNode(NewQueue(bitrate, 1200))
		s := newECNSink()
		w := nd.Link(s)

		overload(t, w, bitrate, 1000, 2*time.Second, netsim.ECNECT1)

		bytes, count := s.snapshot()
		total := 0
		for _, b := range bytes {
			total += b
		}
		expected := 2 * bitrate / 8
		assert.InDelta(t, expected, float64(total), 0.05*expected)
		assert.Positive(t, count[netsim.ECNCE])
		assert.Zero(t, count[netsim.ECNNonECT])
		assert.Zero(t, count[netsim.ECNECT0])
		assert.NoError(t, nd.Close())
	})
}

func TestNodeMixedThroughput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bitrate := 1_000_000.0
		nd := netsim.NewQueueNode(NewQueue(bitrate, 1200))
		s := newECNSink()
		w := nd.Link(s)

		overload(t, w, bitrate, 1000, 2*time.Second, netsim.ECNECT1, netsim.ECNNonECT)

		bytes, _ := s.snapshot()
		total := 0
		for _, b := range bytes {
			total += b
		}
		expected := 2 * bitrate / 8
		assert.InDelta(t, expected, float64(total), 0.05*expected)
		// Both classes are served.
		assert.Positive(t, bytes[netsim.ECNNonECT])
		assert.Positive(t, bytes[netsim.ECNECT1]+bytes[netsim.ECNCE])
		assert.NoError(t, nd.Close())
	})
}
