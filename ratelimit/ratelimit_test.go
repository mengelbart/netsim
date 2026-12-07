package ratelimit

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
)

func queuedSize(q *Queue) int {
	size := 0
	for _, p := range q.packets {
		size += len(p.Payload)
	}
	return size
}

func TestQueueHeadDropAccounting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(8_000, 10_000, 1_000, true)

		for i := range 20 {
			q.Push(&netsim.QueuedPacket{Payload: make([]byte, 100+i)})
			assert.Equal(t, queuedSize(q), q.currentSize)
			assert.LessOrEqual(t, q.currentSize, q.queueSize)
		}

		// A large packet replaces several small ones.
		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 800)})
		assert.Equal(t, queuedSize(q), q.currentSize)
		assert.LessOrEqual(t, q.currentSize, q.queueSize)
		assert.Len(t, q.packets[len(q.packets)-1].Payload, 800)
		assert.Less(t, len(q.packets), 3)

		// A packet that cannot fit even into an empty queue is dropped.
		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 1_001)})
		assert.Equal(t, queuedSize(q), q.currentSize)
		assert.LessOrEqual(t, q.currentSize, q.queueSize)

		for !q.Empty() {
			time.Sleep(time.Until(q.Next()))
			if p := q.Pop(); p != nil {
				assert.Equal(t, queuedSize(q), q.currentSize)
			}
		}
		assert.Equal(t, 0, q.currentSize)
	})
}

func TestQueueDropsPacketLargerThanBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(8_000, 1_000, 10_000, false)

		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 1_500)})
		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 100)})
		assert.Len(t, q.packets, 1)
		assert.Equal(t, 100, q.currentSize)

		assert.Equal(t, time.Now(), q.Next())
		p := q.Pop()
		if assert.NotNil(t, p) {
			assert.Len(t, p.Payload, 100)
		}
		assert.True(t, q.Empty())
		assert.Equal(t, 0, q.currentSize)
	})
}

func TestQueueAcceptsPacketFillingQueue(t *testing.T) {
	for _, headDrop := range []bool{false, true} {
		q := NewQueue(8_000, 10_000, 1_000, headDrop)

		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 400)})
		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 600)})
		assert.Len(t, q.packets, 2)
		assert.Equal(t, 1_000, q.currentSize)

		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 1)})
		assert.Len(t, q.packets, 2)
		if headDrop {
			assert.Equal(t, 601, q.currentSize)
			assert.Len(t, q.packets[0].Payload, 600)
		} else {
			assert.Equal(t, 1_000, q.currentSize)
			assert.Len(t, q.packets[1].Payload, 600)
		}
	}
}

func TestQueuePopClearsHead(t *testing.T) {
	q := NewQueue(8_000, 10_000, 10_000, false)
	q.Push(&netsim.QueuedPacket{Payload: make([]byte, 100)})
	q.Push(&netsim.QueuedPacket{Payload: make([]byte, 100)})

	backing := q.packets
	assert.NotNil(t, q.Pop())
	assert.Nil(t, backing[0])
	assert.Len(t, q.packets, 1)
}

func TestQueueNode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const bitrate = 1_000_000
		qn := netsim.NewQueueNode(NewQueue(bitrate, 1500, 15_000, false))
		var bytes int
		start := time.Now()
		w := qn.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
			bytes += len(b)
			return len(b), nil
		}))

		for time.Since(start) < 5*time.Second {
			_, err := w.WritePacket(make([]byte, 1500), netsim.PacketInfo{})
			assert.NoError(t, err)
			time.Sleep(10 * time.Millisecond)
		}
		end := time.Now()
		assert.NoError(t, qn.Close())

		duration := end.Sub(start)
		throughput := float64(bytes) / duration.Seconds()
		assert.Greater(t, throughput, 0.9*bitrate/8)
		assert.Less(t, throughput, 1.1*bitrate/8)
	})
}

func TestQueueNodeSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		qn := netsim.NewQueueNode(NewQueue(1_000_000, 1500, 15_000, false,
			WithSteps(Step{At: 2 * time.Second, Bitrate: 500_000})))
		var mu sync.Mutex
		var before, after int
		start := time.Now()
		w := qn.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
			mu.Lock()
			defer mu.Unlock()
			if time.Since(start) < 2*time.Second {
				before += len(b)
			} else {
				after += len(b)
			}
			return len(b), nil
		}))

		for time.Since(start) < 4*time.Second {
			_, err := w.WritePacket(make([]byte, 1500), netsim.PacketInfo{})
			assert.NoError(t, err)
			time.Sleep(5 * time.Millisecond)
		}
		assert.NoError(t, qn.Close())

		mu.Lock()
		defer mu.Unlock()
		assert.InDelta(t, 1_000_000/8, float64(before)/2, 0.1*1_000_000/8)
		assert.InDelta(t, 500_000/8, float64(after)/2, 0.1*500_000/8)
	})
}
