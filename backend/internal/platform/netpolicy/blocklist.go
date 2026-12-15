package netpolicy

import "net"

// blockedIP reports whether ip is denied by the connection/registration blocklist.
func blockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsPrivate() {
		return true
	}

	if v4 := ip.To4(); v4 != nil {
		return blockedIPv4(v4)
	}

	ip16 := ip.To16()
	if ip16 == nil {
		return true
	}

	// IPv6 documentation 2001:db8::/32
	if ip16[0] == 0x20 && ip16[1] == 0x01 && ip16[2] == 0x0d && ip16[3] == 0xb8 {
		return true
	}

	// Apply IPv4 blocklist to embedded addresses (NAT64, 6to4, etc.).
	if v4 := embeddedIPv4(ip16); v4 != nil {
		return blockedIPv4(v4)
	}

	return false
}

func blockedIPv4(v4 net.IP) bool {
	v4 = v4.To4()
	if v4 == nil {
		return true
	}
	if v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsMulticast() ||
		v4.IsUnspecified() || v4.IsPrivate() {
		return true
	}
	// CGNAT 100.64.0.0/10
	if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}
	// 0.0.0.0/8
	if v4[0] == 0 {
		return true
	}
	// Documentation 192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24
	if (v4[0] == 192 && v4[1] == 0 && v4[2] == 2) ||
		(v4[0] == 198 && v4[1] == 51 && v4[2] == 100) ||
		(v4[0] == 203 && v4[1] == 0 && v4[2] == 113) {
		return true
	}
	return false
}

// embeddedIPv4 extracts an IPv4 address embedded in common IPv6 transition forms.
// It does not perform DNS or network I/O.
func embeddedIPv4(ip net.IP) net.IP {
	ip = ip.To16()
	if ip == nil {
		return nil
	}

	// Well-known NAT64 prefix 64:ff9b::/96 → last 32 bits are IPv4.
	if ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b {
		zero := true
		for i := 4; i < 12; i++ {
			if ip[i] != 0 {
				zero = false
				break
			}
		}
		if zero {
			return net.IPv4(ip[12], ip[13], ip[14], ip[15])
		}
	}

	// 6to4 2002:V4ADDR::/48 → bytes 2..5 are IPv4.
	if ip[0] == 0x20 && ip[1] == 0x02 {
		return net.IPv4(ip[2], ip[3], ip[4], ip[5])
	}

	// Teredo 2001:0000::/32 — client IPv4 is the complement of the last 32 bits.
	if ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x00 && ip[3] == 0x00 {
		return net.IPv4(^ip[12], ^ip[13], ^ip[14], ^ip[15])
	}

	return nil
}
