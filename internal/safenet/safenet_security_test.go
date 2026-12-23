// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package safenet

import (
	"net"
	"net/http"
	"net/url"
	"testing"
)

func TestIsForbiddenIPComprehensive(t *testing.T) {
	forbidden := []string{
		"0.0.0.0",
		"0.0.0.1",
		"10.0.0.1",
		"100.64.0.0",
		"100.64.0.1",
		"100.100.100.200",
		"100.127.255.254",
		"127.0.0.1",
		"169.254.169.254",
		"172.16.0.1",
		"192.0.2.1",
		"192.168.1.1",
		"198.18.0.1",
		"198.51.100.1",
		"203.0.113.1",
		"224.0.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"::",
		"::1",
		"::ffff:127.0.0.1",
		"::ffff:100.64.0.1",
		"64:ff9b::127.0.0.1",
		"64:ff9b::169.254.169.254",
		"2001:db8::1",
		"fc00::1",
		"fd12:3456::1",
		"fe80::1",
		"ff02::1",
	}
	for _, s := range forbidden {
		ip := net.ParseIP(s)
		if !IsForbiddenIP(ip) {
			t.Fatalf("expected IP %s to be forbidden", s)
		}
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"100.63.255.255",
		"100.128.0.0",
		"2606:4700:4700::1111",
		"2001:4860:4860::8888",
	}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if IsForbiddenIP(ip) {
			t.Fatalf("expected public IP %s to be allowed", s)
		}
	}
}

func TestValidateHTTPSURLCGNATZoneAndRedirect(t *testing.T) {
	allowed := []string{"api.example.com", ".cdn.example.com"}

	for _, bad := range []string{
		"https://100.64.0.1/secret",
		"https://[fe80::1%25eth0]/secret",
		"https://[64:ff9b::127.0.0.1]/secret",
		"https://user:pass@api.example.com/",
		"http://api.example.com/",
		"https://evil.example.org/",
	} {
		if _, err := ValidateHTTPSURL(bad, allowed); err == nil {
			t.Fatalf("expected URL %q to be rejected", bad)
		}
	}
	if _, err := ValidateHTTPSURL("https://sub.cdn.example.com/file.jar", allowed); err != nil {
		t.Fatalf("expected valid allowlisted subdomain, got %v", err)
	}

	hook := CheckRedirect(allowed)
	uBad, _ := url.Parse("https://100.64.0.5/hook")
	if err := hook(&http.Request{URL: uBad}, []*http.Request{{}}); err == nil {
		t.Fatal("expected redirect to CGNAT IP to be blocked")
	}
	uOK, _ := url.Parse("https://api.example.com/next")
	if err := hook(&http.Request{URL: uOK}, []*http.Request{{}}); err != nil {
		t.Fatalf("expected allowed redirect to pass, got %v", err)
	}
}
