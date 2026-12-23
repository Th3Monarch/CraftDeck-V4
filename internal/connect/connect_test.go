// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/runner"
)

const (
	testPublicIP = "1.1.1.1"
	testLocalIP  = "192.168.10.4"
)

type fakeMapper struct {
	mu       sync.Mutex
	local    string
	wan      string
	rules    map[string]*MappingRecord
	failKey  string
	failGet  bool
	writes   int
	duration int
}

func newFakeMapper() *fakeMapper {
	return &fakeMapper{
		local:    testLocalIP,
		wan:      testPublicIP,
		rules:    make(map[string]*MappingRecord),
		duration: 600,
	}
}

func (f *fakeMapper) LocalIP() string   { return f.local }
func (f *fakeMapper) ProtoName() string { return "upnp" }

func (f *fakeMapper) GetExternalIP(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failGet {
		return "", errors.New("simulated network loss")
	}
	return f.wan, nil
}

func (f *fakeMapper) GetMapping(_ context.Context, port int, proto string) (*MappingRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failGet {
		return nil, errors.New("simulated network loss")
	}
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	rec, ok := f.rules[key]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (f *fakeMapper) AddMapping(_ context.Context, port int, proto, label string, leaseSec int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	f.rules[key] = &MappingRecord{
		InternalClient: f.local,
		InternalPort:   port,
		Description:    label,
		LeaseDuration:  f.duration,
		Enabled:        true,
	}
	if key == f.failKey {
		return errors.New("simulated lost acknowledgement")
	}
	return nil
}

func (f *fakeMapper) DeleteMapping(_ context.Context, port int, proto string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	delete(f.rules, key)
	return nil
}

func TestIPv4ClassificationAndIPv6Global(t *testing.T) {
	for _, ip := range []string{"100.64.0.0", "100.127.255.255", "100.64.5.9"} {
		if got := ClassifyIPv4(ip); got != WANClassSharedCGNAT {
			t.Errorf("ClassifyIPv4(%q) = %s, want %s", ip, got, WANClassSharedCGNAT)
		}
	}
	for _, ip := range []string{"192.168.1.25", "10.0.0.1", "172.16.4.5"} {
		if got := ClassifyIPv4(ip); got != WANClassPrivateNAT {
			t.Errorf("ClassifyIPv4(%q) = %s, want %s", ip, got, WANClassPrivateNAT)
		}
	}
	if got := ClassifyIPv4(testPublicIP); got != WANClassPublicCandidate {
		t.Errorf("ClassifyIPv4(%q) = %s, want %s", testPublicIP, got, WANClassPublicCandidate)
	}
	for _, ip := range []string{"0.0.0.0", "203.0.113.9", "127.0.0.1", "169.254.23.9", "224.0.0.1"} {
		if got := ClassifyIPv4(ip); got != WANClassOtherNonPublic {
			t.Errorf("ClassifyIPv4(%q) = %s, want %s", ip, got, WANClassOtherNonPublic)
		}
	}
	if !IsGlobalIPv6(net.ParseIP("2606:4700:4700::1111")) {
		t.Fatal("expected 2606:4700:4700::1111 to be global IPv6")
	}
	for _, nonGlob := range []string{"::1", "fe80::1", "fd12:3456:789a::1", "::ffff:192.168.1.1"} {
		if IsGlobalIPv6(net.ParseIP(nonGlob)) {
			t.Errorf("expected %s NOT to be global IPv6", nonGlob)
		}
	}
}

func TestRouterSecurityURLAndXXERejection(t *testing.T) {
	for _, bad := range []string{
		"http://example.org/api",
		"http://192.168.10.4@other.example/",
		"http://127.0.0.1:80/",
		"https://192.168.10.4/api",
		"http://192.168.10.4/api#frag",
		"http://192.168.10.4/a b",
	} {
		if _, err := ValidateRouterURL(bad, testLocalIP); err == nil {
			t.Errorf("ValidateRouterURL(%q) should fail", bad)
		}
	}
	if _, err := ValidateRouterURL("http://192.168.10.4:5000/ctl", testLocalIP); err != nil {
		t.Fatalf("expected valid local router URL, got %v", err)
	}
	if err := ParseRouterXML([]byte("<!DOCTYPE r><r/>")); err == nil {
		t.Fatal("expected DOCTYPE rejection")
	}
	if err := ParseRouterXML([]byte("<!ENTITY x 'y'><r/>")); err == nil {
		t.Fatal("expected ENTITY rejection")
	}
	if _, err := DiscoverIGD(context.Background(), testPublicIP); err == nil {
		t.Fatal("expected public gateway to be rejected")
	}
}

func TestMappingSessionSafetyRollbackAndOwnership(t *testing.T) {
	ports := RequiredPorts(EditionCrossplay, 25565, 19132, TransportNetherNet)

	// 1. Pre-existing foreign rule must prevent ALL writes.
	f1 := newFakeMapper()
	f1.rules["19132/UDP"] = &MappingRecord{InternalClient: "192.168.10.99", InternalPort: 19132, Description: "OtherApp", LeaseDuration: 600, Enabled: true}
	s1 := NewMappingSession(f1, testPublicIP, ports)
	if err := s1.Renew(context.Background()); err == nil {
		t.Fatal("expected foreign rule conflict error")
	}
	if f1.writes != 0 {
		t.Fatalf("expected 0 writes on conflict, got %d", f1.writes)
	}

	// 2. Partial failure rolls back previously created rules.
	f2 := newFakeMapper()
	f2.failKey = "19132/TCP"
	s2 := NewMappingSession(f2, testPublicIP, ports)
	if err := s2.Renew(context.Background()); err == nil {
		t.Fatal("expected partial failure error")
	}
	if len(f2.rules) != 0 {
		t.Fatalf("expected rollback to delete all created rules, left=%+v", f2.rules)
	}

	// 3. Invalid permanent lease (0) is rejected and rolled back.
	f3 := newFakeMapper()
	f3.duration = 0
	s3 := NewMappingSession(f3, testPublicIP, ports)
	if err := s3.Renew(context.Background()); err == nil {
		t.Fatal("expected invalid lease error")
	}
	if len(f3.rules) != 0 {
		t.Fatalf("expected rollback after invalid lease, left=%+v", f3.rules)
	}

	// 4. WAN change stops renewal immediately.
	f4 := newFakeMapper()
	s4 := NewMappingSession(f4, testPublicIP, ports)
	if err := s4.Renew(context.Background()); err != nil {
		t.Fatalf("initial renew failed: %v", err)
	}
	f4.wan = "8.8.8.8"
	if err := s4.Renew(context.Background()); err == nil || !strings.Contains(err.Error(), "IP pública cambió") {
		t.Fatalf("expected WAN change error, got %v", err)
	}

	// 5. Temporary network loss during renew reports error cleanly.
	f4.wan = testPublicIP
	f4.failGet = true
	if err := s4.Renew(context.Background()); err == nil {
		t.Fatal("expected network loss error")
	}

	// 6. Foreign replacement rule is NOT deleted on Close() and emits warning.
	f4.failGet = false
	f4.rules["25565/TCP"].Description = "StolenByOther"
	warnings := s4.Close(context.Background())
	if len(warnings) == 0 {
		t.Fatal("expected warning when foreign rule replaced ours")
	}
	if _, still := f4.rules["25565/TCP"]; !still {
		t.Fatal("must NOT delete foreign replacement rule")
	}
	if _, still := f4.rules["19132/TCP"]; still {
		t.Fatal("owned rule 19132/TCP should have been deleted")
	}
}

func TestUPnPHTTPSOAPRoundtripLoopback(t *testing.T) {
	var mu sync.Mutex
	state := make(map[string]map[string]string)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		action := strings.Trim(r.Header.Get("SOAPAction"), "\"")
		switch {
		case strings.HasSuffix(action, "#GetExternalIPAddress"):
			_, _ = w.Write([]byte(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetExternalIPAddressResponse><NewExternalIPAddress>` + testPublicIP + `</NewExternalIPAddress></u:GetExternalIPAddressResponse></s:Body></s:Envelope>`))
		case strings.HasSuffix(action, "#AddPortMapping"):
			extPort := extractTag(string(body), "NewExternalPort")
			proto := extractTag(string(body), "NewProtocol")
			mu.Lock()
			state[extPort+"/"+proto] = map[string]string{
				"InternalClient":         extractTag(string(body), "NewInternalClient"),
				"InternalPort":           extractTag(string(body), "NewInternalPort"),
				"PortMappingDescription": extractTag(string(body), "NewPortMappingDescription"),
				"LeaseDuration":          extractTag(string(body), "NewLeaseDuration"),
				"Enabled":                extractTag(string(body), "NewEnabled"),
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`<s:Envelope><s:Body><u:AddPortMappingResponse></u:AddPortMappingResponse></s:Body></s:Envelope>`))
		case strings.HasSuffix(action, "#GetSpecificPortMappingEntry"):
			extPort := extractTag(string(body), "NewExternalPort")
			proto := extractTag(string(body), "NewProtocol")
			mu.Lock()
			rec, ok := state[extPort+"/"+proto]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`<s:Envelope><s:Body><s:Fault><detail><UPnPError><errorCode>714</errorCode></UPnPError></detail></s:Fault></s:Body></s:Envelope>`))
				return
			}
			_, _ = fmt.Fprintf(w, `<s:Envelope><s:Body><u:GetSpecificPortMappingEntryResponse><NewInternalClient>%s</NewInternalClient><NewInternalPort>%s</NewInternalPort><NewPortMappingDescription>%s</NewPortMappingDescription><NewLeaseDuration>%s</NewLeaseDuration><NewEnabled>%s</NewEnabled></u:GetSpecificPortMappingEntryResponse></s:Body></s:Envelope>`,
				rec["InternalClient"], rec["InternalPort"], rec["PortMappingDescription"], rec["LeaseDuration"], rec["Enabled"])
		case strings.HasSuffix(action, "#DeletePortMapping"):
			extPort := extractTag(string(body), "NewExternalPort")
			proto := extractTag(string(body), "NewProtocol")
			mu.Lock()
			delete(state, extPort+"/"+proto)
			mu.Unlock()
			_, _ = w.Write([]byte(`<s:Envelope><s:Body><u:DeletePortMappingResponse></u:DeletePortMappingResponse></s:Body></s:Envelope>`))
		default:
			http.Error(w, "unknown action", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	descURL := srv.URL + "/desc.xml"
	desc := []byte(`<root><service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:2</serviceType><controlURL>/ctl</controlURL></service></root>`)
	igd, err := IGDFromDescription(desc, descURL, "127.0.0.1", "127.0.0.1", srv.Client())
	if err != nil {
		t.Fatalf("IGDFromDescription failed: %v", err)
	}
	ports := RequiredPorts(EditionCrossplay, 25565, 19132, TransportNetherNet)
	sess := NewMappingSession(igd, testPublicIP, ports)
	if err := sess.Renew(context.Background()); err != nil {
		t.Fatalf("SOAP Renew failed: %v", err)
	}
	if len(state) != 3 {
		t.Fatalf("expected 3 mapped rules (25565/TCP, 19132/TCP, 19132/UDP), got %d", len(state))
	}
	if warnings := sess.Close(context.Background()); len(warnings) != 0 {
		t.Fatalf("expected clean close, got warnings=%v", warnings)
	}
	if len(state) != 0 {
		t.Fatalf("expected all rules deleted, got %+v", state)
	}
}

func extractTag(xmlStr, tag string) string {
	open := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	i := strings.Index(xmlStr, open)
	if i < 0 {
		return ""
	}
	rest := xmlStr[i+len(open):]
	j := strings.Index(rest, closeTag)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func TestNATPMPAndPCPLoopback(t *testing.T) {
	// 1. Mock NAT-PMP server
	pmpConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer pmpConn.Close()
	go func() {
		buf := make([]byte, 128)
		for {
			n, addr, rerr := pmpConn.ReadFromUDP(buf)
			if rerr != nil {
				return
			}
			if n == 2 && buf[1] == 0 {
				resp := make([]byte, 12)
				resp[1] = 128
				copy(resp[8:12], net.ParseIP(testPublicIP).To4())
				_, _ = pmpConn.WriteToUDP(resp, addr)
			} else if n == 12 {
				resp := make([]byte, 16)
				resp[1] = buf[1] + 128
				copy(resp[8:10], buf[4:6])
				copy(resp[10:12], buf[6:8])
				copy(resp[12:16], buf[8:12])
				_, _ = pmpConn.WriteToUDP(resp, addr)
			}
		}
	}()
	pmp := NewNATPMPClientWithAddr(pmpConn.LocalAddr().String())
	if ext, err := pmp.ExternalAddress(context.Background()); err != nil || ext != testPublicIP {
		t.Fatalf("NAT-PMP ExternalAddress=%q err=%v", ext, err)
	}
	if port, life, err := pmp.Map(context.Background(), 25565, "TCP", 600); err != nil || port != 25565 || life != 600 {
		t.Fatalf("NAT-PMP Map failed: port=%d life=%d err=%v", port, life, err)
	}

	// 2. Mock PCP server (also tests port mismatch rejection!)
	pcpConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer pcpConn.Close()
	var forceMismatch atomic.Bool
	go func() {
		buf := make([]byte, 128)
		for {
			n, addr, rerr := pcpConn.ReadFromUDP(buf)
			if rerr != nil || n < 60 {
				return
			}
			resp := make([]byte, 60)
			copy(resp, buf[:60])
			resp[1] = 129 // MAP response
			resp[3] = 0   // SUCCESS
			if forceMismatch.Load() {
				binary.BigEndian.PutUint16(resp[42:44], 41234)
			}
			resp[54] = 0xff
			resp[55] = 0xff
			copy(resp[56:60], net.ParseIP(testPublicIP).To4())
			_, _ = pcpConn.WriteToUDP(resp, addr)
		}
	}()
	pcp := NewPCPClientWithAddr(pcpConn.LocalAddr().String(), testLocalIP)
	if ext, port, _, err := pcp.Map(context.Background(), 19132, "UDP", 600, [12]byte{1, 2, 3}); err != nil || ext != testPublicIP || port != 19132 {
		t.Fatalf("PCP Map failed: ext=%s port=%d err=%v", ext, port, err)
	}
	forceMismatch.Store(true)
	if _, _, _, err := pcp.Map(context.Background(), 19132, "UDP", 600, [12]byte{4, 5, 6}); err == nil {
		t.Fatal("expected PCP port mismatch to return error")
	}
}

func TestRelayProvisionTLSLoopbackAndExpiredCert(t *testing.T) {
	if _, err := ProvisionRelayProfiles(testLocalIP, 7000, nil, filepath.Join(t.TempDir(), "bad")); err == nil {
		t.Fatal("expected private relay IP to be rejected")
	}
	outDir := filepath.Join(t.TempDir(), "pair")
	res, err := provisionRelayProfilesLoopback(outDir, 7000, RequiredPorts(EditionCrossplay, 25565, 19132, TransportNetherNet))
	if err != nil {
		t.Fatalf("provisionRelayProfilesLoopback failed: %v", err)
	}

	caPEM, err := os.ReadFile(filepath.Join(res.HostPCDir, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	certPEM, err := os.ReadFile(filepath.Join(res.PublicNodeDir, "relay.crt"))
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, err := os.ReadFile(filepath.Join(res.PublicNodeDir, "relay.key"))
	if err != nil {
		t.Fatal(err)
	}

	// Verify real TLS loopback handshake with private ECDSA CA pinned to 127.0.0.1
	srvCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{srvCert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, aerr := ln.Accept()
		if aerr == nil {
			_, _ = conn.Write([]byte("OK"))
			_ = conn.Close()
		}
	}()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to append CA PEM")
	}
	cli, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatalf("TLS loopback handshake failed: %v", err)
	}
	buf, _ := io.ReadAll(cli)
	_ = cli.Close()
	if string(buf) != "OK" {
		t.Fatalf("unexpected TLS payload: %q", string(buf))
	}

	// Verify expired certificate detection
	expKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "expired"},
		NotBefore:    now.Add(-48 * time.Hour),
		NotAfter:     now.Add(-24 * time.Hour),
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &expKey.PublicKey, expKey)
	expPath := filepath.Join(t.TempDir(), "expired.crt")
	_ = os.WriteFile(expPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	if _, valid, err := InspectRelayCert(expPath); err != nil || valid {
		t.Fatalf("expected expired cert valid=false, got valid=%v err=%v", valid, err)
	}
}

func TestSocketsCrossplayMatrixAndJVMFlags(t *testing.T) {
	req := RequiredPorts(EditionCrossplay, 25565, 19132, TransportNetherNet)
	recs := []SocketRecord{
		{Type: syscall.SOCK_STREAM, LocalIP: "0.0.0.0", LocalPort: 25565, Status: "LISTEN"},
		{Type: syscall.SOCK_STREAM, LocalIP: "::", LocalPort: 19132, Status: "LISTEN"},
		{Type: syscall.SOCK_DGRAM, LocalIP: "0.0.0.0", LocalPort: 19132, RemotePort: 0},
	}
	if missing := MissingProcessSockets(recs, testLocalIP, req); len(missing) != 0 {
		t.Fatalf("expected no missing sockets, got %v", missing)
	}
	// Missing UDP must be caught!
	if missing := MissingProcessSockets(recs[:2], testLocalIP, req); len(missing) != 1 || missing[0] != "19132/UDP" {
		t.Fatalf("expected missing 19132/UDP, got %v", missing)
	}

	// JVM flags must NOT force IPv4 when preferIPv4=false
	flagsNoForce := BuildGeyserJVMFlags(EditionCrossplay, testPublicIP, 19132, TransportNetherNet, false)
	joined := strings.Join(flagsNoForce, " ")
	if strings.Contains(joined, "preferIPv4Stack") {
		t.Fatalf("must not force IPv4 stack when preferIPv4=false: %v", flagsNoForce)
	}
	if !strings.Contains(joined, "-DgeyserAdvertiseAddresses="+testPublicIP+":19132") {
		t.Fatalf("missing advertise address: %v", flagsNoForce)
	}
	// Both transport requires extra RakNet UDP port
	bothPorts := RequiredPorts(EditionCrossplay, 25565, 19132, TransportBoth)
	if len(bothPorts) != 4 {
		t.Fatalf("expected 4 ports for transport=both, got %+v", bothPorts)
	}
	// Forge & Vanilla must NOT claim Geyser plugin support
	if EngineSupportFor(model.TypeForge).CrossplaySupported {
		t.Fatal("Forge should not report CrossplaySupported=true")
	}
	if EngineSupportFor(model.TypeVanilla).ViaVersionSupported {
		t.Fatal("Vanilla should not report ViaVersionSupported=true")
	}
}

func TestPilotCSVWilson95(t *testing.T) {
	sample := "site,direct_java,direct_bedrock,relay_java,relay_bedrock\n" +
		"sim-01,1,1,,\n" +
		"sim-02,0,0,1,1\n" +
		"sim-03,1,0,0,1\n" +
		"sim-04,1,1,,\n"
	rep, err := AnalyzePilotCSV(strings.NewReader(sample))
	if err != nil {
		t.Fatalf("AnalyzePilotCSV failed: %v", err)
	}
	if rep.EligibleSites != 4 || rep.DirectCrossplay.Success != 2 || rep.RescuedByRelay != 1 || rep.HybridGlobal == nil || rep.HybridGlobal.Pct != 75.0 {
		t.Fatalf("unexpected pilot report: %+v", rep)
	}
	if rep.MissingRelayTests != 0 || rep.DirectJava.Success != 3 || rep.DirectBedrock.Success != 2 {
		t.Fatalf("unexpected edition metrics: %+v", rep)
	}
	if _, err := AnalyzePilotCSV(strings.NewReader("site,direct_java,direct_bedrock,relay_java,relay_bedrock\na,1,1,,\na,1,1,,\n")); err == nil {
		t.Fatal("expected duplicate site rejection")
	}
	// Incomplete relay leaves HybridGlobal nil
	pendingCSV := "site,direct_java,direct_bedrock,relay_java,relay_bedrock\ns1,1,0,,\n"
	repPend, err := AnalyzePilotCSV(strings.NewReader(pendingCSV))
	if err != nil || repPend.HybridGlobal != nil || repPend.MissingRelayTests != 1 {
		t.Fatalf("expected pending relay HybridGlobal=nil, got %+v err=%v", repPend, err)
	}
	// Wilson 95% threshold check for 197/200 -> lower bound > 95%
	ci := Wilson95(200, 197)
	if len(ci) != 2 || ci[0] < 95.0 {
		t.Fatalf("expected 197/200 Wilson lower bound >= 95%%, got %v", ci)
	}
}

func TestServiceConsentDuplicateAndLocalSLPPing(t *testing.T) {
	inst := model.ServerInstance{ID: "srv-a", Name: "Lab", Dir: t.TempDir(), Type: model.TypePaperMC, Port: 25565}
	svc := NewService(Hooks{
		GetServer:    func(id string) (model.ServerInstance, bool) { return inst, id == inst.ID },
		ResolvePorts: func(i model.ServerInstance) (int, int, bool) { return i.Port, 19132, false },
		GetServerStatus: func(id string) model.ServerStatus {
			return model.ServerStatus{ServerID: id, Running: false}
		},
	})
	defer svc.Shutdown()

	// Without explicit authorization, direct/auto MUST fail closed.
	if _, err := svc.Share(context.Background(), model.ConnectShareRequest{ServerID: "srv-a", Mode: ModeDirect, Edition: EditionJava, AuthorizePorts: false}); err == nil {
		t.Fatal("expected Share without AuthorizePorts to be rejected")
	}

	// LAN mode succeeds without router writes, duplicate share is rejected.
	st, err := svc.Share(context.Background(), model.ConnectShareRequest{ServerID: "srv-a", Mode: ModeLAN, Edition: EditionJava})
	if err != nil || !st.Active || st.State != StateLocalAvailable || st.ExternalVerified {
		t.Fatalf("unexpected LAN session status: %+v err=%v", st, err)
	}
	if _, err := svc.Share(context.Background(), model.ConnectShareRequest{ServerID: "srv-a", Mode: ModeLAN, Edition: EditionJava}); err == nil {
		t.Fatal("expected duplicate Share to be rejected")
	}
	stStopped := svc.Stop("srv-a")
	if stStopped.Active {
		t.Fatal("expected session stopped cleanly")
	}

	// Real local SLP ping mock roundtrip
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	go func() {
		conn, aerr := ln.Accept()
		if aerr != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 256)
		_, _ = conn.Read(buf)
		jsonPayload := []byte(`{"version":{"name":"Paper 1.21.4","protocol":767},"players":{"max":20,"online":1}}`)
		var pkt bytes.Buffer
		writeVarInt(&pkt, 0x00)
		writeVarInt(&pkt, len(jsonPayload))
		pkt.Write(jsonPayload)
		var frame bytes.Buffer
		writeVarInt(&frame, pkt.Len())
		frame.Write(pkt.Bytes())
		_, _ = conn.Write(frame.Bytes())
	}()
	lat, ver, online, err := PingMinecraftJavaLocal(context.Background(), port)
	if err != nil || ver != "Paper 1.21.4" || online != 1 || lat < 0 {
		t.Fatalf("PingMinecraftJavaLocal failed: lat=%d ver=%q online=%d err=%v", lat, ver, online, err)
	}
}

func TestNativeRelayEndToEnd3Channels(t *testing.T) {
	// Start 3 local echo backends: Java TCP, Bedrock TCP, Bedrock UDP
	startTCPEcho := func(prefix string) (int, func()) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					buf := make([]byte, 512)
					n, err := conn.Read(buf)
					if err == nil && n > 0 {
						_, _ = conn.Write(append([]byte(prefix), buf[:n]...))
					}
				}(c)
			}
		}()
		return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close() }
	}
	javaBackend, stopJava := startTCPEcho("java:")
	defer stopJava()
	bedTCPBackend, stopBedTCP := startTCPEcho("bedrock-tcp:")
	defer stopBedTCP()

	bedUDPConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer bedUDPConn.Close()
	bedUDPBackend := bedUDPConn.LocalAddr().(*net.UDPAddr).Port
	go func() {
		buf := make([]byte, 1024)
		for {
			n, addr, rerr := bedUDPConn.ReadFromUDP(buf)
			if rerr != nil {
				return
			}
			_, _ = bedUDPConn.WriteToUDP(append([]byte("bedrock-udp:"), buf[:n]...), addr)
		}
	}()

	// Reserve free external ports for relay server (distinct from backends)
	pickFreeTCP := func() int {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		return p
	}
	extCtrl := pickFreeTCP()
	extJava := pickFreeTCP()
	extBed := pickFreeTCP()

	// Use distinct logical port numbers for Java TCP and Bedrock TCP+UDP (just like 25565 & 19132)
	const logJava = 25565
	const logBed = 19132
	const logBedTCP = 19132
	ports := []model.ConnectPortSpec{
		{Port: logJava, Protocol: "TCP", Role: "java"},
		{Port: logBedTCP, Protocol: "TCP", Role: "bedrock_signal"},
		{Port: logBed, Protocol: "UDP", Role: "bedrock_udp"},
	}

	outDir := filepath.Join(t.TempDir(), "native-pair")
	res, err := provisionRelayProfilesLoopback(outDir, extCtrl, ports)
	if err != nil {
		t.Fatalf("provisionRelayProfilesLoopback failed: %v", err)
	}

	// Start NativeRelayServer on loopback with port remaps
	srv := NewNativeRelayServer(res.PublicNodeDir, "127.0.0.1", extCtrl, []int{logJava, logBed}, map[int]int{
		logJava: extJava,
		logBed:  extBed,
	})
	if err := srv.Start(); err != nil {
		t.Fatalf("NativeRelayServer.Start failed: %v", err)
	}
	defer srv.Stop()

	// Invalid token MUST be rejected!
	badHostDir := t.TempDir()
	caBytes, _ := os.ReadFile(filepath.Join(res.HostPCDir, "ca.crt"))
	_ = os.WriteFile(filepath.Join(badHostDir, "ca.crt"), caBytes, 0o600)
	_ = os.WriteFile(filepath.Join(badHostDir, "session.token"), []byte("wrong-token"), 0o600)
	badCli := NewNativeRelayClient("127.0.0.1", extCtrl, badHostDir, ports, nil)
	if err := badCli.Start(nil); err == nil {
		badCli.Stop()
		t.Fatal("expected invalid token to be rejected by NativeRelayServer")
	}

	// Valid NativeRelayClient forwarding to local echo backends (note: for test, route TCP 19132 & UDP 19132 to distinct mock sockets by running two test servers or one shared port!)
	bedDualTCP, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer bedDualTCP.Close()
	dualPort := bedDualTCP.Addr().(*net.TCPAddr).Port
	bedDualUDP, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: dualPort})
	if err != nil {
		t.Logf("using single bedUDPBackend %d & bedTCPBackend %d", bedUDPBackend, bedTCPBackend)
		_ = bedDualTCP.Close()
	} else {
		defer bedDualUDP.Close()
		bedTCPBackend = dualPort
		bedUDPBackend = dualPort
		go func() {
			for {
				c, err := bedDualTCP.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					buf := make([]byte, 512)
					n, err := conn.Read(buf)
					if err == nil && n > 0 {
						_, _ = conn.Write(append([]byte("bedrock-tcp:"), buf[:n]...))
					}
				}(c)
			}
		}()
		go func() {
			buf := make([]byte, 1024)
			for {
				n, addr, rerr := bedDualUDP.ReadFromUDP(buf)
				if rerr != nil {
					return
				}
				_, _ = bedDualUDP.WriteToUDP(append([]byte("bedrock-udp:"), buf[:n]...), addr)
			}
		}()
	}

	cli := NewNativeRelayClient("127.0.0.1", extCtrl, res.HostPCDir, ports, map[int]int{
		logJava: javaBackend,
		logBed:  bedTCPBackend,
	})
	if err := cli.Start(nil); err != nil {
		t.Fatalf("NativeRelayClient.Start failed: %v", err)
	}
	defer cli.Stop()

	// Helper to probe TCP channel through relay
	probeTCP := func(port int, msg, want string) {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 3*time.Second)
		if err != nil {
			t.Fatalf("TCP dial %d failed: %v", port, err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := c.Write([]byte(msg)); err != nil {
			t.Fatalf("TCP write failed: %v", err)
		}
		got, err := io.ReadAll(c)
		if err != nil && len(got) == 0 {
			t.Fatalf("TCP read failed: %v", err)
		}
		if string(got) != want {
			t.Fatalf("TCP channel mismatch on %d: got %q want %q", port, string(got), want)
		}
	}

	probeTCP(extJava, "hello-java", "java:hello-java")
	probeTCP(extBed, "hello-bed-tcp", "bedrock-tcp:hello-bed-tcp")

	// Probe UDP channel through relay
	if bedTCPBackend == bedUDPBackend {
		uconn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", extBed), 3*time.Second)
		if err != nil {
			t.Fatalf("UDP dial failed: %v", err)
		}
		defer uconn.Close()
		_ = uconn.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := uconn.Write([]byte("hello-bed-udp")); err != nil {
			t.Fatalf("UDP write failed: %v", err)
		}
		buf := make([]byte, 256)
		n, err := uconn.Read(buf)
		if err != nil {
			t.Fatalf("UDP read failed: %v", err)
		}
		if string(buf[:n]) != "bedrock-udp:hello-bed-udp" {
			t.Fatalf("UDP channel mismatch: got %q", string(buf[:n]))
		}
	}
	cli.Stop()
	if cli.IsRunning() {
		t.Fatal("NativeRelayClient still running after Stop()")
	}
}

func TestSTUNProbeSymmetricNATLoopback(t *testing.T) {
	makeMockSTUN := func(fakePort uint16) (*net.UDPConn, string) {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			buf := make([]byte, 256)
			for {
				n, addr, rerr := conn.ReadFromUDP(buf)
				if rerr != nil || n < 20 {
					return
				}
				var resp [32]byte
				binary.BigEndian.PutUint16(resp[0:2], stunBindingResp)
				binary.BigEndian.PutUint16(resp[2:4], 12) // attr length
				binary.BigEndian.PutUint32(resp[4:8], stunMagicCookie)
				copy(resp[8:20], buf[8:20]) // echo txID
				binary.BigEndian.PutUint16(resp[20:22], attrXorMapped)
				binary.BigEndian.PutUint16(resp[22:24], 8)
				resp[25] = 0x01 // IPv4
				binary.BigEndian.PutUint16(resp[26:28], fakePort^uint16(stunMagicCookie>>16))
				var cookieBytes [4]byte
				binary.BigEndian.PutUint32(cookieBytes[:], stunMagicCookie)
				ip := net.ParseIP("203.0.113.55").To4()
				for i := 0; i < 4; i++ {
					resp[28+i] = ip[i] ^ cookieBytes[i]
				}
				_, _ = conn.WriteToUDP(resp[:], addr)
			}
		}()
		return conn, conn.LocalAddr().String()
	}

	c1, s1 := makeMockSTUN(40111)
	defer c1.Close()
	c2, s2 := makeMockSTUN(40222)
	defer c2.Close()

	res := ProbeSTUN(context.Background(), []string{s1, s2})
	if !res.Reachable || res.PublicIPv4 != "203.0.113.55" {
		t.Fatalf("unexpected STUN result: %+v", res)
	}
	if !res.UDPRemapped || !res.SymmetricNAT {
		t.Fatalf("expected UDPRemapped=true and SymmetricNAT=true, got %+v", res)
	}
}

func TestNeedsViaVersionForGeyserAndDualStackFlags(t *testing.T) {
	// Dynamic version comparator handles both 1.x.y and CalVer 26.x.y without hardcoding 26.3 forever.
	if CompareMCVersion("1.21.11", "26.3") >= 0 || CompareMCVersion("26.2", "26.3") >= 0 {
		t.Fatal("expected 1.21.11 and 26.2 to compare older than 26.3")
	}
	if CompareMCVersion("26.3", "26.3") != 0 || CompareMCVersion("26.4", "26.3") <= 0 || CompareMCVersion("27.0", "26.3") <= 0 {
		t.Fatal("unexpected CompareMCVersion ordering for 26.3/26.4/27.0")
	}
	// Regression: never emit misspelled -DgeyserWebRtcPort (capital R).
	dual := strings.Join(BuildGeyserJVMFlagsDual(EditionCrossplay, "1.1.1.1", "2606:4700::1", 19132, TransportBoth, false), " ")
	if strings.Contains(dual, "geyserWebRtcPort") {
		t.Fatalf("regression: emitted misspelled -DgeyserWebRtcPort: %s", dual)
	}
	if !strings.Contains(dual, "-DgeyserWebrtcPort=19133") || !strings.Contains(dual, "-DgeyserAdvertiseAddresses=1.1.1.1:19132,[2606:4700::1]:19132") {
		t.Fatalf("unexpected dual-stack flags: %s", dual)
	}
	// Explicit non-default WebRTC port in both mode.
	custom := strings.Join(BuildGeyserJVMFlagsFull(EditionCrossplay, "1.1.1.1", "", 19152, 19157, TransportBoth, true), " ")
	if !strings.Contains(custom, "-DgeyserWebrtcPort=19157") || !strings.Contains(custom, "-Djava.net.preferIPv4Stack=true") {
		t.Fatalf("unexpected custom WebRTC/IPv4 flags: %s", custom)
	}
	// IPv6-only mode must NOT force IPv4 stack.
	v6only := strings.Join(BuildGeyserJVMFlagsFull(EditionBedrock, "", "2606:4700::1", 19132, 0, TransportNetherNet, false), " ")
	if strings.Contains(v6only, "preferIPv4Stack") || !strings.Contains(v6only, "-DgeyserAdvertiseAddresses=[2606:4700::1]:19132") {
		t.Fatalf("unexpected IPv6-only flags: %s", v6only)
	}
	// Private/CGNAT/loopback IPv4 MUST NEVER be emitted in -DgeyserAdvertiseAddresses.
	for _, bad := range []string{"192.168.1.50", "10.0.0.5", "100.64.10.2", "127.0.0.1"} {
		fl := strings.Join(BuildGeyserJVMFlagsDual(EditionCrossplay, bad, "", 19132, TransportNetherNet, false), " ")
		if strings.Contains(fl, "geyserAdvertiseAddresses") {
			t.Fatalf("must not advertise non-public IP %s: %s", bad, fl)
		}
	}
	// runner.BuildJVMArgsWithExtra must deduplicate custom -D keys and keep all flags strictly before -jar.
	inst := model.ServerInstance{
		JarFile:    "paper.jar",
		MemoryMB:   2048,
		JvmPreset:  "custom",
		CustomArgs: "-Xmx2G -DgeyserTransport=raknet -DgeyserWebrtcPort=19133",
	}
	built := runner.BuildJVMArgsWithExtra(inst, []string{"-DgeyserTransport=both", "-DgeyserWebrtcPort=19157", "-DgeyserWebrtcPort=19158"})
	jarIdx := -1
	trCount, rtcCount := 0, 0
	for i, a := range built {
		if a == "-jar" {
			jarIdx = i
		}
		if strings.HasPrefix(a, "-DgeyserTransport=") {
			trCount++
			if jarIdx >= 0 || a != "-DgeyserTransport=both" {
				t.Fatalf("unexpected transport flag %q at %d (jarIdx=%d): %v", a, i, jarIdx, built)
			}
		}
		if strings.HasPrefix(a, "-DgeyserWebrtcPort=") {
			rtcCount++
			if jarIdx >= 0 || a != "-DgeyserWebrtcPort=19158" {
				t.Fatalf("unexpected webrtc flag %q at %d (jarIdx=%d): %v", a, i, jarIdx, built)
			}
		}
	}
	if trCount != 1 || rtcCount != 1 || jarIdx < 0 {
		t.Fatalf("deduplication failed (tr=%d rtc=%d jarIdx=%d): %v", trCount, rtcCount, jarIdx, built)
	}
}

func TestSTUNUnreachableDoesNotFlagCGNAT(t *testing.T) {
	// Point STUN at a closed localhost port to guarantee fast unreachable response.
	ln, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.LocalAddr().String()
	_ = ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res := ProbeSTUN(ctx, []string{closedAddr})
	if res.Reachable || res.SymmetricNAT || res.UDPRemapped {
		t.Fatalf("expected unreachable STUN to stay false without NAT flags: %+v", res)
	}
	if res.SocketScope != "ephemeral_outbound_only" {
		t.Fatalf("expected ephemeral_outbound_only scope, got %q", res.SocketScope)
	}
	// Passing invalid/empty gateway should yield UNKNOWN, never false CGNAT.
	rep := InspectNetworkWithOptions(ctx, "203.0.113.1", []string{closedAddr})
	if rep.PossibleCGNAT || rep.WANClass != WANClassUnknown {
		t.Fatalf("expected UNKNOWN and PossibleCGNAT=false, got class=%s cgnat=%v", rep.WANClass, rep.PossibleCGNAT)
	}
}

func TestNativeRelaySecurityRotationLimitsMultiUDPAndBothMode(t *testing.T) {
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "relay-pair")
	javaPort, bedTCPPort, bedUDPPort, webrtcPort := 25565, 19132, 19132, 19133
	ports := RequiredPortsWithWebRTC(EditionCrossplay, javaPort, bedUDPPort, webrtcPort, TransportBoth)
	if len(ports) != 4 {
		t.Fatalf("expected 4 channels in both mode, got %d: %+v", len(ports), ports)
	}
	prov, err := provisionRelayProfilesLoopback(outDir, 0, ports)
	if err != nil {
		t.Fatal(err)
	}

	// Pick free local ports for backends and relay public listeners.
	freeTCP := func() (net.Listener, int) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return ln, ln.Addr().(*net.TCPAddr).Port
	}
	freeUDP := func() (*net.UDPConn, int) {
		uc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		if err != nil {
			t.Fatal(err)
		}
		return uc, uc.LocalAddr().(*net.UDPAddr).Port
	}
	pickPort := func(proto string) int {
		if proto == "udp" {
			uc, p := freeUDP()
			_ = uc.Close()
			return p
		}
		ln, p := freeTCP()
		_ = ln.Close()
		return p
	}

	// Echo TCP backends
	javaLn, jBack := freeTCP()
	defer javaLn.Close()
	bedLn, bTCPBack := freeTCP()
	defer bedLn.Close()
	serveEchoTCP := func(ln net.Listener, prefix string) {
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					buf, _ := io.ReadAll(conn)
					_, _ = conn.Write([]byte(prefix + string(buf)))
				}(c)
			}
		}()
	}
	serveEchoTCP(javaLn, "J:")
	serveEchoTCP(bedLn, "BT:")

	// Echo UDP backends (RakNet 19132/UDP & WebRTC 19133/UDP)
	rakUC, rakBack := freeUDP()
	defer rakUC.Close()
	rtcUC, rtcBack := freeUDP()
	defer rtcUC.Close()
	serveEchoUDP := func(uc *net.UDPConn, prefix string) {
		go func() {
			buf := make([]byte, 1024)
			for {
				n, addr, err := uc.ReadFromUDP(buf)
				if err != nil {
					return
				}
				_, _ = uc.WriteToUDP([]byte(prefix+string(buf[:n])), addr)
			}
		}()
	}
	serveEchoUDP(rakUC, "RAK:")
	serveEchoUDP(rtcUC, "RTC:")

	ctrlPort := pickPort("tcp")
	extJava := pickPort("tcp")
	extBed := pickPort("tcp")
	extRTC := pickPort("udp")
	// Note: for loopback simplicity we map 19132/TCP and 19132/UDP to extBed if free on both.
	for i := 0; i < 10; i++ {
		if uc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: extBed}); err == nil {
			_ = uc.Close()
			break
		}
		extBed = pickPort("tcp")
	}

	remap := map[int]int{
		javaPort:   extJava,
		bedTCPPort: extBed,
		webrtcPort: extRTC,
	}
	srv := NewNativeRelayServer(prov.PublicNodeDir, "127.0.0.1", ctrlPort, []int{javaPort, bedUDPPort, webrtcPort}, remap)
	srv.SetLimits(2, 2) // Low limits to verify enforcement
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	// 1. Untrusted CA must be rejected.
	wrongCA := t.TempDir()
	badCA, _, _, _, _ := GenerateRelayCertificates("127.0.0.1")
	_ = os.WriteFile(filepath.Join(wrongCA, "ca.crt"), badCA, 0o600)
	tokRaw, _ := ReadHostToken(prov.HostPCDir)
	_ = os.WriteFile(filepath.Join(wrongCA, "session.token"), []byte(tokRaw), 0o600)
	badCACli := NewNativeRelayClient("127.0.0.1", ctrlPort, wrongCA, ports, nil)
	if err := badCACli.Start(nil); err == nil {
		badCACli.Stop()
		t.Fatal("expected untrusted CA to be rejected")
	}

	// 2. Wrong node identity (cert SAN IP mismatch) must be rejected.
	wrongIDDir := filepath.Join(tmp, "wrong-id")
	wrongProv, err := provisionRelayProfilesLoopback(wrongIDDir, ctrlPort, ports)
	if err != nil {
		t.Fatal(err)
	}
	_ = wrongProv
	// Dial with ServerName="203.0.113.99" directly against server's cert (issued for 127.0.0.1).
	caPEM, _ := os.ReadFile(filepath.Join(prov.HostPCDir, "ca.crt"))
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	if c, derr := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", fmt.Sprintf("127.0.0.1:%d", ctrlPort), &tls.Config{
		RootCAs:    pool,
		ServerName: "203.0.113.99",
		MinVersion: tls.VersionTLS13,
	}); derr == nil {
		_ = c.Close()
		t.Fatal("expected wrong node identity (SAN mismatch) to fail TLS verification")
	}

	// 3. Token rotation & revocation: old token MUST be rejected after ReloadToken().
	oldTok := strings.TrimSpace(tokRaw)
	newTok := "rotated-token-value-for-test-987654321"
	if err := os.WriteFile(filepath.Join(prov.PublicNodeDir, "session.token"), []byte(newTok), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := srv.ReloadToken(); err != nil {
		t.Fatal(err)
	}
	staleCli := NewNativeRelayClient("127.0.0.1", ctrlPort, prov.HostPCDir, ports, nil)
	if err := staleCli.Start(nil); err == nil {
		staleCli.Stop()
		t.Fatal("expected stale rotated token to be rejected")
	}
	// Restore rotated token into host-pc via WriteHostToken and verify DPAPI/file auth works.
	if err := os.WriteFile(filepath.Join(prov.HostPCDir, "session.token"), []byte(newTok), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteHostToken(prov.HostPCDir, []byte(newTok)); err != nil {
		t.Fatal(err)
	}
	if oldTok == newTok {
		t.Fatal("test setup error")
	}

	localMap := map[int]int{
		javaPort:   jBack,
		bedTCPPort: bTCPBack,
		webrtcPort: rtcBack,
	}
	// Use dedicated RakNet port mapping if bedTCP != bedUDP; here both share 19132 logical port.
	_ = rakBack
	cli := NewNativeRelayClient("127.0.0.1", ctrlPort, prov.HostPCDir, []model.ConnectPortSpec{
		{Port: javaPort, Protocol: "TCP", Role: "java"},
		{Port: bedTCPPort, Protocol: "TCP", Role: "bedrock_signal"},
		{Port: webrtcPort, Protocol: "UDP", Role: "bedrock_webrtc"},
	}, localMap)
	if err := cli.Start(nil); err != nil {
		t.Fatalf("native relay client failed with rotated token: %v", err)
	}
	if cli.NegotiatedTLSVersion() != tls.VersionTLS13 {
		t.Fatalf("expected TLS 1.3, got 0x%x", cli.NegotiatedTLSVersion())
	}

	// 4. Verify multi-client UDP isolation (2 concurrent UDP clients) + 3rd client hits maxUDP limit (2).
	u1, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", extRTC), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer u1.Close()
	u2, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", extRTC), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer u2.Close()
	u3, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", extRTC), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer u3.Close()

	sendCheckUDP := func(c net.Conn, msg, want string) {
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := c.Write([]byte(msg)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 128)
		n, err := c.Read(buf)
		if err != nil {
			t.Fatalf("UDP read failed for %q: %v", msg, err)
		}
		if string(buf[:n]) != want {
			t.Fatalf("UDP isolation mismatch: got %q want %q", string(buf[:n]), want)
		}
	}
	sendCheckUDP(u1, "client-alpha", "RTC:client-alpha")
	sendCheckUDP(u2, "client-beta", "RTC:client-beta")
	// Third UDP client should exceed maxUDP=2 and be dropped by limit counter.
	_ = u3.SetDeadline(time.Now().Add(400 * time.Millisecond))
	_, _ = u3.Write([]byte("client-gamma"))
	buf := make([]byte, 64)
	if n, err := u3.Read(buf); err == nil && n > 0 {
		t.Fatalf("expected 3rd UDP client to be blocked by maxUDP=2, got %q", string(buf[:n]))
	}
	st := srv.Stats()
	if st.UDPRejectedLimit == 0 || st.UDPDatagramsIn < 2 || st.UDPDatagramsOut < 2 {
		t.Fatalf("unexpected relay stats: %+v", st)
	}

	// 5. Stopping the relay server must drop the route cleanly (no silent fallback).
	srv.Stop()
	time.Sleep(150 * time.Millisecond)
	if _, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", extJava), 500*time.Millisecond); err == nil {
		t.Fatal("expected forwarded TCP port to be closed immediately after relay Stop()")
	}
	cli.Stop()
}

func TestManualVerificationBoundAndInvalidated(t *testing.T) {
	inst := model.ServerInstance{
		ID:        "srv-honest",
		Name:      "Honest",
		Dir:       t.TempDir(),
		Type:      model.TypePaperMC,
		MCVersion: "1.21.11",
		Port:      25596,
		Connect:   &model.ConnectServerConfig{Mode: ModeLAN, Edition: EditionCrossplay, Transport: TransportNetherNet},
	}
	svc := NewService(Hooks{
		GetServer: func(id string) (model.ServerInstance, bool) { return inst, id == inst.ID },
		ResolvePorts: func(i model.ServerInstance) (int, int, bool) {
			return i.Port, 19196, true
		},
		GetServerStatus: func(string) model.ServerStatus { return model.ServerStatus{} },
	})
	defer svc.Shutdown()

	// Without active session, manual verification must be rejected / ignored.
	st := svc.MarkExternalVerified(inst.ID, EditionJava)
	if st.ExternalVerified || st.State == StateJavaVerified {
		t.Fatalf("expected no verification without active session, got %+v", st)
	}

	if _, err := svc.Share(context.Background(), model.ConnectShareRequest{ServerID: inst.ID, Mode: ModeLAN, Edition: EditionCrossplay}); err != nil {
		t.Fatal(err)
	}
	// Separate Java + Bedrock confirmations MUST NEVER promote to CrossplayVerified.
	st = svc.MarkExternalVerified(inst.ID, EditionJava)
	st = svc.MarkExternalVerified(inst.ID, EditionBedrock)
	if st.State == StateCrossplayVerified || st.CrossplaySimultaneousConfirmed {
		t.Fatalf("regression: two separate joins promoted to simultaneous crossplay! state=%s", st.State)
	}
	if !st.JavaExternalConfirmed || !st.BedrockExternalConfirmed || st.ExternalVerificationSource != "manual_declaration" {
		t.Fatalf("expected manual per-edition flags, got %+v", st)
	}
	// Only explicit simultaneous Crossplay declaration sets crossplay_verified.
	st = svc.MarkExternalVerified(inst.ID, EditionCrossplay)
	if st.State != StateCrossplayVerified || !st.CrossplaySimultaneousConfirmed || st.ExternalVerificationSource != "manual_declaration" {
		t.Fatalf("expected manual simultaneous crossplay state, got %+v", st)
	}
	// Stopping session MUST invalidate the previous manual declaration immediately.
	st = svc.Stop(inst.ID)
	if st.ExternalVerified || st.CrossplaySimultaneousConfirmed || st.LastExternalCheck != "" {
		t.Fatalf("expected stop to invalidate verification, got %+v", st)
	}
}

func TestProvisionRelayProfilesForLabRejectsPublicAndWritesMarker(t *testing.T) {
	if _, err := ProvisionRelayProfilesForLab("1.1.1.1", 7000, RequiredPorts(EditionCrossplay, 25565, 19132, TransportNetherNet), filepath.Join(t.TempDir(), "bad")); err == nil {
		t.Fatal("expected ProvisionRelayProfilesForLab to reject public IPv4")
	}
	outDir := filepath.Join(t.TempDir(), "lan-lab")
	res, err := ProvisionRelayProfilesForLab("192.168.1.50", 7000, RequiredPorts(EditionCrossplay, 25565, 19132, TransportNetherNet), outDir)
	if err != nil {
		t.Fatalf("expected RFC 1918 LAN lab profile to succeed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(res.RootDir, "LAB_ONLY_NOT_FOR_INTERNET.txt"))
	if err != nil || !strings.Contains(string(raw), "NO VALIDA INTERNET") {
		t.Fatalf("expected LAB_ONLY_NOT_FOR_INTERNET.txt marker, err=%v raw=%q", err, string(raw))
	}
}
