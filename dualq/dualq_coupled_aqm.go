// Package dualq provides a DualPI2 (RFC 9332) netsim.Queue with coupled L4S
// and Classic queues.
package dualq

import (
	"time"

	"github.com/mengelbart/netsim"
	"golang.org/x/time/rate"
)

func markCE(pkt *netsim.QueuedPacket) {
	pkt.Info.ECN = netsim.ECNCE
}

// Queue is a rate limited DualPI2 queue implementing netsim.Queue.
type Queue struct {
	limiter    *rate.Limiter
	linkRate   float64
	aqm        *dualPi2
	nextUpdate time.Time
}

// Option configures a Queue.
type Option func(*Queue)

// WithLimit sets the shared byte limit of both queues. The default is the
// number of bytes sent in 250 ms at the link rate.
func WithLimit(bytes int) Option {
	return func(q *Queue) { q.aqm.limit = bytes }
}

// NewQueue returns a DualPI2 queue sending at bitrate bit/s with a token
// bucket of burst bytes.
func NewQueue(bitrate float64, burst int, opts ...Option) *Queue {
	aqm := newDualPi2(int(bitrate))
	q := &Queue{
		limiter:    rate.NewLimiter(rate.Limit(bitrate/8), burst), // convert bit/s byte/s
		linkRate:   bitrate,
		aqm:        aqm,
		nextUpdate: time.Now().Add(aqm.tUpdate),
	}
	for _, opt := range opts {
		opt(q)
	}
	return q
}

// TcLog implements netsim.TcLogProvider.
func (q *Queue) TcLog() netsim.TcLogData {
	return netsim.TcLogData{
		Bandwidth: q.linkRate,
		Burst:     q.limiter.Burst(),
		Limit:     q.aqm.limit,
	}
}

// Push implements netsim.Queue.
func (q *Queue) Push(pkt *netsim.QueuedPacket) {
	// Packets larger than the burst can never be sent by the limiter.
	if len(pkt.Payload) > q.limiter.Burst() {
		return
	}
	q.update(time.Now())
	q.aqm.push(pkt)
}

// Pop implements netsim.Queue.
func (q *Queue) Pop() *netsim.QueuedPacket {
	now := time.Now()
	q.update(now)
	if q.aqm.empty() || q.nextSend(now).After(now) {
		return nil
	}
	pkt := q.aqm.pop()
	if pkt != nil {
		q.limiter.ReserveN(now, len(pkt.Payload))
	}
	return pkt
}

// Empty implements netsim.Queue.
func (q *Queue) Empty() bool {
	return q.aqm.empty()
}

// Next implements netsim.Queue.
func (q *Queue) Next() time.Time {
	next := q.nextSend(time.Now())
	if q.nextUpdate.Before(next) {
		return q.nextUpdate
	}
	return next
}

// update runs one AQM update for each update interval elapsed until now.
func (q *Queue) update(now time.Time) {
	for !now.Before(q.nextUpdate) {
		q.aqm.update()
		q.nextUpdate = q.nextUpdate.Add(q.aqm.tUpdate)
	}
}

func (q *Queue) nextSend(now time.Time) time.Time {
	// TODO: currently we check for MTU independent of actual packet size
	n := min(mtu, q.limiter.Burst())

	if q.limiter.TokensAt(now) >= float64(n) {
		return now
	}
	res := q.limiter.ReserveN(now, n)
	delay := res.Delay()
	res.Cancel()
	return now.Add(delay)
}
