// Package nearby tells the addresses of a home network, and of Tailscale, from those of the internet. The same address of the first
// kind is on every network, so whoever answers there has to prove that it is the server, and the server proves it to nobody
// else (ADR 0026).
package nearby

import (
	"net"
	"net/netip"
	"slices"
	"strings"
)

// tailscales are the addresses Tailscale gives out, which it shares with the networks of telephone companies.
var tailscales = netip.MustParsePrefix("100.64.0.0/10")

// Is says whether an address is of a home network, of Tailscale, or in one of own, the networks this computer is in itself.
func Is(a netip.Addr, own []netip.Prefix) bool {
	a = a.Unmap().WithZone("")
	if a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || tailscales.Contains(a) {
		return true
	}
	return slices.ContainsFunc(own, func(p netip.Prefix) bool { return p.Contains(a) })
}

// Parse is the address in what a header or a connection says of one, with or without a port.
func Parse(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddrPort(s); err == nil {
		return a.Addr().Unmap(), true
	}
	a, err := netip.ParseAddr(strings.Trim(s, "[]"))
	return a.Unmap(), err == nil
}

// Own are the networks of this computer's addresses. With IPv6 the devices at home have addresses of the internet, all in the
// block the provider gave: a /56, whatever part of it this computer is in.
func Own() []netip.Prefix {
	out := []netip.Prefix{}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		bits, _ := n.Mask.Size()
		if ip = ip.Unmap(); ip.Is6() {
			bits = min(bits, 56)
		}
		if p, err := ip.WithZone("").Prefix(bits); err == nil && bits > 0 {
			out = append(out, p)
		}
	}
	return out
}

// Host says whether a name or an address, without a port, can only be inside a home network or Tailscale's: as isHomeAddress and
// isTailscaleAddress in the app.
func Host(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if a, err := netip.ParseAddr(host); err == nil {
		return Is(a, nil)
	}
	if host == "" {
		return false
	}
	if !strings.Contains(host, ".") {
		return true // "nas" is a name only a home network knows
	}
	return slices.ContainsFunc([]string{".local", ".lan", ".home.arpa", ".ts.net"}, func(end string) bool { return strings.HasSuffix(host, end) })
}
