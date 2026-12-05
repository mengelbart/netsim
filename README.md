# netsim

netsim is an in-process network simulator for Go. It connects simulated NICs
through configurable forward and backward paths made of nodes such as delay,
rate limiting, loss and DualPI2 (L4S) queues. NICs hand out `PacketConn`s,
which implement `net.PacketConn` and `net.Conn`, so protocol implementations
such as quic-go can run over the simulated network instead of real UDP
sockets. `PacketConn` also supports sending and receiving ECN codepoints.

On Linux, `NewOOBConn` wraps a `PacketConn` so that quic-go enables ECN on it
(`quic.Transport{Conn: netsim.NewOOBConn(pc)}`). quic-go only sends ECT(0).
`OOBConn.SetRemapECT0(true)` sends ECT(0) as ECT(1) and reports received
ECT(1) as ECT(0), so that quic-go traffic uses the L4S queue of DualPI2.
Enable it on both ends.

## Usage

```go
package main

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/mengelbart/netsim"
)

func main() {
	path := func() []netsim.Node {
		return []netsim.Node{
			netsim.NewQueueNode(netsim.NewRateQueue(1_000_000, 1500, 15_000, false)), // 1 Mbit/s
			netsim.NewQueueNode(netsim.NewDelayQueue(20 * time.Millisecond)),
		}
	}
	n := netsim.NewNet(path(), path())
	defer n.Close()

	server, err := n.NIC(netsim.RightLocation, netip.MustParseAddr("10.0.0.2")).
		ListenPacket("udp", "10.0.0.2:8080")
	if err != nil {
		panic(err)
	}
	client, err := n.NIC(netsim.LeftLocation, netip.MustParseAddr("10.0.0.1")).
		Dial("udp", "10.0.0.2:8080")
	if err != nil {
		panic(err)
	}

	if _, err := client.Write([]byte("hello")); err != nil {
		panic(err)
	}
	buf := make([]byte, 1500)
	m, from, err := server.ReadFrom(buf)
	if err != nil {
		panic(err)
	}
	fmt.Printf("%s from %v\n", buf[:m], from)
}
```

Packets written from the left location traverse the forward path, packets
written from the right location traverse the backward path.
