// Package codel provides a rate limited netsim.Queue with CoDel (Controlled
// Delay, RFC 8289) active queue management.
package codel

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/mengelbart/netsim"
	"golang.org/x/time/rate"
)

const (
	// DefaultTarget is the default acceptable standing queue delay.
	DefaultTarget = 5 * time.Millisecond
	// DefaultInterval is the default sliding window for the minimum delay.
	DefaultInterval = 100 * time.Millisecond
)

// Option configures a Queue.
type Option func(*Queue)

// WithTarget sets the target queue delay.
func WithTarget(target time.Duration) Option {
	return func(q *Queue) {
		q.target = target
	}
}

// WithInterval sets the CoDel interval.
func WithInterval(interval time.Duration) Option {
	return func(q *Queue) {
		q.interval = interval
	}
}

// WithECN makes the queue mark ECN capable packets with CE instead of
// dropping them.
func WithECN() Option {
	return func(q *Queue) {
		q.ecn = true
	}
}

type entry struct {
	pkt      *netsim.QueuedPacket
	enqueued time.Time
}

// Queue is a token bucket rate limited FIFO queue that drops or marks
// packets according to CoDel.
type Queue struct {
	limiter  *rate.Limiter
	target   time.Duration
	interval time.Duration
	limit    int
	ecn      bool

	packets []entry
	bytes   int

	// maxPacket is the largest packet seen, used in place of the MTU.
	maxPacket int

	dropping       bool
	firstAboveTime time.Time
	dropNext       time.Time
	count          int
	lastCount      int

	drops atomic.Int64
	marks atomic.Int64
}

// NewQueue returns a CoDel queue sending at bitrate bit/s with a bucket of
// burst bytes. limit is the buffer size in bytes, packets that do not fit
// are tail dropped. A limit of 0 means unbounded.
func NewQueue(bitrate float64, burst, limit int, opts ...Option) *Queue {
	q := &Queue{
		limiter:  rate.NewLimiter(rate.Limit(bitrate/8), burst), // convert bit/s to byte/s
		target:   DefaultTarget,
		interval: DefaultInterval,
		limit:    limit,
	}
	for _, opt := range opts {
		opt(q)
	}
	return q
}

// Drops returns the number of packets dropped by CoDel or because the buffer
// was full.
func (q *Queue) Drops() int {
	return int(q.drops.Load())
}

// Marks returns the number of packets marked with CE.
func (q *Queue) Marks() int {
	return int(q.marks.Load())
}

// Push implements netsim.Queue.
func (q *Queue) Push(pkt *netsim.QueuedPacket) {
	q.push(pkt, time.Now())
}

func (q *Queue) push(pkt *netsim.QueuedPacket, now time.Time) {
	n := len(pkt.Payload)
	// Packets larger than the burst can never be sent by the limiter.
	if n > q.limiter.Burst() || (q.limit > 0 && q.bytes+n > q.limit) {
		q.drops.Add(1)
		return
	}
	q.maxPacket = max(q.maxPacket, n)
	q.packets = append(q.packets, entry{pkt: pkt, enqueued: now})
	q.bytes += n
}

// Pop implements netsim.Queue.
func (q *Queue) Pop() *netsim.QueuedPacket {
	if q.Empty() {
		return nil
	}
	now := time.Now()
	if q.nextSend(now).After(now) {
		return nil
	}
	pkt := q.dequeue(now)
	if pkt != nil {
		q.limiter.ReserveN(now, len(pkt.Payload))
	}
	return pkt
}

// Empty implements netsim.Queue.
func (q *Queue) Empty() bool {
	return len(q.packets) == 0
}

// Next implements netsim.Queue.
func (q *Queue) Next() time.Time {
	if q.Empty() {
		return time.Time{}
	}
	return q.nextSend(time.Now())
}

// nextSend returns when the limiter has enough tokens for the head packet.
func (q *Queue) nextSend(now time.Time) time.Time {
	n := len(q.packets[0].pkt.Payload)
	if q.limiter.TokensAt(now) >= float64(n) {
		return now
	}
	res := q.limiter.ReserveN(now, n)
	delay := res.Delay()
	res.Cancel()
	return now.Add(delay)
}

// TcLog implements netsim.TcLogProvider.
func (q *Queue) TcLog() netsim.TcLogData {
	return netsim.TcLogData{
		Bandwidth: float64(q.limiter.Limit()) * 8,
		Burst:     q.limiter.Burst(),
		Limit:     q.limit,
	}
}

func (q *Queue) popHead() *entry {
	if q.Empty() {
		return nil
	}
	e := q.packets[0]
	q.packets[0] = entry{}
	q.packets = q.packets[1:]
	q.bytes -= len(e.pkt.Payload)
	return &e
}

// doDequeue removes the head packet and reports whether its sojourn time
// allows dropping it (RFC 8289, Section 5.4).
func (q *Queue) doDequeue(now time.Time) (*netsim.QueuedPacket, bool) {
	e := q.popHead()
	if e == nil {
		q.firstAboveTime = time.Time{}
		return nil, false
	}
	if now.Sub(e.enqueued) < q.target || q.bytes <= q.maxPacket {
		q.firstAboveTime = time.Time{}
		return e.pkt, false
	}
	if q.firstAboveTime.IsZero() {
		q.firstAboveTime = now.Add(q.interval)
		return e.pkt, false
	}
	return e.pkt, !now.Before(q.firstAboveTime)
}

func (q *Queue) controlLaw(t time.Time) time.Time {
	return t.Add(time.Duration(float64(q.interval) / math.Sqrt(float64(q.count))))
}

// mark sets CE on pkt if the queue uses ECN and pkt is ECN capable.
func (q *Queue) mark(pkt *netsim.QueuedPacket) bool {
	if !q.ecn || pkt.Info.ECN == netsim.ECNNonECT {
		return false
	}
	pkt.Info.ECN = netsim.ECNCE
	q.marks.Add(1)
	return true
}

// dequeue returns the next packet to send and drops or marks packets
// according to RFC 8289, Section 5.5.
func (q *Queue) dequeue(now time.Time) *netsim.QueuedPacket {
	pkt, okToDrop := q.doDequeue(now)
	if q.dropping {
		if !okToDrop {
			q.dropping = false
		}
		for q.dropping && !now.Before(q.dropNext) {
			q.count++
			if q.mark(pkt) {
				q.dropNext = q.controlLaw(q.dropNext)
				return pkt
			}
			q.drops.Add(1)
			pkt, okToDrop = q.doDequeue(now)
			if !okToDrop {
				q.dropping = false
			} else {
				q.dropNext = q.controlLaw(q.dropNext)
			}
		}
		return pkt
	}
	if !okToDrop {
		return pkt
	}
	marked := q.mark(pkt)
	if !marked {
		q.drops.Add(1)
		pkt, _ = q.doDequeue(now)
	}
	q.dropping = true
	delta := q.count - q.lastCount
	q.count = 1
	if delta > 1 && now.Sub(q.dropNext) < 16*q.interval {
		q.count = delta
	}
	q.dropNext = q.controlLaw(now)
	q.lastCount = q.count
	return pkt
}
