package core

import (
	"net"
	"strings"
	"time"
)

// anywhere in the name: how VPN programs call their adapters on Windows
var skipWords = []string{"vpn", "nordlynx", "wintun", "wireguard", "zerotier", "hamachi", "tap-", "tunnel"}

var skipIfaces = []string{"utun", "tun", "tap", "wg", "ppp", "ipsec", "tailscale", "zt", "docker", "veth", "vethernet", "br-", "vmnet", "vboxnet", "llw", "awdl"}

// localNets lists the IPv4 networks this computer is directly attached to.
// VPN tunnels and virtual adapters are left out on purpose.
func (e *Engine) localNets() []*net.IPNet {
	e.netMu.Lock()
	defer e.netMu.Unlock()
	if time.Since(e.netAt) > 1500*time.Millisecond { // asked for every packet, so remember it briefly
		e.nets, e.netAt = e.scanNets(), time.Now()
	}
	return e.nets
}

func (e *Engine) scanNets() []*net.IPNet {
	if e.phone != nil {
		return phoneNets(e.phone.Networks())
	}
	var out []*net.IPNet
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
next:
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if i.Flags&net.FlagLoopback != 0 && !e.testLoopback {
			continue
		}
		low := strings.ToLower(i.Name)
		for _, p := range skipIfaces {
			if strings.HasPrefix(low, p) {
				continue next
			}
		}
		for _, w := range skipWords {
			if strings.Contains(low, w) {
				continue next
			}
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := n.IP.To4()
			if ip == nil {
				continue
			}
			ones, bits := n.Mask.Size()
			if bits == 128 {
				ones -= 96
			}
			if ones > 30 || ones < 8 {
				continue
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(ones, 32)})
		}
	}
	return out
}

// onLAN is the "same Wi-Fi only" rule: the address must sit inside a network this
// computer is plugged into right now. Anything that came through a router fails.
func onLAN(ip net.IP, nets []*net.IPNet) bool {
	ip = ip.To4()
	if ip == nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) && !ip.Equal(broadcastOf(n)) {
			return true
		}
	}
	return false
}

func broadcastOf(n *net.IPNet) net.IP {
	b := make(net.IP, 4)
	for i := range b {
		b[i] = n.IP[i] | ^n.Mask[i]
	}
	return b
}

// sweep lists every host of a small network, for routers that drop broadcasts.
func sweep(n *net.IPNet) []net.IP {
	ones, _ := n.Mask.Size()
	if ones < 22 {
		return nil
	}
	base := n.IP.Mask(n.Mask).To4()
	v := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	count := uint32(1) << (32 - ones)
	var out []net.IP
	for k := uint32(1); k < count-1; k++ {
		a := v + k
		ip := net.IPv4(byte(a>>24), byte(a>>16), byte(a>>8), byte(a)).To4()
		if !ip.Equal(n.IP) {
			out = append(out, ip)
		}
	}
	return out
}
