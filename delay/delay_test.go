package delay

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQueueFIFOWithEqualDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(10 * time.Millisecond)
		pkts := make([]*netsim.QueuedPacket, 10)
		for i := range pkts {
			pkts[i] = &netsim.QueuedPacket{Payload: []byte{byte(i)}}
			q.Push(pkts[i])
		}
		due := time.Now().Add(10 * time.Millisecond)
		for i := range pkts {
			assert.False(t, q.Empty())
			assert.Equal(t, due, q.Next())
			assert.Same(t, pkts[i], q.Pop())
		}
		assert.True(t, q.Empty())
	})
}

func TestQueueNode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		qn := netsim.NewQueueNode(NewQueue(time.Second))
		ch := make(chan []byte, 1)
		w := qn.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
			ch <- b
			return len(b), nil
		}))
		start := time.Now()
		payload := make([]byte, 1000)
		payload[17] = 0x17
		n, err := w.WritePacket(payload, netsim.PacketInfo{})
		got := <-ch
		assert.Equal(t, payload, got)
		assert.NoError(t, err)
		assert.Equal(t, 1000, n)
		assert.GreaterOrEqual(t, time.Since(start), time.Second)
		assert.NoError(t, qn.Close())
	})
}

func TestQueueStepIncrease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(10*time.Millisecond, WithSteps(Step{At: 5 * time.Millisecond, Delay: 50 * time.Millisecond}))
		start := time.Now()
		before := &netsim.QueuedPacket{}
		q.Push(before)
		time.Sleep(5 * time.Millisecond)
		after := &netsim.QueuedPacket{}
		q.Push(after)

		assert.Equal(t, start.Add(10*time.Millisecond), q.Next())
		time.Sleep(time.Until(q.Next()))
		assert.Same(t, before, q.Pop())
		assert.Equal(t, start.Add(55*time.Millisecond), q.Next())
		time.Sleep(time.Until(q.Next()))
		assert.Same(t, after, q.Pop())
		assert.True(t, q.Empty())
	})
}

func TestQueueStepDecrease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(50*time.Millisecond, WithSteps(Step{At: 5 * time.Millisecond, Delay: 10 * time.Millisecond}))
		start := time.Now()
		before := &netsim.QueuedPacket{}
		q.Push(before)
		time.Sleep(5 * time.Millisecond)
		after := &netsim.QueuedPacket{}
		q.Push(after)
		time.Sleep(25 * time.Millisecond)
		late := &netsim.QueuedPacket{}
		q.Push(late)

		// Packets pushed after the step are due before the head but wait
		// behind it.
		assert.Equal(t, start.Add(50*time.Millisecond), q.Next())
		time.Sleep(time.Until(q.Next()))
		assert.Same(t, before, q.Pop())
		assert.Equal(t, start.Add(15*time.Millisecond), q.Next())
		assert.Same(t, after, q.Pop())
		assert.Equal(t, start.Add(40*time.Millisecond), q.Next())
		assert.Same(t, late, q.Pop())
		assert.True(t, q.Empty())
	})
}

func TestQueueStepTcLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(10*time.Millisecond, WithSteps(
			Step{At: time.Second, Delay: 20 * time.Millisecond},
			Step{At: 2 * time.Second, Delay: 5 * time.Millisecond},
		))
		assert.Equal(t, int64(10_000), q.TcLog().Delay)
		time.Sleep(time.Second)
		assert.Equal(t, int64(20_000), q.TcLog().Delay)
		time.Sleep(time.Second)
		assert.Equal(t, int64(5_000), q.TcLog().Delay)
	})
}

func TestQueueNodeSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		qn := netsim.NewQueueNode(NewQueue(100*time.Millisecond, WithSteps(
			Step{At: time.Second, Delay: 300 * time.Millisecond},
			Step{At: 2 * time.Second, Delay: 50 * time.Millisecond},
		)))
		type arrival struct {
			sent, received time.Duration
		}
		ch := make(chan arrival, 100)
		start := time.Now()
		w := qn.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
			ch <- arrival{sent: time.Duration(b[0]) * 100 * time.Millisecond, received: time.Since(start)}
			return len(b), nil
		}))
		for i := range 30 {
			_, err := w.WritePacket([]byte{byte(i)}, netsim.PacketInfo{})
			assert.NoError(t, err)
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(time.Second)
		assert.NoError(t, qn.Close())
		close(ch)

		var got []arrival
		for a := range ch {
			got = append(got, a)
		}
		assert.Len(t, got, 30)
		for i, a := range got {
			assert.Equal(t, time.Duration(i)*100*time.Millisecond, a.sent, "FIFO order")
			var want time.Duration
			switch {
			case a.sent < time.Second:
				want = a.sent + 100*time.Millisecond
			case a.sent < 2*time.Second:
				want = a.sent + 300*time.Millisecond
			default:
				// Packets sent shortly after the decrease wait for the last
				// packet sent before it (due at 2.2 s).
				want = max(a.sent+50*time.Millisecond, 2200*time.Millisecond)
			}
			assert.Equal(t, want, a.received, "packet sent at %v", a.sent)
		}
	})
}

func TestQueueNodeJitter(t *testing.T) {
	const base = 20 * time.Millisecond
	const jitter = 10 * time.Millisecond

	type delivery struct {
		id byte
		at time.Duration
	}
	run := func(t *testing.T, mode Mode) []delivery {
		t.Helper()
		var got []delivery
		synctest.Test(t, func(t *testing.T) {
			node := netsim.NewQueueNode(NewJitterQueue(base, jitter, 1, mode))
			defer func() { assert.NoError(t, node.Close()) }()
			start := time.Now()
			deliveries := make(chan delivery, 2)
			writer := node.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
				deliveries <- delivery{id: b[0], at: time.Since(start)}
				return len(b), nil
			}))

			_, err := writer.WritePacket([]byte{1}, netsim.PacketInfo{})
			require.NoError(t, err)
			time.Sleep(time.Millisecond)
			_, err = writer.WritePacket([]byte{2}, netsim.PacketInfo{})
			require.NoError(t, err)
			got = []delivery{<-deliveries, <-deliveries}
		})
		return got
	}

	fifo := run(t, FIFO)
	reordered := run(t, Reorder)
	assert.Equal(t, reordered, run(t, Reorder))
	assert.Equal(t, []byte{2, 1}, []byte{reordered[0].id, reordered[1].id})
	assert.Less(t, reordered[0].at, reordered[1].at)
	assert.GreaterOrEqual(t, reordered[0].at, base+time.Millisecond)
	assert.LessOrEqual(t, reordered[0].at, base+jitter+time.Millisecond)
	assert.GreaterOrEqual(t, reordered[1].at, base)
	assert.LessOrEqual(t, reordered[1].at, base+jitter)
	assert.Equal(t, []delivery{reordered[1], {id: 2, at: reordered[1].at}}, fifo)
}

func TestReorderQueueEqualDueTimes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewJitterQueue(time.Millisecond, 0, 1, Reorder)
		packets := make([]*netsim.QueuedPacket, 4)
		for i := range packets {
			packets[i] = &netsim.QueuedPacket{}
			q.Push(packets[i])
		}
		time.Sleep(time.Until(q.Next()))
		for _, pkt := range packets {
			assert.Same(t, pkt, q.Pop())
		}
		assert.True(t, q.Empty())
	})
}
