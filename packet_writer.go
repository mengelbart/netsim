package netsim

import "net"

type packet struct {
	payload []byte
	info    PacketInfo
}

type PacketInfo struct {
	Src net.Addr
	Dst net.Addr
	ECN ECN
}

// PacketWriter writes packets. WritePacket takes ownership of the buffer
// passed to it: the caller must not modify or reuse it afterwards.
type PacketWriter interface {
	WritePacket([]byte, PacketInfo) (int, error)
}

type PacketWriterFunc func([]byte, PacketInfo) (int, error)

func (f PacketWriterFunc) WritePacket(b []byte, a PacketInfo) (int, error) {
	return f(b, a)
}
