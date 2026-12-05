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
		size += len(p.payload)
	}
	return size
}

func TestRateQueueHeadDropAccounting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewRateQueue(8_000, 10_000, 1_000, true)

		for i := range 20 {
			q.push(&queuedPacket{payload: make([]byte, 100+i)})
			assert.Equal(t, queuedSize(q), q.currentSize)
			assert.LessOrEqual(t, q.currentSize, q.queueSize)
		}

		// A large packet replaces several small ones.
		q.push(&queuedPacket{payload: make([]byte, 800)})
		assert.Equal(t, queuedSize(q), q.currentSize)
		assert.LessOrEqual(t, q.currentSize, q.queueSize)
		assert.Len(t, q.packets[len(q.packets)-1].payload, 800)
		assert.Less(t, len(q.packets), 3)

		// A packet that cannot fit even into an empty queue is dropped.
		q.push(&queuedPacket{payload: make([]byte, 1_000)})
		assert.Equal(t, queuedSize(q), q.currentSize)
		assert.LessOrEqual(t, q.currentSize, q.queueSize)

		for !q.empty() {
			time.Sleep(time.Until(q.next()))
			if p := q.pop(); p != nil {
				assert.Equal(t, queuedSize(q), q.currentSize)
			}
		}
		assert.Equal(t, 0, q.currentSize)
	})
}

func TestRateQueueDropsPacketLargerThanBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewRateQueue(8_000, 1_000, 10_000, false)

		q.push(&queuedPacket{payload: make([]byte, 1_500)})
		q.push(&queuedPacket{payload: make([]byte, 100)})
		assert.Len(t, q.packets, 1)
		assert.Equal(t, 100, q.currentSize)

		assert.Equal(t, time.Now(), q.next())
		p := q.pop()
		if assert.NotNil(t, p) {
			assert.Len(t, p.payload, 100)
		}
		assert.True(t, q.empty())
		assert.Equal(t, 0, q.currentSize)
	})
}
