package importer

import (
	"net"
	"testing"
)

// An IPv4 address of this server or its link, inside an IPv6 one, is refused like the plain one; a NAS at
// home and the internet are not.
func TestOnlyHereLooksInsideIPv6(t *testing.T) {
	refused := []string{
		"127.0.0.1", "::1", "0.0.0.0", "::", "169.254.169.254", "fe80::1", "ff02::1", "224.0.0.1",
		"::ffff:127.0.0.1", "::ffff:169.254.169.254",
		"64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe", "64:ff9b:1::a9fe:a9fe",
		"2002:7f00:1::", "2002:a9fe:a9fe::1",
		"2001:0:4136:e378:8000:63bf:80ff:fffe", // Teredo, client 127.0.0.1 (obfuscated)
		"2001:0:a9fe:a9fe::1",                  // Teredo, server 169.254.169.254
		"::7f00:1",                             // IPv4-compatible 127.0.0.1
		"0.0.0.1", "0.1.2.3", "::ffff:0.0.0.1", // "this network": Linux goes to itself
		"fd00:ec2::254", // Amazon's metadata over IPv6
	}
	allowed := []string{
		"192.168.1.20", "10.0.0.5", "100.64.1.2", "8.8.8.8", "2606:4700::1111", "fd00::5",
		"64:ff9b::c0a8:114", "2002:c0a8:114::", "2001:0:4136:e378:8000:63bf:3f57:fefe",
	}
	for _, s := range refused {
		if !onlyHere(net.ParseIP(s)) {
			t.Errorf("%s was let through", s)
		}
	}
	for _, s := range allowed {
		if onlyHere(net.ParseIP(s)) {
			t.Errorf("%s was refused", s)
		}
	}
}
