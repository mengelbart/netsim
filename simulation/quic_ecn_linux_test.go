//go:build linux

package simulation

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/codel"
	"github.com/mengelbart/netsim/delay"
	"github.com/mengelbart/netsim/dualq"
	quicgo "github.com/quic-go/quic-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var _ quicgo.OOBCapablePacketConn = (*netsim.OOBConn)(nil)

func TestQUICECN(t *testing.T) {
	t.Setenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING", "true")
	bw := float64(5_000_000) // bit/s
	owd := 20 * time.Millisecond
	cases := []struct {
		name  string
		queue func() netsim.Queue
	}{
		{name: "dualq", queue: func() netsim.Queue { return dualq.NewQueue(bw, 5000) }},
		{name: "codel", queue: func() netsim.Queue { return codel.NewQueue(bw, 5000, 0, codel.WithECN()) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			qlogDir := t.TempDir()
			t.Setenv("QLOGDIR", qlogDir)
			synctest.Test(t, func(t *testing.T) {
				// Data flows from the right client to the left server over the
				// backward path.
				n := netsim.NewNet(
					[]netsim.Node{netsim.NewQueueNode(delay.NewQueue(owd))},
					[]netsim.Node{netsim.NewQueueNode(tc.queue()), netsim.NewQueueNode(delay.NewQueue(owd))},
				)
				serverConn, clientConn := newConnPair(t, n)
				server := netsim.NewOOBConn(serverConn)
				client := netsim.NewOOBConn(clientConn)
				runTransfer(t, server, client, clientConn.RemoteAddr(), 5*time.Second)
				assert.NoError(t, n.Close())
				synctest.Wait()
			})

			for _, perspective := range []string{"server", "client"} {
				files, err := filepath.Glob(filepath.Join(qlogDir, "*_"+perspective+".sqlog"))
				require.NoError(t, err)
				require.Len(t, files, 1)
				stats := readQlogECN(t, files[0])
				assert.True(t, stats.capable, "%s: ECN state not capable", perspective)
				if perspective == "client" {
					assert.Positive(t, stats.ackedCE, "client: no CE marks in received ACKs")
				}
			}
		})
	}
}

type qlogECNStats struct {
	capable bool
	ackedCE uint64
}

// readQlogECN reads a JSON-SEQ qlog file and returns whether the ECN state
// became capable and the highest CE count of received ACK frames.
func readQlogECN(t *testing.T, path string) qlogECNStats {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var stats qlogECNStats
	for record := range bytes.SplitSeq(data, []byte{0x1e}) {
		record = bytes.TrimSpace(record)
		if len(record) == 0 {
			continue
		}
		var ev struct {
			Name string `json:"name"`
			Data struct {
				New    json.RawMessage `json:"new"`
				Frames []struct {
					FrameType string `json:"frame_type"`
					CE        uint64 `json:"ce"`
				} `json:"frames"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(record, &ev))
		switch ev.Name {
		case "recovery:ecn_state_updated":
			if string(ev.Data.New) == `"capable"` {
				stats.capable = true
			}
		case "transport:packet_received":
			for _, f := range ev.Data.Frames {
				if f.FrameType == "ack" {
					stats.ackedCE = max(stats.ackedCE, f.CE)
				}
			}
		}
	}
	return stats
}
