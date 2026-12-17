// Package delay provides a netsim.Queue that delays every packet by a
// configurable duration with optional jitter.
package delay

import (
	"container/heap"
	"math/rand/v2"
	"sort"
	"time"

	"github.com/mengelbart/netsim"
)

type entry struct {
	pkt *netsim.QueuedPacket
	due time.Time
	seq uint64
}

// Mode controls delivery order when packets have variable delays.
type Mode uint8

const (
	// FIFO holds each packet until all earlier packets are due.
	FIFO Mode = iota
	// Reorder delivers packets in due time order, breaking ties by push order.
	Reorder
)

// Queue delays packets before delivery. In FIFO mode, a packet never leaves
// before packets pushed earlier.
type Queue struct {
	delay   time.Duration
	steps   []Step
	start   time.Time
	jitter  time.Duration
	random  *rand.Rand
	mode    Mode
	seq     uint64
	entries entryHeap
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
		delay: delay,
		start: time.Now(),
	}
	for _, opt := range opts {
		opt(q)
	}
	return q
}

// NewJitterQueue adds a seeded, uniform random delay from zero through jitter
// to the base delay for each packet. The base delay and jitter must be
// nonnegative.
func NewJitterQueue(delay, jitter time.Duration, seed uint64, mode Mode) *Queue {
	if delay < 0 || jitter < 0 {
		panic("delay and jitter must be nonnegative")
	}
	if mode != FIFO && mode != Reorder {
		panic("invalid delay mode")
	}
	q := NewQueue(delay)
	q.jitter = jitter
	q.random = rand.New(rand.NewPCG(seed, 0))
	q.mode = mode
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
	due := now.Add(q.delayAt(now))
	if q.jitter > 0 {
		due = due.Add(time.Duration(q.random.Uint64N(uint64(q.jitter) + 1)))
	}
	if q.mode == Reorder {
		heap.Push(&q.entries, entry{pkt: pkt, due: due, seq: q.seq})
		q.seq++
		return
	}
	q.entries = append(q.entries, entry{pkt: pkt, due: due})
}

// Pop implements netsim.Queue.
func (q *Queue) Pop() *netsim.QueuedPacket {
	if q.mode == Reorder {
		return heap.Pop(&q.entries).(entry).pkt
	}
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

type entryHeap []entry

func (h entryHeap) Len() int { return len(h) }

func (h entryHeap) Less(i, j int) bool {
	if h[i].due.Equal(h[j].due) {
		return h[i].seq < h[j].seq
	}
	return h[i].due.Before(h[j].due)
}

func (h entryHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *entryHeap) Push(value any) { *h = append(*h, value.(entry)) }

func (h *entryHeap) Pop() any {
	last := len(*h) - 1
	value := (*h)[last]
	(*h)[last] = entry{}
	*h = (*h)[:last]
	return value
}
