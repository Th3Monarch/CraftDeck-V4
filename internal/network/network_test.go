package network

import (
	"crypto/rand"
	"crypto/rsa"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestSelectPlayitReleaseAsset(t *testing.T) {
	// Mirrors real playit-cloud/playit-agent v2.1.0 alphabetical GitHub Releases ordering
	assets := []githubReleaseAsset{
		{Name: "playit-gui-windows-x86_64-signed.exe", BrowserDownloadURL: "https://example.com/gui.exe", Size: 11700000},
		{Name: "playit-linux-aarch64", BrowserDownloadURL: "https://example.com/linux-arm64", Size: 6500000},
		{Name: "playit-linux-amd64", BrowserDownloadURL: "https://example.com/linux-amd64", Size: 6800000},
		{Name: "playit-tray-windows-x86_64.exe", BrowserDownloadURL: "https://example.com/tray.exe", Size: 4000000},
		{Name: "playit-windows-x86-signed.exe", BrowserDownloadURL: "https://example.com/win-x86.exe", Size: 7400000},
		{Name: "playit-windows-x86_64-signed.exe", BrowserDownloadURL: "https://example.com/win-x64-cli.exe", Size: 7900000},
		{Name: "playit-windows-x86_64.msi", BrowserDownloadURL: "https://example.com/win-x64.msi", Size: 12000000},
		{Name: "playitd-windows-x86_64-signed.exe", BrowserDownloadURL: "https://example.com/playitd.exe", Size: 7800000},
	}

	name, url := SelectPlayitReleaseAsset(assets, "windows", "amd64")
	if name != "playit-windows-x86_64-signed.exe" || url != "https://example.com/win-x64-cli.exe" {
		t.Fatalf("expected Windows CLI binary, got name=%q url=%q", name, url)
	}

	name32, _ := SelectPlayitReleaseAsset(assets, "windows", "386")
	if name32 != "playit-windows-x86-signed.exe" {
		t.Fatalf("expected Windows x86 CLI binary, got %q", name32)
	}

	nameLin, _ := SelectPlayitReleaseAsset(assets, "linux", "amd64")
	if nameLin != "playit-linux-amd64" {
		t.Fatalf("expected Linux amd64 CLI binary, got %q", nameLin)
	}

	// Unsigned Windows .exe MUST be rejected when no -signed.exe is present
	unsignedOnly := []githubReleaseAsset{
		{Name: "playit-windows-x86_64.exe", BrowserDownloadURL: "https://example.com/unsigned.exe", Size: 7800000},
	}
	if uName, uURL := SelectPlayitReleaseAsset(unsignedOnly, "windows", "amd64"); uName != "" || uURL != "" {
		t.Fatalf("expected unsigned Windows binary to be rejected, got name=%q url=%q", uName, uURL)
	}
}

func TestVerifyPinggyHostKeyRejectsUnknownKey(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyPinggyHostKey("free.pinggy.io:443", nil, pub); err == nil {
		t.Fatal("expected random MITM host key to be rejected")
	}
	if err := verifyPinggyHostKey("free.pinggy.io:443", nil, nil); err == nil {
		t.Fatal("expected nil host key to be rejected")
	}
}

func TestPinggyForwardConnPropagatesLocalClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	// Accept one local connection and immediately close it without writing, simulating MC server close.
	go func() {
		c, aerr := ln.Accept()
		if aerr == nil {
			_ = c.Close()
		}
	}()

	remoteClient, remoteServer := net.Pipe()
	defer remoteClient.Close()

	agent := NewPinggyAgent(nil)
	done := make(chan struct{})
	go func() {
		agent.forwardConn(remoteServer, ln.Addr().String())
		close(done)
	}()

	// Even though remoteClient never sends EOF, forwardConn must unblock & close remoteServer promptly.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("forwardConn leaked goroutine / did not propagate localConn close to remoteConn")
	}

	buf := make([]byte, 8)
	_ = remoteClient.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if _, rerr := remoteClient.Read(buf); rerr != io.EOF {
		t.Logf("remoteClient read returned %v (expected close/EOF)", rerr)
	}
}

