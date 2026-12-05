package webrtc

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/mengelbart/syncodec"
	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/transport/v5/vnet"
	pionwebrtc "github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// vnetMu serializes vnet.NewNet, which updates a global MAC counter unsynchronized.
var vnetMu sync.Mutex

// ReceiverStats summarizes the RTP traffic received by RunReceiver.
type ReceiverStats struct {
	Packets int
	Bytes   int
}

// RunSender offers a VP8 video track over conn, sends the frames of gen for
// duration d once the connection is established and then closes the
// connection.
func RunSender(ctx context.Context, conn net.PacketConn, sig Signaler, gen syncodec.Generator, d time.Duration) error {
	pc, mux, err := newPeerConnection(conn)
	if err != nil {
		return err
	}
	defer func() { _ = mux.Close() }()
	defer func() { _ = pc.Close() }()

	connected, failed := watchState(pc)

	track, err := pionwebrtc.NewTrackLocalStaticSample(
		pionwebrtc.RTPCodecCapability{MimeType: pionwebrtc.MimeTypeVP8},
		"video",
		"netsim",
	)
	if err != nil {
		return err
	}
	sender, err := pc.AddTrack(track)
	if err != nil {
		return err
	}
	go drainRTCP(sender)

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	if err := setLocalDescription(ctx, pc, offer); err != nil {
		return err
	}
	if err := sig.Send(ctx, *pc.LocalDescription()); err != nil {
		return err
	}
	answer, err := sig.Receive(ctx)
	if err != nil {
		return err
	}
	if err := pc.SetRemoteDescription(answer); err != nil {
		return err
	}

	select {
	case <-connected:
	case <-failed:
		return errors.New("webrtc: connection failed")
	case <-ctx.Done():
		return ctx.Err()
	}

	runCtx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	w := &trackWriter{track: track, cancel: cancel}
	go func() {
		select {
		case <-failed:
			cancel()
		case <-runCtx.Done():
		}
	}()
	if err := syncodec.NewDriver(gen, w).Run(runCtx); err != nil {
		return err
	}
	if w.err != nil {
		return w.err
	}
	select {
	case <-failed:
		return errors.New("webrtc: connection failed")
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return pc.Close()
}

// trackWriter writes syncodec frames as zero-filled samples to a track and
// calls cancel on the first write error.
type trackWriter struct {
	track  *pionwebrtc.TrackLocalStaticSample
	cancel context.CancelFunc
	buf    []byte
	err    error
}

func (w *trackWriter) WriteFrame(f syncodec.Frame) {
	if w.err != nil {
		return
	}
	if cap(w.buf) < f.Size {
		w.buf = make([]byte, f.Size)
	}
	if err := w.track.WriteSample(media.Sample{Data: w.buf[:f.Size], Duration: f.Duration}); err != nil {
		w.err = err
		w.cancel()
	}
}

// RunReceiver answers an offer over conn and reads RTP from incoming tracks
// until the connection closes, fails or ctx is done.
func RunReceiver(ctx context.Context, conn net.PacketConn, sig Signaler) (ReceiverStats, error) {
	var stats ReceiverStats
	pc, mux, err := newPeerConnection(conn)
	if err != nil {
		return stats, err
	}
	defer func() { _ = mux.Close() }()
	defer func() { _ = pc.Close() }()

	_, done := watchState(pc)

	var (
		mu      sync.Mutex
		closed  bool
		readers sync.WaitGroup
	)
	pc.OnTrack(func(track *pionwebrtc.TrackRemote, _ *pionwebrtc.RTPReceiver) {
		mu.Lock()
		if closed {
			mu.Unlock()
			return
		}
		readers.Add(1)
		mu.Unlock()
		defer readers.Done()
		for {
			pkt, _, err := track.ReadRTP()
			if err != nil {
				return
			}
			mu.Lock()
			stats.Packets++
			stats.Bytes += pkt.MarshalSize()
			mu.Unlock()
		}
	})

	offer, err := sig.Receive(ctx)
	if err != nil {
		return stats, err
	}
	if err := pc.SetRemoteDescription(offer); err != nil {
		return stats, err
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return stats, err
	}
	if err := setLocalDescription(ctx, pc, answer); err != nil {
		return stats, err
	}
	if err := sig.Send(ctx, *pc.LocalDescription()); err != nil {
		return stats, err
	}

	select {
	case <-done:
	case <-ctx.Done():
	}
	closeErr := pc.Close()
	mu.Lock()
	closed = true
	mu.Unlock()
	readers.Wait()

	mu.Lock()
	defer mu.Unlock()
	return stats, closeErr
}

// newPeerConnection creates a PeerConnection whose only ICE candidate is the
// host candidate of conn.
func newPeerConnection(conn net.PacketConn) (*pionwebrtc.PeerConnection, *ice.UDPMuxDefault, error) {
	m := &pionwebrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		return nil, nil, err
	}
	ir := &interceptor.Registry{}
	if err := pionwebrtc.RegisterDefaultInterceptors(m, ir); err != nil {
		return nil, nil, err
	}

	// A virtual net without router avoids interface enumeration and real sockets.
	vnetMu.Lock()
	vn, err := vnet.NewNet(&vnet.NetConfig{})
	vnetMu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	mux := ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: conn, Net: vn})

	var s pionwebrtc.SettingEngine
	s.SetNet(vn)
	s.SetICEUDPMux(mux)
	s.SetNetworkTypes([]pionwebrtc.NetworkType{pionwebrtc.NetworkTypeUDP4})
	s.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)

	api := pionwebrtc.NewAPI(
		pionwebrtc.WithMediaEngine(m),
		pionwebrtc.WithInterceptorRegistry(ir),
		pionwebrtc.WithSettingEngine(s),
	)
	pc, err := api.NewPeerConnection(pionwebrtc.Configuration{})
	if err != nil {
		_ = mux.Close()
		return nil, nil, err
	}
	return pc, mux, nil
}

// setLocalDescription sets desc and waits until ICE gathering is complete.
func setLocalDescription(ctx context.Context, pc *pionwebrtc.PeerConnection, desc pionwebrtc.SessionDescription) error {
	gathered := pionwebrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(desc); err != nil {
		return err
	}
	select {
	case <-gathered:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// watchState returns channels that are closed when pc is connected and when
// pc has failed or closed.
func watchState(pc *pionwebrtc.PeerConnection) (connected, done <-chan struct{}) {
	c := make(chan struct{})
	d := make(chan struct{})
	var connOnce, doneOnce sync.Once
	pc.OnConnectionStateChange(func(s pionwebrtc.PeerConnectionState) {
		switch s {
		case pionwebrtc.PeerConnectionStateConnected:
			connOnce.Do(func() { close(c) })
		case pionwebrtc.PeerConnectionStateFailed, pionwebrtc.PeerConnectionStateClosed:
			doneOnce.Do(func() { close(d) })
		}
	})
	return c, d
}

// drainRTCP reads RTCP from sender so that interceptors process it.
func drainRTCP(sender *pionwebrtc.RTPSender) {
	buf := make([]byte, 1500)
	for {
		if _, _, err := sender.Read(buf); err != nil {
			return
		}
	}
}
