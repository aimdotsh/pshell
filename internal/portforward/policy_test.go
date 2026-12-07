package portforward

import (
	"strings"
	"testing"
)

func TestValidatePolicy(t *testing.T) {
	tests := []struct {
		name    string
		policy  *Policy
		wantErr string
	}{
		{name: "missing policy", policy: nil, wantErr: "required"},
		{name: "missing user", policy: &Policy{Password: "secret", AllowTargets: []string{"example.com"}}, wantErr: "user name"},
		{name: "missing secret", policy: &Policy{Username: "proxy", AllowTargets: []string{"example.com"}}, wantErr: "credential"},
		{name: "missing allowlist", policy: &Policy{Username: "proxy", Password: "secret"}, wantErr: "at least one"},
		{name: "empty allowlist entry", policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{" "}}, wantErr: "empty target"},
		{name: "invalid host", policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"bad host"}}, wantErr: "invalid"},
		{name: "invalid port", policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"example.com:0"}}, wantErr: "1-65535"},
		{name: "invalid network", policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"10.0.0.0/33"}}, wantErr: "invalid network"},
		{name: "valid mixed", policy: &Policy{Username: "proxy", Password: "secret", AllowTargets: []string{"example.com", "example.com:443", "10.0.0.0/8", "10.0.0.0/8:8443", "[2001:db8::1]:22", "2001:db8::/32"}}},
		{name: "allow all", policy: &Policy{Username: "proxy", Password: "secret", AllowAll: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidatePolicy(test.policy)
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
	policy := testCompiledPolicy(t,
		"Example.COM.",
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
		{name: "domain case and trailing dot", destination: "EXAMPLE.com.:80", want: "example.com:80", allowed: true},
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

func TestPolicyDomainRulesDoNotMatchLiteralAddresses(t *testing.T) {
	policy := testCompiledPolicy(t, "example.com")
	if _, err := policy.authorize("192.0.2.10:80"); err == nil {
		t.Fatal("a domain rule authorized an unrelated literal address")
	}
	ipPolicy := testCompiledPolicy(t, "192.0.2.0/24")
	if _, err := policyAuthorizeName(ipPolicy, "example.com:80"); err == nil {
		t.Fatal("an IP rule authorized a domain name it never resolved")
	}
}

func policyAuthorizeName(policy *proxyPolicy, destination string) (string, error) {
	return policy.authorize(destination)
}
