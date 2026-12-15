package network

import (
	"net"
	"testing"
)

func TestParseTailscaleStatusJSON(t *testing.T) {
	sample := []byte(`{
		"BackendState": "Running",
		"Self": {
			"HostName": "monarch-pc",
			"DNSName": "monarch-pc.tail91ab2.ts.net.",
			"TailscaleIPs": ["100.88.12.34", "fd7a:115c:a1e0::1"],
			"Online": true
		},
		"Peer": {
			"node-offline": {
				"HostName": "alex-laptop",
				"OS": "windows",
				"TailscaleIPs": ["100.88.12.99"],
				"Online": false,
				"Relay": "mia"
			},
			"node-online-relay": {
				"HostName": "sofia-phone",
				"OS": "android",
				"TailscaleIPs": ["100.88.12.55"],
				"Online": true,
				"Relay": "mia",
				"CurAddr": ""
			},
			"node-online-direct": {
				"HostName": "carlos-pc",
				"OS": "windows",
				"TailscaleIPs": ["100.88.12.40"],
				"Online": true,
				"Relay": "mia",
				"CurAddr": "181.10.20.30:41641"
			}
		}
	}`)

	st, err := ParseTailscaleStatusJSON(sample, 25565, 19132, true)
	if err != nil {
		t.Fatalf("ParseTailscaleStatusJSON failed: %v", err)
	}
	if !st.Installed || !st.Connected || st.StateLabel != "connected" {
		t.Fatalf("expected connected Tailscale status, got %+v", st)
	}
	if st.IP != "100.88.12.34" || st.JavaAddress != "100.88.12.34:25565" {
		t.Fatalf("unexpected Java IP/Address: ip=%q java=%q", st.IP, st.JavaAddress)
	}
	if st.MagicDNS != "monarch-pc.tail91ab2.ts.net" || st.MagicDNSAddress != "monarch-pc.tail91ab2.ts.net:25565" {
		t.Fatalf("unexpected MagicDNS: dns=%q addr=%q", st.MagicDNS, st.MagicDNSAddress)
	}
	if st.BedrockAddress != "100.88.12.34:19132" {
		t.Fatalf("expected Bedrock address 100.88.12.34:19132, got %q", st.BedrockAddress)
	}
	if len(st.Peers) != 3 {
		t.Fatalf("expected 3 peers, got %d", len(st.Peers))
	}
	// Online peers must come first (alphabetically: carlos-pc, sofia-phone, then offline alex-laptop)
	if st.Peers[0].Name != "carlos-pc" || !st.Peers[0].Online || st.Peers[0].Relay != "" {
		t.Fatalf("expected carlos-pc online direct first, got %+v", st.Peers[0])
	}
	if st.Peers[1].Name != "sofia-phone" || !st.Peers[1].Online || st.Peers[1].Relay != "mia" {
		t.Fatalf("expected sofia-phone online relay second, got %+v", st.Peers[1])
	}
	if st.Peers[2].Name != "alex-laptop" || st.Peers[2].Online {
		t.Fatalf("expected alex-laptop offline last, got %+v", st.Peers[2])
	}

	needsLogin, err := ParseTailscaleStatusJSON([]byte(`{"BackendState":"NeedsLogin"}`), 25565, 19132, false)
	if err != nil || needsLogin.Connected || needsLogin.StateLabel != "needs_login" {
		t.Fatalf("expected needs_login state, got %+v err=%v", needsLogin, err)
	}
}

func TestIsAddrListeningValidation(t *testing.T) {
	if IsAddrListening("not-an-ip", 25565) {
		t.Fatal("expected invalid IP to return false")
	}
	if IsAddrListening("127.0.0.1", 0) || IsAddrListening("127.0.0.1", 70000) {
		t.Fatal("expected out-of-range port to return false")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if !IsAddrListening("127.0.0.1", port) {
		_ = ln.Close()
		t.Fatalf("expected IsAddrListening(127.0.0.1, %d) to be true", port)
	}
	_ = ln.Close()
}

func TestAllowFirewallPortsRejectsPrivilegedPorts(t *testing.T) {
	if err := AllowFirewallPorts(445, 19132, false, ""); err == nil {
		t.Fatal("expected privileged port 445 to be rejected")
	}
	if err := AllowFirewallPorts(25565, 80, true, ""); err == nil {
		t.Fatal("expected privileged Bedrock port 80 to be rejected")
	}
}
