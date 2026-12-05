package dualq

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
)

func TestNodeConcurrentUpdates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var received atomic.Int64
		node := netsim.NewQueueNode(NewQueue(1_000_000, 1500))
		w := node.Link(netsim.PacketWriterFunc(func(b []byte, _ netsim.PacketInfo) (int, error) {
			received.Add(1)
			return len(b), nil
		}))

		for range 200 {
			if _, err := w.WritePacket(make([]byte, 1000), netsim.PacketInfo{}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		if err := node.Close(); err != nil {
			t.Fatal(err)
		}
		if received.Load() == 0 {
			t.Fatal("no packets forwarded")
		}
	})
}
