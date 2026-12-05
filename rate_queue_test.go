package netsim

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func queuedSize(q *RateQueue) int {
	size := 0
	for _, p := range q.packets {
		size += len(p.Payload)
	}
	return size
}

func TestRateQueueHeadDropAccounting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewRateQueue(8_000, 10_000, 1_000, true)

		for i := range 20 {
			q.Push(&QueuedPacket{Payload: make([]byte, 100+i)})
			assert.Equal(t, queuedSize(q), q.currentSize)
			assert.LessOrEqual(t, q.currentSize, q.queueSize)
		}

		// A large packet replaces several small ones.
		q.Push(&QueuedPacket{Payload: make([]byte, 800)})
		assert.Equal(t, queuedSize(q), q.currentSize)
		assert.LessOrEqual(t, q.currentSize, q.queueSize)
		assert.Len(t, q.packets[len(q.packets)-1].Payload, 800)
		assert.Less(t, len(q.packets), 3)

		// A packet that cannot fit even into an empty queue is dropped.
		q.Push(&QueuedPacket{Payload: make([]byte, 1_001)})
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

func TestRateQueueDropsPacketLargerThanBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewRateQueue(8_000, 1_000, 10_000, false)

		q.Push(&QueuedPacket{Payload: make([]byte, 1_500)})
		q.Push(&QueuedPacket{Payload: make([]byte, 100)})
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

func TestRateQueueAcceptsPacketFillingQueue(t *testing.T) {
	for _, headDrop := range []bool{false, true} {
		q := NewRateQueue(8_000, 10_000, 1_000, headDrop)

		q.Push(&QueuedPacket{Payload: make([]byte, 400)})
		q.Push(&QueuedPacket{Payload: make([]byte, 600)})
		assert.Len(t, q.packets, 2)
		assert.Equal(t, 1_000, q.currentSize)

		q.Push(&QueuedPacket{Payload: make([]byte, 1)})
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

func TestRateQueuePopClearsHead(t *testing.T) {
	q := NewRateQueue(8_000, 10_000, 10_000, false)
	q.Push(&QueuedPacket{Payload: make([]byte, 100)})
	q.Push(&QueuedPacket{Payload: make([]byte, 100)})

	backing := q.packets
	assert.NotNil(t, q.Pop())
	assert.Nil(t, backing[0])
	assert.Len(t, q.packets, 1)
}
