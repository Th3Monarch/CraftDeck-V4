package safenet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// IsForbiddenIP reports whether ip is nil, loopback, private, link-local, multicast, or unspecified.
func IsForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// Block CGNAT 100.64.0.0/10 and IPv6 benchmarking/documentation if needed? Keep standard checks + unique local already in IsPrivate.
	return false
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
	if ip := net.ParseIP(host); ip != nil && IsForbiddenIP(ip) {
		return nil, fmt.Errorf("dirección IP privada o de red local no permitida: %s", host)
	}
	if len(allowedHosts) > 0 && !HostMatchesAllowlist(host, allowedHosts) {
		return nil, fmt.Errorf("host no autorizado para esta operación: %s", host)
	}
	return u, nil
}

// NewSafeTransport constructs an HTTP transport that resolves DNS up front and refuses connections
// to loopback, private, link-local, multicast, or unspecified IP addresses.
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
			if ip := net.ParseIP(host); ip != nil {
				if IsForbiddenIP(ip) {
					return nil, fmt.Errorf("conexión bloqueada a IP no pública: %s", ip.String())
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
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
