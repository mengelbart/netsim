// Package delay provides a netsim.Queue that delays every packet by a constant
// duration.
package delay

import (
	"time"

	"github.com/mengelbart/netsim"
)

type entry struct {
	pkt *netsim.QueuedPacket
	due time.Time
}

// Queue is a FIFO queue. The delay is constant, so due times are monotonic in
// push order.
type Queue struct {
	delay   time.Duration
	entries []entry
}

// NewQueue returns a queue that delays each packet by delay.
func NewQueue(delay time.Duration) *Queue {
	return &Queue{
		delay:   delay,
		entries: []entry{},
	}
}

// Push implements netsim.Queue.
func (q *Queue) Push(pkt *netsim.QueuedPacket) {
	q.entries = append(q.entries, entry{
		pkt: pkt,
		due: time.Now().Add(q.delay),
	})
}

// Pop implements netsim.Queue.
func (q *Queue) Pop() *netsim.QueuedPacket {
	pkt := q.entries[0].pkt
	q.entries[0] = entry{}
	q.entries = q.entries[1:]
	return pkt
}

// Empty implements netsim.Queue.
func (q *Queue) Empty() bool {
	return len(q.entries) == 0
}

// Next implements netsim.Queue.
func (q *Queue) Next() time.Time {
	if q.Empty() {
		return time.Time{}
	}
	return q.entries[0].due
}

// TcLog implements netsim.TcLogProvider.
func (q *Queue) TcLog() netsim.TcLogData {
	return netsim.TcLogData{
		Delay: q.delay.Microseconds(),
	}
}
