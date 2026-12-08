package portforward

import (
	"strings"
	"testing"
)

func TestValidatePolicy(t *testing.T) {
	long := strings.Repeat("a", 255)
	tooLong := strings.Repeat("a", 256)
	tests := []struct {
		name    string
		mode    Mode
		policy  *Policy
		wantErr string
	}{
		{name: "missing policy", mode: ModeSOCKS5, policy: nil, wantErr: "required"},
		{name: "missing user", mode: ModeSOCKS5, policy: &Policy{Password: "secret", AllowTargets: []string{"example.com"}}, wantErr: "user name"},
		{name: "missing secret", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", AllowTargets: []string{"example.com"}}, wantErr: "credential"},
		{name: "missing allowlist", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret"}, wantErr: "at least one"},
		{name: "empty allowlist entry", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{" "}}, wantErr: "empty target"},
		{name: "invalid host", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"bad host"}}, wantErr: "invalid"},
		{name: "invalid port", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"example.com:0"}}, wantErr: "1-65535"},
		{name: "invalid network", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"10.0.0.0/33"}}, wantErr: "invalid network"},
		{name: "valid mixed", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"example.com", "example.com:443", "10.0.0.0/8", "10.0.0.0/8:8443", "[2001:db8::1]:22", "2001:db8::/32"}}},
		{name: "allow all", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret", allowAll: true}},
		{name: "SOCKS5 user at the limit", mode: ModeSOCKS5, policy: &Policy{Username: long, Password: long, AllowTargets: []string{"example.com"}}},
		{name: "SOCKS5 user over the limit", mode: ModeSOCKS5, policy: &Policy{Username: tooLong, Password: "secret", AllowTargets: []string{"example.com"}}, wantErr: "at most 255 bytes"},
		{name: "SOCKS5 secret over the limit", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: tooLong, AllowTargets: []string{"example.com"}}, wantErr: "at most 255 bytes"},
		{name: "HTTP user with a colon", mode: ModeHTTPConnect, policy: &Policy{Username: "pro:xy", Password: "secret", AllowTargets: []string{"example.com"}}, wantErr: "colon"},
		{name: "HTTP user at the limit", mode: ModeHTTPConnect, policy: &Policy{Username: long, Password: long, AllowTargets: []string{"example.com"}}},
		{name: "anonymous SOCKS5", mode: ModeSOCKS5, policy: BrowserPolicy()},
		{name: "anonymous with credentials", mode: ModeSOCKS5, policy: &Policy{Username: "proxy", Password: "secret", allowAll: true, allowAnonymous: true}, wantErr: "no credentials"},
		{name: "anonymous HTTP CONNECT", mode: ModeHTTPConnect, policy: BrowserPolicy(), wantErr: "only allowed for SOCKS5"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidatePolicy(test.mode, test.policy)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidatePolicy() = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("ValidatePolicy() = %v, want containing %q", err, test.wantErr)
			}
		})
	}
}

func TestPolicyAuthorizeNormalizesTargets(t *testing.T) {
	policy := testCompiledPolicy(t, ModeSOCKS5,
		"Example.COM",
		"example.com:443",
		"10.0.0.0/8",
		"10.0.0.0/8:8443",
		"[2001:db8::1]:22",
		"2001:db8::/32",
		"::ffff:127.0.0.1",
	)
	tests := []struct {
		name        string
		destination string
		want        string
		allowed     bool
	}{
		{name: "domain case", destination: "EXAMPLE.com:80", want: "example.com:80", allowed: true},
		{name: "domain port rule", destination: "example.com:443", want: "example.com:443", allowed: true},
		{name: "IPv4 in network", destination: "10.20.30.40:22", want: "10.20.30.40:22", allowed: true},
		{name: "IPv4 network port rule", destination: "10.20.30.40:8443", want: "10.20.30.40:8443", allowed: true},
		{name: "IPv4 outside network", destination: "192.168.1.1:22", allowed: false},
		{name: "IPv6 exact", destination: "[2001:db8::1]:22", want: "[2001:db8::1]:22", allowed: true},
		{name: "IPv6 in network", destination: "[2001:db8::2]:22", want: "[2001:db8::2]:22", allowed: true},
		{name: "IPv6 outside network", destination: "[2001:db9::1]:22", allowed: false},
		{name: "IPv4-mapped IPv6 unmaps", destination: "[::ffff:127.0.0.1]:80", want: "127.0.0.1:80", allowed: true},
		{name: "invalid port", destination: "example.com:0", allowed: false},
		{name: "invalid host", destination: "bad host:80", allowed: false},
		{name: "missing port", destination: "example.com", allowed: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := policy.authorize(test.destination)
			if test.allowed {
				if err != nil || got != test.want {
					t.Fatalf("authorize(%q) = %q, %v; want %q", test.destination, got, err, test.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("authorize(%q) = %q, want a rejection", test.destination, got)
			}
		})
	}
}

func TestPolicyKeepsTheAbsoluteNameOfADomain(t *testing.T) {
	policy := testCompiledPolicy(t, ModeSOCKS5, "service.example")
	got, err := policy.authorize("service.example.:443")
	if err != nil {
		t.Fatalf("authorize() = %v", err)
	}
	if got != "service.example.:443" {
		t.Fatalf("authorize() = %q, want the absolute name", got)
	}
	relative, err := policy.authorize("service.example:443")
	if err != nil {
		t.Fatalf("authorize() = %v", err)
	}
	if relative != "service.example:443" {
		t.Fatalf("authorize() = %q, want the relative name", relative)
	}
}

func TestPolicyAbsoluteRuleNeedsAnAbsoluteTarget(t *testing.T) {
	policy := testCompiledPolicy(t, ModeSOCKS5, "service.example.")
	if _, err := policy.authorize("service.example:443"); err == nil {
		t.Fatal("an absolute rule authorized a relative name")
	}
	if _, err := policy.authorize("service.example.:443"); err != nil {
		t.Fatalf("an absolute rule refused an absolute name: %v", err)
	}
}

func TestPolicyDomainRulesDoNotMatchLiteralAddresses(t *testing.T) {
	policy := testCompiledPolicy(t, ModeSOCKS5, "example.com")
	if _, err := policy.authorize("192.0.2.10:80"); err == nil {
		t.Fatal("a domain rule authorized an unrelated literal address")
	}
	ipPolicy := testCompiledPolicy(t, ModeSOCKS5, "192.0.2.0/24")
	if _, err := ipPolicy.authorize("example.com:80"); err == nil {
		t.Fatal("an IP rule authorized a domain name it never resolved")
	}
}

func TestHTTPConnectCredentialMustFitTheAuthenticationHeader(t *testing.T) {
	limit := HTTPConnectCredentialLimit()
	// "user:secret" encodes to 4*ceil((6+n)/3) Base64 bytes; the longest
	// secret fills the header exactly.
	atLimit := strings.Repeat("a", (limit/4)*3-6)
	if err := ValidatePolicy(ModeHTTPConnect, &Policy{Username: "proxy", Password: atLimit, AllowTargets: []string{"example.com"}}); err != nil {
		t.Fatalf("a credential that fits the header was refused: %v", err)
	}
	over := atLimit + "a" // one byte more encodes past the limit
	if err := ValidatePolicy(ModeHTTPConnect, &Policy{Username: "proxy", Password: over, AllowTargets: []string{"example.com"}}); err == nil {
		t.Fatal("a credential that cannot fit the header was accepted")
	} else if !strings.Contains(err.Error(), "header") {
		t.Fatalf("error = %v, want a header explanation", err)
	}
}
