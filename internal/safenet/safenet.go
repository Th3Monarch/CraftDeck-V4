package safenet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var forbiddenPrefixes = mustParsePrefixes([]string{
	// IPv4 special-purpose, private, loopback, link-local, CGNAT (RFC 6598), multicast, reserved.
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
	// IPv6 special-purpose, unspecified, loopback, NAT64, IPv4-translated, 6to4, Teredo, docs, ULA, link-local, site-local, multicast.
	"::/128",
	"::1/128",
	"::ffff:0:0:0/96",
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	"100::/64",
	"2001::/32",
	"2001:2::/48",
	"2001:db8::/32",
	"2002::/16",
	"fc00::/7",
	"fe80::/10",
	"fec0::/10",
	"ff00::/8",
})

func mustParsePrefixes(raw []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func isForbiddenAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.WithZone("").Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, p := range forbiddenPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsForbiddenIP reports whether ip is nil, loopback, private, link-local, CGNAT (100.64.0.0/10),
// multicast, unspecified, documentation, NAT64, or any other non-public/reserved range.
func IsForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	return isForbiddenAddr(addr)
}

func parseIPLiteral(host string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr, true
}

// HostMatchesAllowlist checks if host matches any entry in allowed (exact match or ".suffix" subdomain match).
func HostMatchesAllowlist(host string, allowed []string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	for _, entry := range allowed {
		e := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(entry), "."))
		if e == "" {
			continue
		}
		if strings.HasPrefix(e, ".") {
			if strings.HasSuffix(h, e) && len(h) > len(e) {
				return true
			}
		} else if h == e {
			return true
		}
	}
	return false
}

// ValidateHTTPSURL ensures rawURL uses HTTPS without userinfo, points to a non-local public host,
// and matches allowedHosts when provided.
func ValidateHTTPSURL(rawURL string, allowedHosts []string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("URL vacía")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("URL inválida: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("solo se permiten URLs HTTPS seguras (recibido %q)", u.Scheme)
	}
	if u.User != nil {
		return nil, errors.New("la URL no puede incluir credenciales embebidas")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, errors.New("la URL no incluye un host válido")
	}
	lowHost := strings.ToLower(strings.TrimSuffix(host, "."))
	if lowHost == "localhost" || strings.HasSuffix(lowHost, ".localhost") {
		return nil, fmt.Errorf("host local no permitido: %s", host)
	}
	if addr, ok := parseIPLiteral(host); ok && isForbiddenAddr(addr) {
		return nil, fmt.Errorf("dirección IP privada o de red local no permitida: %s", host)
	}
	if len(allowedHosts) > 0 && !HostMatchesAllowlist(host, allowedHosts) {
		return nil, fmt.Errorf("host no autorizado para esta operación: %s", host)
	}
	return u, nil
}

// NewSafeTransport constructs an HTTP transport that resolves DNS up front and refuses connections
// to loopback, private, link-local, CGNAT, multicast, unspecified, or reserved IP addresses.
func NewSafeTransport(responseHeaderTimeout time.Duration) *http.Transport {
	if responseHeaderTimeout <= 0 {
		responseHeaderTimeout = 30 * time.Second
	}
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		ResponseHeaderTimeout: responseHeaderTimeout,
		IdleConnTimeout:       60 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("dirección de destino inválida: %w", err)
			}
			lowHost := strings.ToLower(strings.TrimSuffix(host, "."))
			if lowHost == "localhost" || strings.HasSuffix(lowHost, ".localhost") {
				return nil, fmt.Errorf("conexión bloqueada a host local: %s", host)
			}
			if parsed, ok := parseIPLiteral(host); ok {
				if isForbiddenAddr(parsed) {
					return nil, fmt.Errorf("conexión bloqueada a IP no pública: %s", parsed.String())
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(parsed.Unmap().String(), port))
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ipAddr := range ips {
				if IsForbiddenIP(ipAddr.IP) {
					continue
				}
				dialCtx := ctx
				var cancel context.CancelFunc
				if len(ips) > 1 {
					dialCtx, cancel = context.WithTimeout(ctx, 6*time.Second)
				}
				conn, derr := dialer.DialContext(dialCtx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if cancel != nil {
					cancel()
				}
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("ninguna IP pública válida para %s", host)
		},
	}
}

// CheckRedirect returns an http.Client CheckRedirect hook enforcing HTTPS, non-local targets,
// and optional host allowlist across at most 10 redirects.
func CheckRedirect(allowedHosts []string) func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("demasiadas redirecciones HTTP")
		}
		if _, err := ValidateHTTPSURL(req.URL.String(), allowedHosts); err != nil {
			return fmt.Errorf("redirección bloqueada: %w", err)
		}
		return nil
	}
}
