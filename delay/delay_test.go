package delay

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
)

func TestQueueFIFOWithEqualDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(10 * time.Millisecond)
		pkts := make([]*netsim.QueuedPacket, 10)
		for i := range pkts {
			pkts[i] = &netsim.QueuedPacket{Payload: []byte{byte(i)}}
			q.Push(pkts[i])
		}
		due := time.Now().Add(10 * time.Millisecond)
		for i := range pkts {
			assert.False(t, q.Empty())
			assert.Equal(t, due, q.Next())
			assert.Same(t, pkts[i], q.Pop())
		}
		assert.True(t, q.Empty())
	})
}

func TestQueueNode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		qn := netsim.NewQueueNode(NewQueue(time.Second))
		ch := make(chan []byte, 1)
		w := qn.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
			ch <- b
			return len(b), nil
		}))
		start := time.Now()
		payload := make([]byte, 1000)
		payload[17] = 0x17
		n, err := w.WritePacket(payload, netsim.PacketInfo{})
		got := <-ch
		assert.Equal(t, payload, got)
		assert.NoError(t, err)
		assert.Equal(t, 1000, n)
		assert.GreaterOrEqual(t, time.Since(start), time.Second)
		assert.NoError(t, qn.Close())
	})
}
