package netsim

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type tcLogTestNode struct {
	data TcLogData
}

func (n *tcLogTestNode) Link(pw PacketWriter) PacketWriter { return pw }
func (n *tcLogTestNode) Close() error                      { return nil }
func (n *tcLogTestNode) TcLog() TcLogData                  { return n.data }

type plainTestNode struct{}

func (plainTestNode) Link(pw PacketWriter) PacketWriter { return pw }
func (plainTestNode) Close() error                      { return nil }

func TestTcLogEntryCombinesNodes(t *testing.T) {
	path := NewPath([]Node{
		&tcLogTestNode{data: TcLogData{Delay: 10_000}},
		&tcLogTestNode{data: TcLogData{Bandwidth: 2_000_000, Burst: 3000, Limit: 50_000}},
		plainTestNode{},
		&tcLogTestNode{data: TcLogData{Delay: 5_500}},
		&tcLogTestNode{data: TcLogData{Bandwidth: 1_000_000, Burst: 1500, Limit: 20_000}},
		&tcLogTestNode{data: TcLogData{Bandwidth: 1_000_000, Burst: 9000, Limit: 90_000}},
		&tcLogTestNode{data: TcLogData{Bandwidth: 5_000_000, Burst: 100, Limit: 100}},
	})
	tc := newTcLogEntry(path, time.Now(), time.Second)
	assert.Equal(t, int64(15_500), tc.Delay)
	assert.Equal(t, "1mbit", tc.Bandwidth)
	assert.Equal(t, 1500, tc.Burst)
	assert.Equal(t, 20_000, tc.Limit)
}

func TestTcLogEntryRealQueues(t *testing.T) {
	nodes := []Node{
		NewQueueNode(NewDelayQueue(20 * time.Millisecond)),
		NewQueueNode(NewRateQueue(1_000_000, 1500, 10_000, false)),
		NewQueueNode(NewDelayQueue(30 * time.Millisecond)),
	}
	path := NewPath(nodes)
	t.Cleanup(func() { assert.NoError(t, path.Close()) })

	tc := newTcLogEntry(path, time.Now(), 0)
	assert.Equal(t, int64(50_000), tc.Delay)
	assert.Equal(t, "1mbit", tc.Bandwidth)
	assert.Equal(t, 1500, tc.Burst)
	assert.Equal(t, 10_000, tc.Limit)
}

func TestTcLogEntryNoProviders(t *testing.T) {
	tc := newTcLogEntry(NewPath([]Node{plainTestNode{}}), time.Now(), 0)
	assert.Equal(t, "", tc.Bandwidth)
	assert.Zero(t, tc.Delay)
	assert.Zero(t, tc.Burst)
	assert.Zero(t, tc.Limit)
}

func TestTcLogEntrySubSecondDuration(t *testing.T) {
	tc := newTcLogEntry(NewPath(nil), time.Now(), 1500*time.Millisecond)
	assert.Equal(t, 1.5, tc.Duration)

	buf, err := json.Marshal(tc)
	require.NoError(t, err)
	assert.Contains(t, string(buf), `"duration":1.5`)
}

func TestFormatBitrateTC(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0bit"},
		{500, "500bit"},
		{1_000, "1kbit"},
		{1_500_000, "1500kbit"},
		{2_000_000, "2mbit"},
		{1234.5, "1234.5bit"},
		{0.25, "0.25bit"},
		{1_000_000.5, "1000000.5bit"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, formatBitrateTC(c.in), "bitrate %v", c.in)
	}
}

func TestWriteTcLogForwardPath(t *testing.T) {
	n := &Net{forwardPath: NewPath([]Node{
		&tcLogTestNode{data: TcLogData{Delay: 1000}},
		&tcLogTestNode{data: TcLogData{Bandwidth: 1500.5, Burst: 10, Limit: 20}},
	})}
	file := filepath.Join(t.TempDir(), "tc.log")
	require.NoError(t, n.WriteTcLogForwardPath(file, 250*time.Millisecond))

	buf, err := os.ReadFile(file)
	require.NoError(t, err)
	lines := strings.Split(string(buf), "\n")
	require.Len(t, lines, 2)

	var start, end tcLogEntry
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &start))
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &end))
	assert.Equal(t, 0.25, start.Duration)
	assert.Equal(t, "1500.5bit", start.Bandwidth)
	assert.Equal(t, int64(1000), start.Delay)
	assert.Equal(t, 10, start.Burst)
	assert.Equal(t, 20, start.Limit)
	assert.Zero(t, end.Duration)
}
