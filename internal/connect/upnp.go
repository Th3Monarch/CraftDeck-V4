// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const (
	maxRouterXMLBytes = 256 * 1024
	soapEnvelopeNS    = "http://schemas.xmlsoap.org/soap/envelope/"
	ssdpMulticastAddr = "239.255.255.250:1900"
)

var igdServiceTypes = []string{
	"urn:schemas-upnp-org:service:WANIPConnection:2",
	"urn:schemas-upnp-org:service:WANIPConnection:1",
	"urn:schemas-upnp-org:service:WANPPPConnection:1",
}

// MappingRecord mirrors the subset of UPnP GetSpecificPortMappingEntry we verify.
type MappingRecord struct {
	InternalClient string
	InternalPort   int
	Description    string
	LeaseDuration  int
	Enabled        bool
}

// PortMapper abstracts UPnP IGD, PCP, NAT-PMP, or test doubles for safe session management.
type PortMapper interface {
	LocalIP() string
	ProtoName() string
	GetExternalIP(ctx context.Context) (string, error)
	GetMapping(ctx context.Context, port int, proto string) (*MappingRecord, error)
	AddMapping(ctx context.Context, port int, proto, label string, leaseSec int) error
	DeleteMapping(ctx context.Context, port int, proto string) error
}

// ValidateRouterURL enforces HTTP-only URLs targeting the exact local router gateway IP with no userinfo/fragment/control chars.
func ValidateRouterURL(rawURL, gateway string) (*url.URL, error) {
	if rawURL == "" {
		return nil, errors.New("URL de router vacía")
	}
	for i := 0; i < len(rawURL); i++ {
		if rawURL[i] < 33 || rawURL[i] > 126 {
			return nil, errors.New("se rechazó una URL del router con caracteres no imprimibles")
		}
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("URL del router inválida")
	}
	if u.Scheme != "http" {
		return nil, errors.New("se rechazó un esquema no HTTP en la URL del router")
	}
	if u.User != nil || u.Fragment != "" {
		return nil, errors.New("se rechazó una URL del router con credenciales o fragmento")
	}
	if u.Hostname() != gateway {
		return nil, fmt.Errorf("se rechazó una URL que no apunta al router local (%s)", gateway)
	}
	if p := u.Port(); p != "" {
		n, perr := strconv.Atoi(p)
		if perr != nil || n <= 0 || n > 65535 {
			return nil, errors.New("puerto inválido en la URL del router")
		}
	}
	return u, nil
}

// ParseRouterXML validates router XML against size caps and DTD/entity injection (XXE).
func ParseRouterXML(data []byte) error {
	if len(data) > maxRouterXMLBytes {
		return errors.New("XML del router demasiado grande")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return errors.New("XML del router contiene bytes NUL")
	}
	upper := bytes.ToUpper(data)
	if bytes.Contains(upper, []byte("<!DOCTYPE")) || bytes.Contains(upper, []byte("<!ENTITY")) {
		return errors.New("XML del router no admitido (DOCTYPE/ENTITY bloqueado)")
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("XML del router inválido: %w", err)
		}
	}
}

func localName(name string) string {
	if idx := strings.LastIndex(name, ":"); idx >= 0 {
		return name[idx+1:]
	}
	return name
}

// IGDClient is a hardened minimal UPnP IGD SOAP client pinned to one gateway IP.
type IGDClient struct {
	gateway    string
	localIP    string
	controlURL string
	service    string
	httpClient *http.Client
}

// ServiceType returns the negotiated WANIPConnection / WANPPPConnection URN.
func (c *IGDClient) ServiceType() string { return c.service }
func (c *IGDClient) LocalIP() string     { return c.localIP }
func (c *IGDClient) ProtoName() string   { return "upnp" }

func newPinnedRouterHTTPClient(localIP string) *http.Client {
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	if ip := net.ParseIP(localIP); ip != nil && ip.To4() != nil {
		dialer.LocalAddr = &net.TCPAddr{IP: ip}
	}
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext:       dialer.DialContext,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("redirecciones HTTP del router bloqueadas por seguridad")
		},
	}
}

