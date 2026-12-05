package netsim_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/delay"
	"github.com/mengelbart/netsim/dualq"
	"github.com/mengelbart/netsim/loss"
	"github.com/mengelbart/netsim/ratelimit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteTcLogRealQueues(t *testing.T) {
	n := netsim.NewNet([]netsim.Node{
		netsim.NewQueueNode(delay.NewQueue(20 * time.Millisecond)),
		netsim.NewQueueNode(dualq.NewQueue(2_000_000, 3000)),
		loss.NewNode(0),
		netsim.NewQueueNode(ratelimit.NewQueue(1_000_000, 1500, 10_000, false)),
		netsim.NewQueueNode(delay.NewQueue(30 * time.Millisecond)),
	}, nil)
	t.Cleanup(func() { assert.NoError(t, n.Close()) })

	file := filepath.Join(t.TempDir(), "tc.log")
	require.NoError(t, n.WriteTcLogForwardPath(file, 0))

	f, err := os.Open(file)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, f.Close()) })
	s := bufio.NewScanner(f)
	require.True(t, s.Scan())

	var entry struct {
		Bandwidth string `json:"bandwidth"`
		Burst     int    `json:"burst"`
		Limit     int    `json:"limit"`
		Delay     int64  `json:"delay"`
	}
	require.NoError(t, json.Unmarshal(s.Bytes(), &entry))
	assert.Equal(t, int64(50_000), entry.Delay)
	assert.Equal(t, "1mbit", entry.Bandwidth)
	assert.Equal(t, 1500, entry.Burst)
	assert.Equal(t, 10_000, entry.Limit)
}
