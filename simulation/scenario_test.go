package simulation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/delay"
	"github.com/mengelbart/netsim/ratelimit"
	"github.com/stretchr/testify/assert"
)

// scenario is a media path setup shared by the WebRTC and RoQ tests.
type scenario struct {
	name     string
	forward  pathFactory
	backward pathFactory
	duration time.Duration
	// link is the forward capacity over time, starting with the initial rate at 0.
	link []ratelimit.Step
}

func mediaScenarios() []scenario {
	bw := float64(1_250_000) // bit/s
	owd := 20 * time.Millisecond
	bdp := int(2 * bw / 8 * owd.Seconds()) // bytes
	constant := []ratelimit.Step{{Bitrate: bw}}
	steps := []ratelimit.Step{
		{At: 5 * time.Second, Bitrate: bw / 2},
		{At: 10 * time.Second, Bitrate: bw},
	}
	return []scenario{
		{
			name:     "bdp=1,headDrop=false",
			forward:  pathFactoryFunc(owd, bw, 5000, bdp, false),
			backward: pathFactoryFunc(owd, bw, 5000, bdp, false),
			duration: 10 * time.Second,
			link:     constant,
		},
		{
			name:     "bdp=10,headDrop=false",
			forward:  pathFactoryFunc(owd, bw, 5000, 10*bdp, false),
			backward: pathFactoryFunc(owd, bw, 5000, 10*bdp, false),
			duration: 10 * time.Second,
			link:     constant,
		},
		{
			name:     "step,bdp=1,headDrop=false",
			forward:  steppedPathFactory(owd, bw, 5000, bdp, steps),
			backward: pathFactoryFunc(owd, bw, 5000, bdp, false),
			duration: 15 * time.Second,
			link:     append([]ratelimit.Step{{Bitrate: bw}}, steps...),
		},
	}
}

func steppedPathFactory(owd time.Duration, bandwidth float64, burst, queueSize int, steps []ratelimit.Step) pathFactory {
	return func() []netsim.Node {
		return []netsim.Node{
			netsim.NewQueueNode(ratelimit.NewQueue(bandwidth, burst, queueSize, false, ratelimit.WithSteps(steps...))),
			netsim.NewQueueNode(delay.NewQueue(owd)),
		}
	}
}

// writeLink writes the forward capacity of s to $NETSIM_OUT as
// <test>_link.csv with columns time_s and capacity_bps.
func writeLink(t *testing.T, s scenario) {
	t.Helper()
	dir := os.Getenv("NETSIM_OUT")
	if dir == "" {
		return
	}
	var b strings.Builder
	b.WriteString("time_s,capacity_bps\n")
	for _, st := range s.link {
		fmt.Fprintf(&b, "%f,%.0f\n", st.At.Seconds(), st.Bitrate)
	}
	fmt.Fprintf(&b, "%f,%.0f\n", s.duration.Seconds(), s.link[len(s.link)-1].Bitrate)
	name := strings.ReplaceAll(t.Name(), "/", "_") + "_link.csv"
	assert.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(b.String()), 0o644))
}
