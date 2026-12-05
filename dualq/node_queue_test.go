package dualq

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
)

func TestQueueCatchesUpMissedUpdates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(1_000_000, 1500)
		q.aqm.pPrime = 0.5
		time.Sleep(5 * time.Second)
		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 100)})
		assert.Zero(t, q.aqm.pPrime)
		assert.True(t, q.nextUpdate.After(time.Now()))
	})
}

func TestQueueNextIncludesUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// 1200 bytes at 100 kbit/s take 96 ms, longer than the update interval.
		q := NewQueue(100_000, 1200)
		q.limiter.ReserveN(time.Now(), 1200)
		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 1000)})
		assert.Equal(t, q.nextUpdate, q.Next())
		time.Sleep(time.Until(q.Next()))
		assert.Nil(t, q.Pop())
		assert.False(t, q.Empty())
	})
}