func TestStripANSIAndParsePlayitLine(t *testing.T) {
	coloredClaim := "\x1b[32mVisit link to setup:\x1b[0m https://playit.gg/claim/a1b2c3d4e5"
	claim, pub, hint, running := ParsePlayitLine(coloredClaim)
	if claim != "https://playit.gg/claim/a1b2c3d4e5" || pub != "" || hint != "" || running {
		t.Fatalf("unexpected claim parse: claim=%q pub=%q hint=%q running=%v", claim, pub, hint, running)
	}

	claimMC, pubMC, _, _ := ParsePlayitLine("Setup your tunnel at https://playit.gg/mc/xyz_123")
	if claimMC != "https://playit.gg/mc/xyz_123" || pubMC != "" {
		t.Fatalf("expected /mc/ claim URL without false public host, got claim=%q pub=%q", claimMC, pubMC)
	}

	_, pubJoinMC, _, _ := ParsePlayitLine("minecraft-java => cool-dragon.gl.joinmc.link => 127.0.0.1:25565")
	if pubJoinMC != "cool-dragon.gl.joinmc.link" {
		t.Fatalf("expected joinmc.link host, got %q", pubJoinMC)
	}

	_, pubPly, _, _ := ParsePlayitLine("\x1b[1m147-185-221-19.gl.at.ply.gg:48213\x1b[0m -> 127.0.0.1:25565")
	if pubPly != "147-185-221-19.gl.at.ply.gg:48213" {
		t.Fatalf("expected ply.gg host:port, got %q", pubPly)
	}

	// Real playit v2.1.0 TLS UnknownIssuer error must NOT be mistaken for a public host and must produce TLS hint
	_, pubAPI, tlsHint, _ := ParsePlayitLine(`ERROR playit_api_client::http_client: url: "https://api.playit.gg/v1/agents/rundata", error: InvalidCertificate(UnknownIssuer)`)
	if pubAPI != "" {
		t.Fatalf("api.playit.gg must not be parsed as public tunnel address, got %q", pubAPI)
	}
	if !strings.Contains(strings.ToLower(tlsHint), "tls") {
		t.Fatalf("expected TLS certificate hint, got %q", tlsHint)
	}

	_, _, secretHint, _ := ParsePlayitLine("secret key rejected or expired by server")
	if !strings.Contains(strings.ToLower(secretHint), "playit.toml") {
		t.Fatalf("expected secret reset hint, got %q", secretHint)
	}
}

func TestParsePinggyLines(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"│tcp://ojbsb-2800-620-246-d50.run.pinggy-free.link:45385│", "ojbsb-2800-620-246-d50.run.pinggy-free.link:45385"},
		{"Your tunnel is ready: tcp://rnkqa-185-10-20-30.a.free.pinggy.link:38941", "rnkqa-185-10-20-30.a.free.pinggy.link:38941"},
		{"\x1b[36mfoo.a.pinggy.io:12345\x1b[0m", "foo.a.pinggy.io:12345"},
		{"unrelated log line", ""},
	}
	for _, tc := range cases {
		if got := ParsePinggyLine(tc.in); got != tc.want {
			t.Errorf("ParsePinggyLine(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsPortListening(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if !IsPortListening(port) {
		_ = ln.Close()
		t.Fatalf("expected IsPortListening(%d) to be true while listener is open", port)
	}
	_ = ln.Close()
	if IsPortListening(port) {
		t.Fatalf("expected IsPortListening(%d) to be false after listener closes", port)
	}
}

func TestClassifyVirtualInterface(t *testing.T) {
	cases := []struct {
		iface string
		ip    string
		want  string
	}{
		{"Tailscale", "100.88.12.34", "Tailscale"},
		{"Tailscale", "169.254.83.107", ""},
		{"Ethernet 4", "100.100.5.9", "Tailscale"},
		{"ZeroTier One [abc123]", "10.147.20.5", "ZeroTier"},
		{"Radmin VPN", "26.14.88.101", "Radmin VPN"},
		{"Hamachi", "25.44.12.9", "Hamachi"},
		{"Wi-Fi", "192.168.1.42", ""},
		{"Loopback", "127.0.0.1", ""},
	}
	for _, tc := range cases {
		got := ClassifyVirtualInterface(tc.iface, net.ParseIP(tc.ip))
		if got != tc.want {
			t.Errorf("ClassifyVirtualInterface(%q, %q) = %q, want %q", tc.iface, tc.ip, got, tc.want)
		}
	}
}

func TestLivePinggyPureGoTunnel(t *testing.T) {
	if os.Getenv("LIVE_API_TEST") != "1" {
		t.Skip("set LIVE_API_TEST=1 to run live pure-Go Pinggy.io SSH tunnel test")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	agent := NewPinggyAgent(nil)
	if err := agent.Start("test-id", "TestServer", port); err != nil {
		t.Fatalf("PinggyAgent.Start failed: %v", err)
	}
	defer agent.Stop()

	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		st := agent.Status()
		if st.PublicAddress != "" {
			if !st.ServerListening {
				t.Fatalf("expected ServerListening=true for active local port %d", port)
			}
			t.Logf("OK pinggy pure-Go | public=%s | listening=%v", st.PublicAddress, st.ServerListening)
			return
		}
		if !st.Running {
			t.Fatalf("Pinggy tunnel stopped early: msg=%q logs=%v", st.StatusMessage, st.RecentLogs)
		}
		time.Sleep(250 * time.Millisecond)
	}
	st := agent.Status()
	t.Fatalf("timed out waiting for Pinggy public address; msg=%q logs=%v", st.StatusMessage, st.RecentLogs)
}
