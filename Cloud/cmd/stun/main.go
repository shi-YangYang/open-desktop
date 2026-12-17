// Dual-stack Binding-only STUN responder. No allocations, credentials or relay ports.
package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"net"
	"net/netip"
	"os"
	"time"
)

var cookie = []byte{0x21, 0x12, 0xa4, 0x42}

func response(b []byte, a *net.UDPAddr) []byte {
	if len(b) < 20 || len(b) > 512 || binary.BigEndian.Uint16(b) != 1 || !bytes.Equal(b[4:8], cookie) || int(binary.BigEndian.Uint16(b[2:])) != len(b)-20 || len(b)%4 != 0 {
		return nil
	}
	ip := a.IP.To4()
	family := byte(1)
	if ip == nil {
		ip = a.IP.To16()
		if ip == nil {
			return nil
		}
		family = 2
	}
	out := make([]byte, 28+len(ip))
	copy(out, b[:20])
	binary.BigEndian.PutUint16(out, 0x0101)
	binary.BigEndian.PutUint16(out[2:], uint16(len(out)-20))
	binary.BigEndian.PutUint16(out[20:], 0x20)
	binary.BigEndian.PutUint16(out[22:], uint16(len(ip)+4))
	out[25] = family
	binary.BigEndian.PutUint16(out[26:], uint16(a.Port)^0x2112)
	// IPv6 uses the cookie followed by the 96-bit transaction ID.
	for i := range ip {
		out[28+i] = ip[i] ^ b[4+i]
	}
	return out
}
func main() {
	addr := os.Getenv("SPARK_SHARKODE_STUN_ADDR")
	if addr == "" {
		addr = ":443"
	}
	v4, err := net.ListenPacket("udp4", addr)
	if err != nil {
		log.Fatal(err)
	}
	// Preserve the existing IPv4 listener if IPv6 is unavailable.
	addr6 := os.Getenv("SPARK_SHARKODE_STUN_ADDR6")
	if addr6 == "" && addr == ":443" {
		addr6 = "[::]:443"
	}
	if addr6 != "" {
		v6, err := net.ListenPacket("udp6", addr6)
		if err != nil {
			log.Printf("IPv6 STUN unavailable: %v", err)
		} else {
			go serve(v6.(*net.UDPConn))
		}
	}
	serve(v4.(*net.UDPConn))
}

func quotaKey(ip netip.Addr) netip.Addr {
	ip = ip.Unmap()
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	return ip
}

func serve(c *net.UDPConn) {
	b := make([]byte, 513)
	start := time.Now()
	counts := map[netip.Addr]int{}
	total := 0
	for {
		n, ip, e := c.ReadFromUDP(b)
		if e != nil {
			log.Fatal(e)
		}
		if time.Since(start) >= time.Second {
			counts = map[netip.Addr]int{}
			total = 0
			start = time.Now()
		}
		if total >= 2048 {
			continue
		}
		r := response(b[:n], ip)
		if r == nil {
			continue
		}
		key := quotaKey(ip.AddrPort().Addr())
		if counts[key] >= 40 {
			continue
		}
		counts[key]++
		total++
		_, _ = c.WriteToUDP(r, ip)
	}
}
