package simulation

import (
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/internal/media"
	"github.com/mengelbart/netsim/internal/roq"
	"github.com/mengelbart/syncodec"
	"github.com/stretchr/testify/assert"
)

func TestRoQ(t *testing.T) {
	t.Setenv("QLOGDIR", t.TempDir())
	bw := float64(1_250_000) // bit/s
	owd := 20 * time.Millisecond
	bdp := int(2 * bw / 8 * owd.Seconds()) // bytes
	cases := []struct {
		name     string
		forward  pathFactory
		backward pathFactory
	}{
		{
			name:     "bdp=1,headDrop=false",
			forward:  pathFactoryFunc(owd, bw, 5000, bdp, false),
			backward: pathFactoryFunc(owd, bw, 5000, bdp, false),
		},
		{
			name:     "bdp=10,headDrop=false",
			forward:  pathFactoryFunc(owd, bw, 5000, 10*bdp, false),
			backward: pathFactoryFunc(owd, bw, 5000, 10*bdp, false),
		},
	}
	for _, mode := range []roq.Mode{roq.ModeDatagram, roq.ModeStreamPerFrame} {
		t.Run(mode.String(), func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						n := netsim.NewNet(tc.forward(), tc.backward())
						senderConn, err := n.NIC(netsim.LeftLocation, netip.MustParseAddr("10.0.0.1")).
							ListenPacket("udp4", "10.0.0.1:0")
						assert.NoError(t, err)
						receiverConn, err := n.NIC(netsim.RightLocation, netip.MustParseAddr("10.0.0.2")).
							ListenPacket("udp4", "10.0.0.2:8080")
						assert.NoError(t, err)

						ctx := t.Context()
						var wg sync.WaitGroup
						var stats media.ReceiverStats
						rec := media.NewRecorder()
						wg.Go(func() {
							var err error
							stats, err = roq.RunReceiver(ctx, receiverConn, roq.WithReceiverRecorder(rec))
							assert.NoError(t, err)
						})
						gen, err := syncodec.NewStatisticalGenerator(
							syncodec.WithInitialTargetBitrate(1_000_000),
							syncodec.WithSeed(1),
						)
						assert.NoError(t, err)
						start := time.Now()
						var lastLog time.Time
						logTargetBitrate := func(bps int) {
							if now := time.Now(); now.Sub(lastLog) >= time.Second {
								lastLog = now
								t.Logf("t=%v target bitrate %d bit/s", now.Sub(start), bps)
							}
						}
						assert.NoError(t, roq.RunSender(ctx, senderConn, receiverConn.LocalAddr(), gen, 10*time.Second,
							roq.WithTargetBitrateHandler(logTargetBitrate), roq.WithMode(mode), roq.WithRecorder(rec)))
						wg.Wait()
						assert.Greater(t, stats.Packets, 0)
						t.Logf("received %d packets, %d bytes", stats.Packets, stats.Bytes)
						writeRecording(t, rec)

						assert.NoError(t, n.Close())
						synctest.Wait()
					})
				})
			}
		})
	}
}
