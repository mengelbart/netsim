# netsim

netsim is an in-process network simulator for Go. It connects simulated NICs
through configurable forward and backward paths made of nodes. The
subpackages `delay`, `ratelimit`, `loss`, `codel` (CoDel, RFC 8289) and `dualq` (DualPI2, L4S) provide
node implementations. NICs hand out `PacketConn`s,
which implement `net.PacketConn` and `net.Conn`, so protocol implementations
such as quic-go can run over the simulated network instead of real UDP
sockets. `PacketConn` also supports sending and receiving ECN codepoints.

On Linux, `NewOOBConn` wraps a `PacketConn` so that quic-go enables ECN on it
(`quic.Transport{Conn: netsim.NewOOBConn(pc)}`).

## Usage

```go
package main

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/delay"
	"github.com/mengelbart/netsim/ratelimit"
)

func main() {
	path := func() []netsim.Node {
		return []netsim.Node{
			netsim.NewQueueNode(ratelimit.NewQueue(1_000_000, 1500, 15_000, false)), // 1 Mbit/s
			netsim.NewQueueNode(delay.NewQueue(20 * time.Millisecond)),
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

Use `delay.NewJitterQueue(20*time.Millisecond, 5*time.Millisecond, 42, mode)`
to sample a one-way delay uniformly between 20 and 25 ms per packet with seed
42. Choose `delay.FIFO` to hold packets behind earlier packets or
`delay.Reorder` to deliver packets in due time order.

To pause a bottleneck for 500 ms starting two seconds after queue creation, pass
this option to a `ratelimit.NewQueue` initialized at 1 Mbit/s.

```go
ratelimit.WithSteps(
	ratelimit.Step{At: 2 * time.Second, Bitrate: 0},
	ratelimit.Step{At: 2500 * time.Millisecond, Bitrate: 1_000_000},
)
```

During the pause, arriving packets use the queue's existing buffer limit and
drop policy. The token bucket keeps its credit and resumes accruing tokens and
serving queued packets at the restored bitrate.
