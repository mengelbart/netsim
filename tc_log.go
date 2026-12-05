package netsim

import (
	"math"
	"strconv"
	"time"
)

type TcLogData struct {
	Bandwidth float64
	Burst     int
	Limit     int
	Delay     int64
}

type TcLogProvider interface {
	TcLog() TcLogData
}

type tcLogEntry struct {
	TrafficControl bool    `json:"traffic_control"`
	Duration       float64 `json:"duration"` // seconds
	Bandwidth      string  `json:"bandwidth"`
	Burst          int     `json:"burst"`
	Limit          int     `json:"limit"`
	Delay          int64   `json:"delay"` // microseconds
	Time           string  `json:"time"`
}

func newTcLogEntry(path *Path, start time.Time, duration time.Duration) tcLogEntry {
	tc := tcLogEntry{
		TrafficControl: true,
		Duration:       duration.Seconds(),
		Time:           start.Format(time.RFC3339Nano),
	}

	// Delays sum up. Bandwidth, burst and limit come from the bottleneck, the
	// first node with the lowest bandwidth.
	bottleneck := math.Inf(1)
	for _, n := range path.nodes {
		provider, ok := n.(TcLogProvider)
		if !ok {
			continue
		}
		data := provider.TcLog()
		tc.Delay += data.Delay
		if data.Bandwidth > 0 && data.Bandwidth < bottleneck {
			bottleneck = data.Bandwidth
			tc.Bandwidth = formatBitrateTC(data.Bandwidth)
			tc.Burst = data.Burst
			tc.Limit = data.Limit
		}
	}

	return tc
}

func formatBitrateTC(bitrate float64) string {
	switch {
	case bitrate >= 1_000_000 && math.Mod(bitrate, 1_000_000) == 0:
		return strconv.FormatFloat(bitrate/1_000_000, 'f', -1, 64) + "mbit"
	case bitrate >= 1_000 && math.Mod(bitrate, 1_000) == 0:
		return strconv.FormatFloat(bitrate/1_000, 'f', -1, 64) + "kbit"
	default:
		return strconv.FormatFloat(bitrate, 'f', -1, 64) + "bit"
	}
}
