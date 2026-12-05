package dualq

import (
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pushAged queues n packets with the given ECN and sojourn time.
func pushAged(q *dualPi2, n, size int, ecn netsim.ECN, age time.Duration) {
	for range n {
		q.push(&netsim.QueuedPacket{Payload: make([]byte, size), Info: netsim.PacketInfo{ECN: ecn}})
	}
	for _, iq := range []*internalQueue{q.lq, q.cq} {
		for _, qp := range iq.queue {
			qp.queuedTs = time.Now().Add(-age)
		}
	}
}

func TestRecurZeroAndOne(t *testing.T) {
	c := 0.0
	var hit bool
	for range 100 {
		c, hit = recur(c, 0)
		assert.False(t, hit)
	}
	assert.Equal(t, 0.0, c)

	hits := 0
	for range 100 {
		c, hit = recur(c, 1)
		if hit {
			hits++
		}
	}
	// The counter must exceed 1, so the first call only primes it.
	assert.Equal(t, 99, hits)
}

func TestRecurFrequency(t *testing.T) {
	for _, p := range []float64{0.01, 0.1, 0.25, 0.5, 0.9} {
		c := 0.0
		hits := 0
		n := 1000
		for range n {
			var hit bool
			c, hit = recur(c, p)
			if hit {
				hits++
			}
			assert.GreaterOrEqual(t, c, 0.0)
			assert.LessOrEqual(t, c, 1.0+1e-9)
		}
		expected := p * float64(n)
		assert.InDelta(t, expected, float64(hits), 1, "p=%v", p)
	}
}

func TestRecurEvenSpacing(t *testing.T) {
	c := 0.0
	var hits []int
	for i := range 20 {
		var hit bool
		c, hit = recur(c, 0.25)
		if hit {
			hits = append(hits, i)
		}
	}
	assert.Equal(t, []int{4, 8, 12, 16}, hits)
}

func TestPushLimitCountsBothQueues(t *testing.T) {
	q := newDualPi2(1_000_000)
	ecns := []netsim.ECN{netsim.ECNECT1, netsim.ECNNonECT}
	for i := range 100 {
		q.push(&netsim.QueuedPacket{Payload: make([]byte, 1000), Info: netsim.PacketInfo{ECN: ecns[i%2]}})
	}
	assert.Equal(t, 31, q.lq.len()+q.cq.len())
	assert.Positive(t, q.lq.len())
	assert.Positive(t, q.cq.len())
	assert.LessOrEqual(t, q.lq.bytes+q.cq.bytes, q.limit)

	require.NotNil(t, q.pop())
	q.push(&netsim.QueuedPacket{Payload: make([]byte, 1000)})
	assert.Equal(t, 31, q.lq.len()+q.cq.len())
}

func TestLaqmRamp(t *testing.T) {
	cases := []struct {
		age  time.Duration
		want float64
	}{
		{0, 0},
		{500 * time.Microsecond, 0},
		{800 * time.Microsecond, 0},
		{900 * time.Microsecond, 0.25},
		{1000 * time.Microsecond, 0.5},
		{1100 * time.Microsecond, 0.75},
		{1200 * time.Microsecond, 1},
		{50 * time.Millisecond, 1},
	}
	for _, c := range cases {
		synctest.Test(t, func(t *testing.T) {
			q := newDualPi2(1_000_000)
			pushAged(q, 1, 100, netsim.ECNECT1, c.age)
			assert.InDelta(t, c.want, q.laqm(), 1e-9, "age=%v", c.age)
		})
	}
}

func TestLaqmEmptyQueue(t *testing.T) {
	q := newDualPi2(1_000_000)
	assert.Equal(t, 0.0, q.laqm())
}

func TestUpdateCoupling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDualPi2(1_000_000)
		pushAged(q, 1, 100, netsim.ECNNonECT, 20*time.Millisecond)

		// alpha*(20ms-15ms) + beta*(20ms-0)
		q.update()
		assert.InDelta(t, 0.06075, q.pPrime, 1e-9)
		assert.InDelta(t, q.k*q.pPrime, q.pCL, 1e-12)
		assert.InDelta(t, q.pPrime*q.pPrime, q.pC, 1e-12)

		// Constant delay leaves only the integral term.
		q.update()
		assert.InDelta(t, 0.0615, q.pPrime, 1e-9)
		assert.InDelta(t, q.k*q.pPrime, q.pCL, 1e-12)
		assert.InDelta(t, q.pPrime*q.pPrime, q.pC, 1e-12)
	})
}

func TestUpdateDecaysToZeroBelowTarget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDualPi2(1_000_000)
		q.pPrime = 0.5
		pushAged(q, 1, 100, netsim.ECNNonECT, 5*time.Millisecond)
		q.prevq = 5 * time.Millisecond

		prev := q.pPrime
		for range 1000 {
			q.update()
			assert.LessOrEqual(t, q.pPrime, prev)
			assert.GreaterOrEqual(t, q.pPrime, 0.0)
			prev = q.pPrime
		}
		assert.Equal(t, 0.0, q.pPrime)
		assert.Equal(t, 0.0, q.pC)
		assert.Equal(t, 0.0, q.pCL)
	})
}

func TestUpdateUsesLargerQueueDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDualPi2(1_000_000)
		q.push(&netsim.QueuedPacket{Payload: make([]byte, 100), Info: netsim.PacketInfo{ECN: netsim.ECNECT1}})
		q.lq.queue[0].queuedTs = time.Now().Add(-40 * time.Millisecond)
		q.push(&netsim.QueuedPacket{Payload: make([]byte, 100)})
		q.cq.queue[0].queuedTs = time.Now().Add(-1 * time.Millisecond)

		q.update()
		assert.Equal(t, 40*time.Millisecond, q.prevq)
	})
}

func TestUpdateSaturationKeepsCouplingBounds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDualPi2(1_000_000)
		pushAged(q, 1, 100, netsim.ECNNonECT, 10*time.Second)
		for range 100 {
			q.update()
			assert.LessOrEqual(t, q.pPrime, 1.0)
			assert.LessOrEqual(t, q.pC, 1.0)
		}
		assert.Equal(t, 1.0, q.pPrime)
		assert.Equal(t, 1.0, q.pC)
		assert.Equal(t, q.k, q.pCL)
	})
}

func TestPopL4SMarksAboveRamp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDualPi2(1_000_000)
		pushAged(q, 10, 100, netsim.ECNECT1, 5*time.Millisecond)

		var ecns []netsim.ECN
		for p := q.pop(); p != nil; p = q.pop() {
			ecns = append(ecns, p.Info.ECN)
		}
		require.Len(t, ecns, 10)
		// Pops 2..8 leave more than one packet queued and see p_L = 1.
		for i := 1; i < 8; i++ {
			assert.Equal(t, netsim.ECNCE, ecns[i], "pop %d", i)
		}
		// Marking is suppressed with at most one packet left in the queue.
		assert.Equal(t, netsim.ECNECT1, ecns[8])
		assert.Equal(t, netsim.ECNECT1, ecns[9])
	})
}

func TestPopL4SNoMarksBelowRamp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDualPi2(1_000_000)
		pushAged(q, 10, 100, netsim.ECNECT1, 500*time.Microsecond)
		n := 0
		for p := q.pop(); p != nil; p = q.pop() {
			assert.Equal(t, netsim.ECNECT1, p.Info.ECN)
			n++
		}
		assert.Equal(t, 10, n)
	})
}

func TestPopL4SCoupledMarking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newDualPi2(1_000_000)
		q.pCL = 0.2
		pushAged(q, 100, 100, netsim.ECNECT1, 0)
		marked, n := 0, 0
		for p := q.pop(); p != nil; p = q.pop() {
			n++
			if p.Info.ECN == netsim.ECNCE {
				marked++
			}
		}
		assert.Equal(t, 100, n)
		assert.InDelta(t, 20, marked, 1)
	})
}

func TestPopClassicDropsNotECT(t *testing.T) {
	q := newDualPi2(1_000_000)
	q.pC = 0.2
	pushAged(q, 100, 100, netsim.ECNNonECT, 0)
	n := 0
	for p := q.pop(); p != nil; p = q.pop() {
		assert.Equal(t, netsim.ECNNonECT, p.Info.ECN)
		n++
	}
	assert.InDelta(t, 80, n, 1)
	assert.True(t, q.empty())
}

func TestPopClassicMarksECT0(t *testing.T) {
	q := newDualPi2(1_000_000)
	q.pC = 0.2
	require.Less(t, q.pC, q.pCmax)
	pushAged(q, 100, 100, netsim.ECNECT0, 0)
	marked, n := 0, 0
	for p := q.pop(); p != nil; p = q.pop() {
		n++
		if p.Info.ECN == netsim.ECNCE {
			marked++
		}
	}
	assert.Equal(t, 100, n)
	assert.InDelta(t, 20, marked, 1)
}

func TestPopClassicOverloadDropsECT0(t *testing.T) {
	q := newDualPi2(1_000_000)
	q.pC = 0.3
	require.GreaterOrEqual(t, q.pC, q.pCmax)
	pushAged(q, 100, 100, netsim.ECNECT0, 0)
	n := 0
	for p := q.pop(); p != nil; p = q.pop() {
		assert.Equal(t, netsim.ECNECT0, p.Info.ECN)
		n++
	}
	assert.InDelta(t, 70, n, 1)
}

func TestPopL4SOverloadSaturation(t *testing.T) {
	q := newDualPi2(1_000_000)
	q.pPrime = 0.5
	q.pCL = q.k * q.pPrime
	q.pC = math.Pow(q.pPrime, 2)
	require.GreaterOrEqual(t, q.pCL, q.pLmax)
	pushAged(q, 100, 100, netsim.ECNECT1, 0)
	n := 0
	for p := q.pop(); p != nil; p = q.pop() {
		assert.Equal(t, netsim.ECNCE, p.Info.ECN)
		n++
	}
	assert.Positive(t, n)
	assert.Less(t, n, 100)
}
