package codel

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
)

func newPacket(size int, ecn netsim.ECN) *netsim.QueuedPacket {
	return &netsim.QueuedPacket{Payload: make([]byte, size), Info: netsim.PacketInfo{ECN: ecn}}
}

func TestNoDropBelowTarget(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	start := time.Now()
	for i := range 1000 {
		now := start.Add(time.Duration(i) * time.Millisecond)
		q.push(newPacket(1000, netsim.ECNNonECT), now)
		q.push(newPacket(1000, netsim.ECNNonECT), now)
		assert.NotNil(t, q.dequeue(now.Add(4*time.Millisecond)))
		assert.NotNil(t, q.dequeue(now.Add(4*time.Millisecond)))
	}
	assert.Equal(t, 0, q.Drops())
}

func TestNoDropForSinglePacket(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	start := time.Now()
	for i := range 1000 {
		now := start.Add(time.Duration(i) * time.Millisecond)
		q.push(newPacket(1000, netsim.ECNNonECT), now)
		assert.NotNil(t, q.dequeue(now.Add(50*time.Millisecond)))
	}
	assert.Equal(t, 0, q.Drops())
}

// standingQueue keeps 100 packets queued and dequeues one packet per
// millisecond for d. It returns the number of packets dequeued.
func standingQueue(q *Queue, start time.Time, d time.Duration, ecn netsim.ECN) int {
	for range 100 {
		q.push(newPacket(1000, ecn), start)
	}
	sent := 0
	for now := start; now.Sub(start) < d; now = now.Add(time.Millisecond) {
		for len(q.packets) < 100 {
			q.push(newPacket(1000, ecn), now)
		}
		if q.dequeue(now) != nil {
			sent++
		}
	}
	return sent
}

func TestDropsAfterInterval(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	start := time.Now()

	standingQueue(q, start, 100*time.Millisecond, netsim.ECNNonECT)
	assert.Equal(t, 0, q.Drops(), "no drops within the first interval")

	standingQueue(q, start.Add(100*time.Millisecond), time.Second, netsim.ECNNonECT)
	assert.True(t, q.dropping)
	assert.Greater(t, q.Drops(), 1)
	assert.Greater(t, q.count, 1, "drop rate increases while the queue persists")
	assert.Equal(t, 0, q.Marks())
}

func TestDropIntervalShrinks(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	start := time.Now()
	standingQueue(q, start, 2*time.Second, netsim.ECNNonECT)
	first := q.Drops()
	standingQueue(q, start.Add(2*time.Second), 2*time.Second, netsim.ECNNonECT)
	assert.Greater(t, q.Drops()-first, first, "later drops happen more often")
}

func TestLeavesDroppingStateWhenQueueDrains(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	start := time.Now()
	standingQueue(q, start, time.Second, netsim.ECNNonECT)
	assert.True(t, q.dropping)

	now := start.Add(time.Second)
	for !q.Empty() {
		q.dequeue(now)
	}
	q.push(newPacket(1000, netsim.ECNNonECT), now)
	assert.NotNil(t, q.dequeue(now.Add(time.Millisecond)))
	assert.False(t, q.dropping)
}

func TestMarksECT(t *testing.T) {
	for _, ecn := range []netsim.ECN{netsim.ECNECT0, netsim.ECNECT1} {
		q := NewQueue(1_000_000, 1500, 0, WithECN())
		standingQueue(q, time.Now(), time.Second, ecn)
		assert.Equal(t, 0, q.Drops())
		assert.Greater(t, q.Marks(), 1)
	}
}

func TestDropsNonECTWithECN(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0, WithECN())
	standingQueue(q, time.Now(), time.Second, netsim.ECNNonECT)
	assert.Greater(t, q.Drops(), 1)
	assert.Equal(t, 0, q.Marks())
}

func TestNoMarkWithoutECNOption(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	standingQueue(q, time.Now(), time.Second, netsim.ECNECT0)
	assert.Greater(t, q.Drops(), 1)
	assert.Equal(t, 0, q.Marks())
}

func TestTailDrop(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 2000)
	q.Push(newPacket(1000, netsim.ECNNonECT))
	q.Push(newPacket(1000, netsim.ECNNonECT))
	q.Push(newPacket(1, netsim.ECNNonECT))
	assert.Len(t, q.packets, 2)
	assert.Equal(t, 2000, q.bytes)
	assert.Equal(t, 1, q.Drops())
}

func TestDropsPacketLargerThanBurst(t *testing.T) {
	q := NewQueue(1_000_000, 1000, 0)
	q.Push(newPacket(1001, netsim.ECNNonECT))
	assert.True(t, q.Empty())
	assert.Equal(t, 1, q.Drops())
}

func TestEmptyPop(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	assert.Nil(t, q.Pop())
	assert.True(t, q.Empty())
	assert.True(t, q.Next().IsZero())
}

func TestPopClearsHead(t *testing.T) {
	q := NewQueue(1_000_000, 1500, 0)
	q.Push(newPacket(100, netsim.ECNNonECT))
	q.Push(newPacket(100, netsim.ECNNonECT))
	backing := q.packets
	assert.NotNil(t, q.Pop())
	assert.Nil(t, backing[0].pkt)
	assert.Equal(t, 100, q.bytes)
}

// overload writes packets at twice bitrate for d.
func overload(t *testing.T, w netsim.PacketWriter, bitrate float64, ecn netsim.ECN, d time.Duration) {
	const size = 1200
	interval := time.Duration(float64(size*8) / (2 * bitrate) * float64(time.Second))
	start := time.Now()
	for time.Since(start) < d {
		_, err := w.WritePacket(make([]byte, size), netsim.PacketInfo{ECN: ecn})
		assert.NoError(t, err)
		time.Sleep(interval)
	}
}

func TestQueueNode(t *testing.T) {
	for _, ecn := range []bool{false, true} {
		t.Run(fmt.Sprintf("ecn=%v", ecn), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const bitrate = 1_000_000
				var opts []Option
				if ecn {
					opts = append(opts, WithECN())
				}
				q := NewQueue(bitrate, 1500, 1_000_000, opts...)
				qn := netsim.NewQueueNode(q)

				var bytes int
				w := qn.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
					bytes += len(b)
					return len(b), nil
				}))
				start := time.Now()
				overload(t, w, bitrate, netsim.ECNECT0, 10*time.Second)
				end := time.Now()
				assert.NoError(t, qn.Close())

				throughput := float64(bytes) / end.Sub(start).Seconds()
				assert.Greater(t, throughput, 0.9*bitrate/8)
				assert.Less(t, throughput, 1.1*bitrate/8)
				if ecn {
					assert.Greater(t, q.Marks(), 0)
				} else {
					assert.Greater(t, q.Drops(), 0)
					assert.Equal(t, 0, q.Marks())
					// CoDel drops keep the queue far below the 8 s buffer.
					for _, e := range q.packets {
						assert.Less(t, end.Sub(e.enqueued), time.Second)
					}
				}
			})
		})
	}
}
