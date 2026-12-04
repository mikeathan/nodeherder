package utils

import (
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"strings"
)

// IsLocalRequest reports whether the client can use the existing local sign-in
// flow. Forwarded requests require an explicitly trusted immediate proxy; a
// proxy's own private address never substitutes for a missing client address.
func IsLocalRequest(r *http.Request) bool {
	client, ok := ResolveClientIP(r)
	return ok && isLocalIP(client)
}

// ResolveClientIP returns the originating client address of r using the same trust
// rules as local sign-in (ADR-024): forwarding headers are honoured only when the socket
// peer is listed in TRUSTED_PROXY_CIDRS. ok is false when the address cannot be
// established safely: an invalid peer or trust configuration, forwarding headers from an
// untrusted peer, or a trusted proxy that omitted or malformed the client address. Callers
// must treat ok=false as "not local", never fall back to the proxy address.
func ResolveClientIP(r *http.Request) (netip.Addr, bool) {
	peer, ok := requestIP(r.RemoteAddr)
	if !ok {
		return netip.Addr{}, false
	}
	trusted, ok := trustedProxyPrefixes(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if !ok {
		return netip.Addr{}, false
	}
	if !containsIP(trusted, peer) {
		// Fail closed for unconfigured private proxies too: merely ignoring
		// headers would mistake their private peer address for a local client.
		if len(r.Header.Values("X-Real-IP")) > 0 || len(r.Header.Values("X-Forwarded-For")) > 0 || len(r.Header.Values("Forwarded")) > 0 {
			return netip.Addr{}, false
		}
		return peer, true
	}

	if realIP := r.Header.Values("X-Real-IP"); len(realIP) > 0 {
		if len(realIP) != 1 {
			return netip.Addr{}, false
		}
		return requestIP(realIP[0])
	}

	chain := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	if len(chain) == 0 || len(chain) > 4096 {
		return netip.Addr{}, false
	}
	hops := strings.Split(chain, ",")
	if len(hops) > 32 {
		return netip.Addr{}, false
	}
	addresses := make([]netip.Addr, len(hops))
	for i, hop := range hops {
		addresses[i], ok = requestIP(hop)
		if !ok {
			return netip.Addr{}, false
		}
	}
	// A caller can prepend arbitrary values. Only skip proxies we explicitly
	// trust, walking from the socket peer toward the original client.
	for i := len(addresses) - 1; i >= 0; i-- {
		if i == 0 || !containsIP(trusted, addresses[i]) {
			return addresses[i], true
		}
	}
	return netip.Addr{}, false
}

// ClientKey returns a stable per-client key for rate limiting: the resolved client
// address when it can be established, otherwise the socket peer, otherwise "unknown".
// It must never be used for trust decisions; use ResolveClientIP for those.
func ClientKey(r *http.Request) string {
	if client, ok := ResolveClientIP(r); ok {
		return client.String()
	}
	if peer, ok := requestIP(r.RemoteAddr); ok {
		return peer.String()
	}
	return "unknown"
}

// IsLocalAddr reports whether ip is loopback, RFC 1918/ULA private, or IPv6 link-local.
func IsLocalAddr(ip netip.Addr) bool {
	return isLocalIP(ip)
}

// ParsePrefixList parses a comma-separated list of CIDR prefixes or single addresses.
// An empty or blank list returns no prefixes and no error; any invalid or empty entry
// returns an error so callers can fail closed and report the configuration problem.
func ParsePrefixList(raw string) ([]netip.Prefix, error) {
	prefixes, ok := trustedProxyPrefixes(raw)
	if !ok {
		return nil, fmt.Errorf("invalid address list %q", raw)
	}
	return prefixes, nil
}

// PrefixesContain reports whether ip lies inside any of prefixes.
func PrefixesContain(prefixes []netip.Prefix, ip netip.Addr) bool {
	return containsIP(prefixes, ip.Unmap())
}

// NetworkConfigWarnings lists environment address lists that do not parse. Each listed
// variable fails closed at request time, so a typo would otherwise silently deny access.
// MCP_ALLOWED_CIDRS is reported by the access policy itself (an invalid list adds no ranges).
func NetworkConfigWarnings() []string {
	var warnings []string
	for _, name := range []string{"TRUSTED_PROXY_CIDRS", "LOCAL_SIGNIN_CIDRS"} {
		if _, err := ParsePrefixList(os.Getenv(name)); err != nil {
			warnings = append(warnings, fmt.Sprintf("%s is invalid and is treated as denying every client: %v", name, err))
		}
	}
	return warnings
}

func requestIP(raw string) (netip.Addr, bool) {
	raw = strings.TrimSpace(raw)
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		endpoint, endpointErr := netip.ParseAddrPort(raw)
		if endpointErr != nil {
			return netip.Addr{}, false
		}
		ip = endpoint.Addr()
	}
	if ip.Zone() != "" {
		return netip.Addr{}, false
	}
	return ip.Unmap(), true
}

func trustedProxyPrefixes(raw string) ([]netip.Prefix, bool) {
	if strings.TrimSpace(raw) == "" {
		return nil, true
	}
	entries := strings.Split(raw, ",")
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			ip, parseErr := netip.ParseAddr(entry)
			if parseErr != nil || ip.Zone() != "" {
				return nil, false
			}
			ip = ip.Unmap()
			prefix = netip.PrefixFrom(ip, ip.BitLen())
		}
		if prefix.Addr().Is4In6() {
			if prefix.Bits() < 96 {
				return nil, false
			}
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, true
}

func containsIP(prefixes []netip.Prefix, ip netip.Addr) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func isLocalIP(ip netip.Addr) bool {
	return ip.IsLoopback() || ip.IsPrivate() || (ip.Is6() && ip.IsLinkLocalUnicast())
}