// DiscoverIGD sends SSDP M-SEARCH strictly filtering responses from gateway.
func DiscoverIGD(ctx context.Context, gateway string) (*IGDClient, error) {
	if !IsPrivateIPv4(gateway) {
		return nil, errors.New("solo se admite la puerta de enlace IPv4 privada de tu propia LAN")
	}
	localIP := LocalIPv4ForGateway(gateway)
	if !IsPrivateIPv4(localIP) || localIP == gateway {
		return nil, errors.New("interfaz local no admitida para UPnP")
	}

	laddr := &net.UDPAddr{IP: net.ParseIP(localIP), Port: 0}
	conn, err := net.ListenUDP("udp4", laddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	mcastAddr, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		return nil, err
	}

	targets := append([]string{"urn:schemas-upnp-org:device:InternetGatewayDevice:1"}, igdServiceTypes...)
	for _, st := range targets {
		msg := "M-SEARCH * HTTP/1.1\r\n" +
			"HOST: 239.255.255.250:1900\r\n" +
			"MAN: \"ssdp:discover\"\r\n" +
			"MX: 2\r\n" +
			"ST: " + st + "\r\n\r\n"
		_, _ = conn.WriteToUDP([]byte(msg), mcastAddr)
	}

	deadline := time.Now().Add(3500 * time.Millisecond)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}

	httpCli := newPinnedRouterHTTPClient(localIP)
	buf := make([]byte, 8192)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_ = conn.SetReadDeadline(deadline)
		n, addr, rerr := conn.ReadFromUDP(buf)
		if rerr != nil {
			break
		}
		if addr == nil || addr.IP == nil || addr.IP.String() != gateway {
			continue // Strictly ignore every responder that is not the gateway.
		}
		text := string(buf[:n])
		lines := strings.Split(text, "\n")
		if len(lines) == 0 || !strings.Contains(lines[0], " 200 ") {
			continue
		}
		loc := ""
		for _, line := range lines[1:] {
			key, val, ok := strings.Cut(line, ":")
			if ok && strings.EqualFold(strings.TrimSpace(key), "location") {
				loc = strings.TrimSpace(val)
				break
			}
		}
		if loc == "" {
			continue
		}
		if _, err := ValidateRouterURL(loc, gateway); err != nil {
			continue
		}
		descBytes, ferr := fetchRouterXML(ctx, httpCli, loc, gateway, nil, "")
		if ferr != nil {
			continue
		}
		client, perr := IGDFromDescription(descBytes, loc, gateway, localIP, httpCli)
		if perr == nil {
			return client, nil
		}
	}
	return nil, errors.New("sin respuesta UPnP IGD en el router (esto no demuestra CGNAT)")
}

