// Package ratelimit provides a netsim.Queue that limits the bitrate with a
// token bucket and a byte limited FIFO buffer.
package ratelimit

import (
	"time"

	"github.com/mengelbart/netsim"
	"golang.org/x/time/rate"
)

// Queue is a token bucket rate limited FIFO queue. A zero bitrate pauses
// delivery and token accrual. The buffer and its drop policy remain active,
// and existing token credit becomes available when the bitrate is positive.
type Queue struct {
	limiter     *rate.Limiter
	packets     []*netsim.QueuedPacket
	queueSize   int
	currentSize int
	headDrop    bool
	steps       []Step
	start       time.Time
}

// Step sets the bitrate to Bitrate bit/s once At has passed since the queue
// was created.
type Step struct {
	At      time.Duration
	Bitrate float64
}

// Option configures a Queue.
type Option func(*Queue)

// WithSteps changes the bitrate over time. steps must be sorted by At.
func WithSteps(steps ...Step) Option {
	return func(q *Queue) { q.steps = steps }
}

// NewQueue returns a queue sending at bitrate bit/s with a bucket of burst
// bytes and a buffer of queueSize bytes. If headDrop is set, a full buffer
// drops packets from the head instead of the tail.
func NewQueue(bitrate float64, burst int, queueSize int, headDrop bool, opts ...Option) *Queue {
	q := &Queue{
		limiter:     rate.NewLimiter(rate.Limit(bitrate/8), burst), // convert bit/s byte/s
		packets:     []*netsim.QueuedPacket{},
		queueSize:   queueSize,
		currentSize: 0,
		headDrop:    headDrop,
		start:       time.Now(),
	}
	for _, opt := range opts {
		opt(q)
	}
	return q
}

// applySteps sets the bitrate of all steps that are due at now.
func (q *Queue) applySteps(now time.Time) {
	for len(q.steps) > 0 && now.Sub(q.start) >= q.steps[0].At {
		q.limiter.SetLimitAt(q.start.Add(q.steps[0].At), rate.Limit(q.steps[0].Bitrate/8))
		q.steps = q.steps[1:]
	}
}

// Push implements netsim.Queue.
func (q *Queue) Push(pkt *netsim.QueuedPacket) {
	// Packets larger than the burst can never be sent by the limiter.
	if len(pkt.Payload) > q.limiter.Burst() {
		return
	}
	if q.headDrop {
		for q.currentSize+len(pkt.Payload) > q.queueSize && len(q.packets) > 0 {
			q.currentSize -= len(q.packets[0].Payload)
			q.packets[0] = nil
			q.packets = q.packets[1:]
		}
	}
	if q.currentSize+len(pkt.Payload) > q.queueSize {
		return
	}
	q.packets = append(q.packets, pkt)
	q.currentSize += len(pkt.Payload)
}

// Pop implements netsim.Queue.
func (q *Queue) Pop() (pkt *netsim.QueuedPacket) {
	if q.Empty() {
		return nil
	}
	now := time.Now()
	q.applySteps(now)
	if q.limiter.Limit() == 0 || !q.limiter.AllowN(now, len(q.packets[0].Payload)) {
		return nil
	}
	pkt = q.packets[0]
	q.packets[0] = nil
	q.packets = q.packets[1:]
	q.currentSize -= len(pkt.Payload)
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
	now := time.Now()
	q.applySteps(now)

	var nextStep time.Time
	if len(q.steps) > 0 {
		nextStep = q.start.Add(q.steps[0].At)
	}
	if q.limiter.Limit() == 0 {
		return nextStep
	}
	if q.limiter.TokensAt(now) >= float64(len(q.packets[0].Payload)) {
		return now
	}
	res := q.limiter.ReserveN(now, len(q.packets[0].Payload))
	next := now.Add(res.DelayFrom(now))
	res.CancelAt(now)
	if !nextStep.IsZero() && nextStep.Before(next) {
		return nextStep
	}
	return next
}

// TcLog implements netsim.TcLogProvider.
func (q *Queue) TcLog() netsim.TcLogData {
	return netsim.TcLogData{
		Bandwidth: float64(q.limiter.Limit()) * 8,
		Burst:     q.limiter.Burst(),
		Limit:     q.queueSize,
	}
}
