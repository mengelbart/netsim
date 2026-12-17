// Package delay provides a netsim.Queue that delays every packet by a
// configurable duration.
package delay

import (
	"sort"
	"time"

	"github.com/mengelbart/netsim"
)

type entry struct {
	pkt *netsim.QueuedPacket
	due time.Time
}

// Queue is a FIFO queue. A packet is due delay after it was pushed, but it
// never leaves before packets pushed earlier.
type Queue struct {
	delay   time.Duration
	steps   []Step
	start   time.Time
	entries []entry
}

// Step sets the delay to Delay once At has passed since the queue was
// created. The new delay applies to packets pushed from then on.
type Step struct {
	At    time.Duration
	Delay time.Duration
}

// Option configures a Queue.
type Option func(*Queue)

// WithSteps changes the delay over time. steps must be sorted by At.
func WithSteps(steps ...Step) Option {
	return func(q *Queue) { q.steps = steps }
}

// NewQueue returns a queue that delays each packet by delay.
func NewQueue(delay time.Duration, opts ...Option) *Queue {
	q := &Queue{
		delay:   delay,
		start:   time.Now(),
		entries: []entry{},
	}
	for _, opt := range opts {
		opt(q)
	}
	return q
}

// delayAt returns the delay of the last step that is due at now.
func (q *Queue) delayAt(now time.Time) time.Duration {
	elapsed := now.Sub(q.start)
	i := sort.Search(len(q.steps), func(i int) bool { return q.steps[i].At > elapsed })
	if i == 0 {
		return q.delay
	}
	return q.steps[i-1].Delay
}

// Push implements netsim.Queue.
func (q *Queue) Push(pkt *netsim.QueuedPacket) {
	now := time.Now()
	q.entries = append(q.entries, entry{
		pkt: pkt,
		due: now.Add(q.delayAt(now)),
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
		Delay: q.delayAt(time.Now()).Microseconds(),
	}
}