// IGDFromDescription parses a validated router device description XML and pins controlURL to gateway.
func IGDFromDescription(descXML []byte, descURL, gateway, localIP string, httpCli *http.Client) (*IGDClient, error) {
	if err := ParseRouterXML(descXML); err != nil {
		return nil, err
	}
	if _, err := ValidateRouterURL(descURL, gateway); err != nil {
		return nil, err
	}

	type parsedSvc struct {
		serviceType string
		controlURL  string
	}
	var urlBase string
	var services []parsedSvc
	var curSvc *parsedSvc
	var curElem string

	dec := xml.NewDecoder(bytes.NewReader(descXML))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			curElem = name
			if name == "service" {
				curSvc = &parsedSvc{}
			}
		case xml.EndElement:
			if t.Name.Local == "service" && curSvc != nil {
				services = append(services, *curSvc)
				curSvc = nil
			}
			curElem = ""
		case xml.CharData:
			val := strings.TrimSpace(string(t))
			if val == "" {
				continue
			}
			if curElem == "URLBase" && urlBase == "" {
				urlBase = val
			} else if curSvc != nil {
				if curElem == "serviceType" {
					curSvc.serviceType = val
				} else if curElem == "controlURL" {
					curSvc.controlURL = val
				}
			}
		}
	}

	baseStr := urlBase
	if baseStr == "" {
		baseStr = descURL
	}
	baseParsed, err := ValidateRouterURL(baseStr, gateway)
	if err != nil {
		return nil, err
	}

	if httpCli == nil {
		httpCli = newPinnedRouterHTTPClient(localIP)
	}

	for _, want := range igdServiceTypes {
		for _, svc := range services {
			if svc.serviceType != want || svc.controlURL == "" {
				continue
			}
			rel, rerr := url.Parse(svc.controlURL)
			if rerr != nil {
				continue
			}
			resolved := baseParsed.ResolveReference(rel).String()
			if _, verr := ValidateRouterURL(resolved, gateway); verr != nil {
				return nil, verr
			}
			return &IGDClient{
				gateway:    gateway,
				localIP:    localIP,
				controlURL: resolved,
				service:    want,
				httpClient: httpCli,
			}, nil
		}
	}
	return nil, errors.New("el router no anuncia WANIPConnection ni WANPPPConnection compatibles")
}

