package api

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// ParseProxies reads a list of addresses and networks, such as "172.18.0.1, 10.0.0.0/8".
func ParseProxies(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, one := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		if a, err := netip.ParseAddr(one); err == nil {
			a = a.Unmap()
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(one)
		if err != nil {
			return nil, fmt.Errorf("%q is not an address or a network", one)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// TrustProxies names the reverse proxies whose X-Forwarded-For header is believed. Call it before serving.
func (s *Server) TrustProxies(proxies []netip.Prefix) { s.proxies = proxies }

// clientIP returns the address that a request came from. Anybody can send X-Forwarded-For, so it
// is read from its end, where the trusted proxies wrote, up to the first address that isn't one of them.
func (s *Server) clientIP(r *http.Request) string {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip := from.Addr().Unmap()
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, hop := range slices.Backward(hops) {
		if !slices.ContainsFunc(s.proxies, func(p netip.Prefix) bool { return p.Contains(ip.WithZone("")) }) {
			break
		}
		next, err := netip.ParseAddr(strings.TrimSpace(hop))
		if err != nil {
			break
		}
		ip = next.Unmap()
	}
	return ip.String()
}
