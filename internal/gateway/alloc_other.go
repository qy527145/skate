//go:build !linux

package gateway

import "net/netip"

// collectOccupied is only meaningful on Linux (gateway mode is Linux-only);
// other platforms still get interface and explicit exclusions for tests.
func collectOccupied(excluded []string) []netip.Prefix {
	out := append([]netip.Prefix{}, parseExcluded(excluded)...)
	out = append(out, interfacePrefixes()...)
	return out
}
