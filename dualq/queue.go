package dualq

import (
	"time"

	"github.com/mengelbart/netsim"
)

// mtu is the maximum packet size in bytes assumed by the queue.
const mtu = 1200

type dualPi2 struct {
	k  float64
	cq *internalQueue
	lq *internalQueue

	limit int

	pCL float64
	pC  float64

	prevq  time.Duration
	pPrime float64

	scheduler *wrr

	// ramp values
	minThreshold time.Duration
	rampRange    time.Duration
	thLen        int
	pLmax        float64
	maxThreshold time.Duration

	// pi2 values
	target  time.Duration
	rttMax  time.Duration
	pCmax   float64
	tUpdate time.Duration
	alpha   float64
	beta    float64
}

func newDualPi2(maxLinkRate int) *dualPi2 {
	k := float64(2)

	target := 15 * time.Millisecond
	rttMax := 100 * time.Millisecond
	tUpdate := min(target, rttMax/3.0)

	q := &dualPi2{
		k:         k,
		cq:        newInternalQueue(),
		lq:        newInternalQueue(),
		limit:     maxLinkRate / 8 / 4, // bytes sent in 250 ms at maxLinkRate bit/s
		scheduler: newWrr(),

		// ramp
		rampRange:    400 * time.Microsecond,
		minThreshold: 800 * time.Microsecond,
		thLen:        1, // Th_len
		pLmax:        1, // p_Lmax

		// pi2
		target:  target,
		rttMax:  rttMax,
		pCmax:   min(1.0/(k*k), 1.0),
		tUpdate: tUpdate,
		alpha:   0.1 * tUpdate.Seconds() / (rttMax.Seconds() * rttMax.Seconds()),
		beta:    0.3 / rttMax.Seconds(),
	}
	q.maxThreshold = q.minThreshold + q.rampRange

	return q
}

func (q *dualPi2) push(pkt *netsim.QueuedPacket) {
	if q.lq.bytes+q.cq.bytes+len(pkt.Payload) > q.limit {
		// drop
		return
	}

	if pkt.Info.ECN == netsim.ECNECT1 || pkt.Info.ECN == netsim.ECNCE {
		q.lq.push(pkt)
	} else {
		q.cq.push(pkt)
	}
}

// pop should be repeatedly called whenever the lower layer is ready to forward a packet
func (q *dualPi2) pop() *netsim.QueuedPacket {
	for q.lq.bytes+q.cq.bytes > 0 {
		hasL4S := q.lq.bytes > 0
		hasClassic := q.cq.bytes > 0
		scheduleLq := q.scheduler.schedule(hasL4S, hasClassic)

		if scheduleLq { //  L4S scheduled
			pkt := q.lq.pop()

			if q.pCL < q.pLmax { // Check for overload saturation
				var pPrimeL float64
				if q.lq.len() > q.thLen { // >1 packet queued
					pPrimeL = q.laqm() // Native LAQM
				} else {
					pPrimeL = 0 // Suppress marking 1 pkt queue
				}
				pL := max(pPrimeL, q.pCL) // Combining function

				var mark bool
				q.lq.recurCount, mark = recur(q.lq.recurCount, pL)
				if mark { // linear marking
					markCE(pkt)
				}
			} else { // overload saturation
				var mark, drop bool

				q.lq.recurCount, drop = recur(q.lq.recurCount, q.pC)

				if drop { // probability p_C = p'^2
					continue // revert to Classic drop due to overload
				}

				q.lq.recurCount, mark = recur(q.lq.recurCount, q.pCL)

				if mark { // probability p_CL = k * p'
					markCE(pkt) // linear marking of remaining packets
				}
			}

			return pkt

		} else { // Classic scheduled
			pkt := q.cq.pop()
			var mark bool

			q.cq.recurCount, mark = recur(q.cq.recurCount, q.pC)

			if mark { // probability p_C = p'^2
				if pkt.Info.ECN == netsim.ECNNonECT || q.pC >= q.pCmax { // ECN field = not-ECT OR Overload disables ECN
					// drop packet
					continue
				}
				markCE(pkt) // squared mark
			}

			return pkt
		}
	}

	return nil
}

func (q *dualPi2) empty() bool {
	return q.lq.bytes+q.cq.bytes == 0
}

func (q *dualPi2) update() {
	curq := max(q.cq.time(), q.lq.time()) // use greatest queuing time

	q.pPrime = q.pPrime + q.alpha*(curq.Seconds()-q.target.Seconds()) + q.beta*(curq.Seconds()-q.prevq.Seconds())
	q.pPrime = min(max(q.pPrime, 0), 1)

	q.pCL = q.k * q.pPrime     // Coupled L4S prob = base prob * coupling factor
	q.pC = q.pPrime * q.pPrime // Classic prob = (base prob)^2

	q.prevq = curq
}

// laqm is Native L4S AQM
func (q *dualPi2) laqm() float64 {
	qdelay := q.lq.time()
	if qdelay >= q.maxThreshold {
		return 1
	} else if qdelay > q.minThreshold {
		return (qdelay.Seconds() - q.minThreshold.Seconds()) / q.rampRange.Seconds()
	} else {
		return 0
	}
}

// recur returns true with a certain likelihood
func recur(recurCount, likelihood float64) (float64, bool) {
	recurCount += likelihood

	if recurCount > 1 {
		recurCount--
		return recurCount, true
	}

	return recurCount, false
}
