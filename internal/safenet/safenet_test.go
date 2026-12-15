package safenet

import (
	"net"
	"net/http"
	"testing"
)

func TestIsForbiddenIP(t *testing.T) {
	forbidden := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.5.4",
		"192.168.1.10",
		"169.254.169.254",
		"0.0.0.0",
		"::",
		"fc00::1",
		"fe80::1",
		"224.0.0.1",
	}
	for _, s := range forbidden {
		ip := net.ParseIP(s)
		if !IsForbiddenIP(ip) {
			t.Errorf("expected IsForbiddenIP(%s) = true", s)
		}
	}
	if !IsForbiddenIP(nil) {
		t.Error("expected IsForbiddenIP(nil) = true")
	}

	allowed := []string{"1.1.1.1", "8.8.8.8", "104.16.0.1", "2606:4700:4700::1111"}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if IsForbiddenIP(ip) {
			t.Errorf("expected IsForbiddenIP(%s) = false", s)
		}
	}
}

func TestHostMatchesAllowlist(t *testing.T) {
	allowed := []string{"api.github.com", ".githubusercontent.com", "cdn.modrinth.com"}
	cases := []struct {
		host string
		want bool
	}{
		{"api.github.com", true},
		{"API.GITHUB.COM", true},
		{"objects.githubusercontent.com", true},
		{"githubusercontent.com", false},
		{"evilgithubusercontent.com", false},
		{"cdn.modrinth.com", true},
		{"evil.com", false},
	}
	for _, tc := range cases {
		if got := HostMatchesAllowlist(tc.host, allowed); got != tc.want {
			t.Errorf("HostMatchesAllowlist(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestValidateHTTPSURL(t *testing.T) {
	allowed := []string{"api.github.com", ".githubusercontent.com"}

	if _, err := ValidateHTTPSURL("https://api.github.com/repos/x/y", allowed); err != nil {
		t.Fatalf("expected valid HTTPS URL, got %v", err)
	}
	badURLs := []string{
		"",
		"http://api.github.com/repos/x/y",
		"file:///C:/Windows/win.ini",
		"https://user:pass@api.github.com/repos/x/y",
		"https://localhost/secret",
		"https://foo.localhost/secret",
		"https://127.0.0.1/secret",
		"https://192.168.1.1/admin",
		"https://169.254.169.254/latest/meta-data",
		"https://evil.com/payload.jar",
	}
	for _, u := range badURLs {
		if _, err := ValidateHTTPSURL(u, allowed); err == nil {
			t.Errorf("expected ValidateHTTPSURL(%q) to fail", u)
		}
	}
}

func TestCheckRedirectBlocksHTTPAndPrivateTargets(t *testing.T) {
	hook := CheckRedirect([]string{"cdn.modrinth.com"})

	reqOK, _ := http.NewRequest(http.MethodGet, "https://cdn.modrinth.com/data/x.jar", nil)
	if err := hook(reqOK, nil); err != nil {
		t.Fatalf("expected allowed redirect to pass, got %v", err)
	}

	reqHTTP, _ := http.NewRequest(http.MethodGet, "http://cdn.modrinth.com/data/x.jar", nil)
	if err := hook(reqHTTP, nil); err == nil {
		t.Fatal("expected HTTP downgrade redirect to be blocked")
	}

	reqSSRF, _ := http.NewRequest(http.MethodGet, "https://127.0.0.1/admin", nil)
	if err := hook(reqSSRF, nil); err == nil {
		t.Fatal("expected loopback redirect to be blocked")
	}

	tooMany := make([]*http.Request, 10)
	if err := hook(reqOK, tooMany); err == nil {
		t.Fatal("expected >=10 redirects to be blocked")
	}
}
