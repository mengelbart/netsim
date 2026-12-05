package dualq

import (
	"time"

	"github.com/mengelbart/netsim"
	"golang.org/x/time/rate"
)

func markCE(pkt *netsim.QueuedPacket) {
	pkt.Info.ECN = netsim.ECNCE
}

// queue is a rate limited DualPI2 queue implementing netsim.Queue.
type queue struct {
	limiter    *rate.Limiter
	linkRate   float64
	aqm        *dualPi2
	nextUpdate time.Time
}

func newQueue(bitrate float64, burst int) *queue {
	aqm := newDualPi2(int(bitrate))
	return &queue{
		limiter:    rate.NewLimiter(rate.Limit(bitrate/8), burst), // convert bit/s byte/s
		linkRate:   bitrate,
		aqm:        aqm,
		nextUpdate: time.Now().Add(aqm.tUpdate),
	}
}

func NewNode(bitrate float64, burst int) netsim.Node {
	return netsim.NewQueueNode(newQueue(bitrate, burst))
}

func (q *queue) TcLog() netsim.TcLogData {
	return netsim.TcLogData{
		Bandwidth: q.linkRate,
		Burst:     q.limiter.Burst(),
		Limit:     q.aqm.limit,
	}
}

// Push implements netsim.Queue.
func (q *queue) Push(pkt *netsim.QueuedPacket) {
	// Packets larger than the burst can never be sent by the limiter.
	if len(pkt.Payload) > q.limiter.Burst() {
		return
	}
	q.update(time.Now())
	q.aqm.push(pkt)
}

// Pop implements netsim.Queue.
func (q *queue) Pop() *netsim.QueuedPacket {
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
func (q *queue) Empty() bool {
	return q.aqm.empty()
}

// Next implements netsim.Queue.
func (q *queue) Next() time.Time {
	next := q.nextSend(time.Now())
	if q.nextUpdate.Before(next) {
		return q.nextUpdate
	}
	return next
}

// update runs one AQM update for each update interval elapsed until now.
func (q *queue) update(now time.Time) {
	for !now.Before(q.nextUpdate) {
		q.aqm.update()
		q.nextUpdate = q.nextUpdate.Add(q.aqm.tUpdate)
	}
}

func (q *queue) nextSend(now time.Time) time.Time {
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
