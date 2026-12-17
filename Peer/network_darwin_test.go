package peer

import (
	"net"
	"testing"

	"github.com/pion/transport/v5/stdnet"
	"golang.org/x/sys/unix"
)

func TestScreenSharingServiceClass(t *testing.T) {
	base, err := stdnet.NewNet()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := (screenSharingNet{base}).ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	raw, err := conn.(*net.UDPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var class int
	var readErr error
	if err := raw.Control(func(fd uintptr) {
		class, readErr = unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_NET_SERVICE_TYPE)
	}); err != nil {
		t.Fatal(err)
	}
	if readErr != nil || class != screenSharingClass {
		t.Fatalf("service class %d: %v", class, readErr)
	}
}
