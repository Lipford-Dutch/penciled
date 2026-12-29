// Package netguard checks outbound socket peer addresses against SSRF
// targets (loopback, private, link-local, metadata, CGNAT, NAT64, Teredo, and other
// non-public ranges).
package netguard

import (
	"net/netip"
	"syscall"
)

var (
	awsIMDSv6       = netip.MustParseAddr("fd00:ec2::254")
	alibabaIMDSv4   = netip.MustParseAddr("100.100.100.200")
	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	blockedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("168.63.129.16/32"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("2001::/32"), // Teredo: carries an IPv4 address, like 6to4
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("fec0::/10"), // site-local, the old private range
		netip.MustParsePrefix("::/96"),
	}
)

// Allowed reports whether ip is permitted as an outbound destination.
// When allowLocal is true, loopback, RFC 1918 / ULA private ranges, and CGNAT
// (100.64.0.0/10, e.g. Tailscale) are permitted except cloud metadata IPs
// (fd00:ec2::254, 100.100.100.200, 168.63.129.16), while link-local,
// multicast, unspecified, NAT64, and other non-public ranges stay blocked.
func Allowed(ip netip.Addr, allowLocal bool) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap().WithZone("")
	if ip.IsPrivate() || ip.IsLoopback() || cgnatPrefix.Contains(ip) {
		return allowLocal && ip != awsIMDSv6 && ip != alibabaIMDSv4
	}
	if !ip.IsGlobalUnicast() {
		return false
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Control returns a net.Dialer Control function that rejects any socket peer
// whose IP fails Allowed(ip, allowLocal), returning blockedErr.
func Control(allowLocal bool, blockedErr error) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		peer, err := netip.ParseAddrPort(address)
		if err != nil || !Allowed(peer.Addr(), allowLocal) {
			return blockedErr
		}
		return nil
	}
}
