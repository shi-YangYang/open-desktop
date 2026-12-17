package peer

import (
	"net"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"

	"golang.org/x/sys/unix"
)

// Darwin's NET_SERVICE_TYPE_RV is the service class for interactive screen sharing.
const screenSharingClass = 5

type screenSharingNet struct{ *stdnet.Net }

func screenNetwork(base *stdnet.Net) transport.Net { return screenSharingNet{base} }

func markScreenSocket(conn any) {
	udp, ok := conn.(*net.UDPConn)
	if !ok || udp == nil {
		return
	}
	raw, err := udp.SyscallConn()
	if err != nil {
		return
	}
	// Best effort: a network that ignores the service class can still carry video.
	_ = raw.Control(func(fd uintptr) {
		_ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_NET_SERVICE_TYPE, screenSharingClass)
	})
}

func (n screenSharingNet) ListenUDP(network string, addr *net.UDPAddr) (transport.UDPConn, error) {
	conn, err := n.Net.ListenUDP(network, addr)
	markScreenSocket(conn)
	return conn, err
}

func (n screenSharingNet) DialUDP(network string, local, remote *net.UDPAddr) (transport.UDPConn, error) {
	conn, err := n.Net.DialUDP(network, local, remote)
	markScreenSocket(conn)
	return conn, err
}

func (n screenSharingNet) ListenPacket(network, addr string) (net.PacketConn, error) {
	conn, err := n.Net.ListenPacket(network, addr)
	markScreenSocket(conn)
	return conn, err
}