func fetchRouterXML(ctx context.Context, cli *http.Client, rawURL, gateway string, body []byte, soapAction string) ([]byte, error) {
	if _, err := ValidateRouterURL(rawURL, gateway); err != nil {
		return nil, err
	}
	method := http.MethodGet
	var reader io.Reader
	if body != nil {
		method = http.MethodPost
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Connection", "close")
	if soapAction != "" {
		req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
		req.Header.Set("SOAPAction", `"`+soapAction+`"`)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && !(body != nil && resp.StatusCode == http.StatusInternalServerError) {
		return nil, fmt.Errorf("respuesta HTTP del router: %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRouterXMLBytes+1))
	if err != nil {
		return nil, err
	}
	if err := ParseRouterXML(data); err != nil {
		return nil, err
	}
	return data, nil
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (c *IGDClient) soapCall(ctx context.Context, action string, args [][2]string) (map[string]string, error) {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>`)
	sb.WriteString(`<s:Envelope xmlns:s="` + soapEnvelopeNS + `" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	sb.WriteString(`<s:Body><u:` + action + ` xmlns:u="` + c.service + `">`)
	for _, kv := range args {
		sb.WriteString(`<New` + kv[0] + `>` + xmlEscape(kv[1]) + `</New` + kv[0] + `>`)
	}
	sb.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)

	respBytes, err := fetchRouterXML(ctx, c.httpClient, c.controlURL, c.gateway, []byte(sb.String()), c.service+"#"+action)
	if err != nil {
		return nil, err
	}

	fields := make(map[string]string)
	inResponse := false
	curTag := ""
	errCode := ""
	dec := xml.NewDecoder(bytes.NewReader(respBytes))
	for {
		tok, derr := dec.Token()
		if errors.Is(derr, io.EOF) {
			break
		}
		if derr != nil {
			return nil, derr
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := localName(t.Name.Local)
			curTag = name
			if name == action+"Response" {
				inResponse = true
			}
		case xml.EndElement:
			if localName(t.Name.Local) == action+"Response" {
				inResponse = false
			}
			curTag = ""
		case xml.CharData:
			val := strings.TrimSpace(string(t))
			if val == "" {
				continue
			}
			if curTag == "errorCode" && errCode == "" {
				errCode = val
			}
			if inResponse && curTag != "" {
				clean := strings.TrimPrefix(curTag, "New")
				fields[clean] = val
			}
		}
	}

	if errCode != "" {
		if action == "GetSpecificPortMappingEntry" && errCode == "714" {
			return nil, nil
		}
		if len(errCode) > 5 {
			errCode = errCode[:5]
		}
		return nil, fmt.Errorf("%s rechazado por el router (código UPnP %s)", action, errCode)
	}
	if len(fields) == 0 && action != "AddPortMapping" && action != "DeletePortMapping" {
		return nil, fmt.Errorf("el router no confirmó la operación %s", action)
	}
	return fields, nil
}

func (c *IGDClient) GetExternalIP(ctx context.Context) (string, error) {
	fields, err := c.soapCall(ctx, "GetExternalIPAddress", nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(fields["ExternalIPAddress"]), nil
}

func (c *IGDClient) GetMapping(ctx context.Context, port int, proto string) (*MappingRecord, error) {
	p := strings.ToUpper(strings.TrimSpace(proto))
	fields, err := c.soapCall(ctx, "GetSpecificPortMappingEntry", [][2]string{
		{"RemoteHost", ""},
		{"ExternalPort", strconv.Itoa(port)},
		{"Protocol", p},
	})
	if err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, nil
	}
	intPort, _ := strconv.Atoi(fields["InternalPort"])
	lease, _ := strconv.Atoi(fields["LeaseDuration"])
	enLow := strings.ToLower(fields["Enabled"])
	enabled := enLow == "1" || enLow == "true" || enLow == "yes"
	return &MappingRecord{
		InternalClient: fields["InternalClient"],
		InternalPort:   intPort,
		Description:    fields["PortMappingDescription"],
		LeaseDuration:  lease,
		Enabled:        enabled,
	}, nil
}

func (c *IGDClient) AddMapping(ctx context.Context, port int, proto, label string, leaseSec int) error {
	p := strings.ToUpper(strings.TrimSpace(proto))
	_, err := c.soapCall(ctx, "AddPortMapping", [][2]string{
		{"RemoteHost", ""},
		{"ExternalPort", strconv.Itoa(port)},
		{"Protocol", p},
		{"InternalPort", strconv.Itoa(port)},
		{"InternalClient", c.localIP},
		{"Enabled", "1"},
		{"PortMappingDescription", label},
		{"LeaseDuration", strconv.Itoa(leaseSec)},
	})
	return err
}

func (c *IGDClient) DeleteMapping(ctx context.Context, port int, proto string) error {
	p := strings.ToUpper(strings.TrimSpace(proto))
	_, err := c.soapCall(ctx, "DeletePortMapping", [][2]string{
		{"RemoteHost", ""},
		{"ExternalPort", strconv.Itoa(port)},
		{"Protocol", p},
	})
	return err
}

// MappingSession tracks only port rules created by this CraftDeck session (identified by unique CD-<hex> label).
type MappingSession struct {
	mapper  PortMapper
	wanIP   string
	ports   []model.ConnectPortSpec
	label   string
	pending []model.ConnectPortSpec
}

// NewMappingSession prepares an atomic, ownership-checked port mapping session.
func NewMappingSession(mapper PortMapper, wanIP string, ports []model.ConnectPortSpec) *MappingSession {
	var rb [6]byte
	_, _ = rand.Read(rb[:])
	return &MappingSession{
		mapper: mapper,
		wanIP:  wanIP,
		ports:  append([]model.ConnectPortSpec(nil), ports...),
		label:  "CD-" + hex.EncodeToString(rb[:]),
	}
}

func (s *MappingSession) Label() string                   { return s.label }
func (s *MappingSession) Pending() []model.ConnectPortSpec { return append([]model.ConnectPortSpec(nil), s.pending...) }

func (s *MappingSession) owns(spec model.ConnectPortSpec, rec *MappingRecord) bool {
	return rec != nil &&
		rec.InternalClient == s.mapper.LocalIP() &&
		rec.InternalPort == spec.Port &&
		rec.Description == s.label
}

// Renew verifies WAN stability and foreign-rule safety, creates/renews rules, and rolls back on partial failure.
func (s *MappingSession) Renew(ctx context.Context) error {
	if ClassifyIPv4(s.wanIP) != WANClassPublicCandidate {
		return errors.New("la IP WAN no es pública; no se puede publicar en modo directo")
	}
	curWAN, err := s.mapper.GetExternalIP(ctx)
	if err != nil {
		return fmt.Errorf("no se pudo confirmar la IP WAN en el router: %w", err)
	}
	if curWAN != s.wanIP {
		return fmt.Errorf("la IP pública cambió (%s -> %s); cancelando publicación directa", s.wanIP, curWAN)
	}

	// Pass 1: Fail fast without touching the router if any required port already holds a foreign rule.
	for _, spec := range s.ports {
		rec, err := s.mapper.GetMapping(ctx, spec.Port, spec.Protocol)
		if err != nil {
			return fmt.Errorf("no se pudo inspeccionar el puerto %s: %w", portSpecKey(spec), err)
		}
		if rec != nil && !s.owns(spec, rec) {
			return fmt.Errorf("puerto %s ocupado por una regla ajena; no se modificó", portSpecKey(spec))
		}
	}

	// Pass 2: Re-check and write each mapping, rolling back cleanly if any step fails.
	for _, spec := range s.ports {
		rec, err := s.mapper.GetMapping(ctx, spec.Port, spec.Protocol)
		if err != nil {
			_ = s.Close(context.Background())
			return err
		}
		if rec != nil && !s.owns(spec, rec) {
			_ = s.Close(context.Background())
			return fmt.Errorf("la regla del puerto %s cambió durante la operación", portSpecKey(spec))
		}
		alreadyTracked := false
		for _, p := range s.pending {
			if p.Port == spec.Port && p.Protocol == spec.Protocol {
				alreadyTracked = true
				break
			}
		}
		if !alreadyTracked {
			s.pending = append(s.pending, spec)
		}
		if err := s.mapper.AddMapping(ctx, spec.Port, spec.Protocol, s.label, DefaultLeaseSeconds); err != nil {
			_ = s.Close(context.Background())
			return fmt.Errorf("error publicando puerto %s: %w", portSpecKey(spec), err)
		}
		verifyRec, verr := s.mapper.GetMapping(ctx, spec.Port, spec.Protocol)
		if verr != nil || !s.owns(spec, verifyRec) || !verifyRec.Enabled {
			_ = s.Close(context.Background())
			return fmt.Errorf("el router no confirmó la regla para %s", portSpecKey(spec))
		}
		if verifyRec.LeaseDuration < MinLeaseSeconds || verifyRec.LeaseDuration > DefaultLeaseSeconds {
			_ = s.Close(context.Background())
			return fmt.Errorf("el router no respeta el plazo temporal requerido (%ds) en %s", verifyRec.LeaseDuration, portSpecKey(spec))
		}
	}
	return nil
}

// Close deletes strictly the rules owned by this session label and returns review warnings for anything unverified.
func (s *MappingSession) Close(ctx context.Context) []string {
	var warnings []string
	for i := len(s.pending) - 1; i >= 0; i-- {
		spec := s.pending[i]
		rec, err := s.mapper.GetMapping(ctx, spec.Port, spec.Protocol)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("No se confirmó el cierre de %s. Revisa las reglas del router.", portSpecKey(spec)))
			continue
		}
		if rec == nil {
			continue
		}
		if !s.owns(spec, rec) {
			warnings = append(warnings, fmt.Sprintf("Revisar %s: identidad distinta, regla ajena intacta.", portSpecKey(spec)))
			continue
		}
		if derr := s.mapper.DeleteMapping(ctx, spec.Port, spec.Protocol); derr != nil {
			warnings = append(warnings, fmt.Sprintf("No se pudo eliminar %s en el router.", portSpecKey(spec)))
			continue
		}
		after, _ := s.mapper.GetMapping(ctx, spec.Port, spec.Protocol)
		if s.owns(spec, after) {
			warnings = append(warnings, fmt.Sprintf("Revisar %s: el router conserva la regla.", portSpecKey(spec)))
		}
	}
	s.pending = nil
	return warnings
}
