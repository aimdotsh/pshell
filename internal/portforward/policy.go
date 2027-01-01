package portforward

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

type proxyPolicy struct {
	auth  *proxyAuth
	rules []targetRule
}

type proxyAuth struct {
	username, password [sha256.Size]byte
}

func (a *proxyAuth) matches(username, password []byte) bool {
	u, p := sha256.Sum256(username), sha256.Sum256(password)
	return subtle.ConstantTimeCompare(u[:], a.username[:])&subtle.ConstantTimeCompare(p[:], a.password[:]) == 1
}

type targetRule struct {
	prefix   netip.Prefix
	name     string
	wildcard bool
	port     string
}

// InvalidTargetEntry returns the first invalid entry's one-based index, or zero.
func InvalidTargetEntry(entries []string) int {
	for i, entry := range entries {
		if _, ok := parseTargetRule(entry); !ok {
			return i + 1
		}
	}
	return 0
}

func (f *proxyPolicy) configureProxy(c Config) error {
	if c.ProxyUsername != "" || c.ProxyPassword != "" {
		if c.ProxyUsername == "" || c.ProxyPassword == "" {
			return errors.New("portforward: proxy username and password must both be set")
		}
		if c.Mode == ModeSOCKS5 && (len(c.ProxyUsername) > 255 || len(c.ProxyPassword) > 255) {
			return errors.New("portforward: SOCKS5 credentials exceed 255 bytes per field")
		}
		if c.Mode == ModeHTTPConnect && strings.Contains(c.ProxyUsername, ":") {
			return errors.New("portforward: Basic username cannot contain a colon")
		}
		f.auth = &proxyAuth{sha256.Sum256([]byte(c.ProxyUsername)), sha256.Sum256([]byte(c.ProxyPassword))}
	}
	for i, entry := range c.TargetAllowlist {
		rule, ok := parseTargetRule(entry)
		if !ok {
			return fmt.Errorf("portforward: invalid target allowlist entry %d", i+1)
		}
		f.rules = append(f.rules, rule)
	}
	return nil
}

// A port follows the entire rule (10.0.0.0/8:22). IPv6 literals and
// prefixes require brackets with a port ([fd00::/8]:22), otherwise none.
func parseTargetRule(entry string) (targetRule, bool) {
	var rule targetRule
	host := entry
	if strings.HasPrefix(entry, "[") || strings.Count(entry, ":") == 1 {
		h, p, err := net.SplitHostPort(entry)
		port, e := strconv.ParseUint(p, 10, 16)
		if err != nil || e != nil || port == 0 || (entry[0] == '[' && !strings.Contains(h, ":")) {
			return rule, false
		}
		host, rule.port = h, strconv.Itoa(int(port))
	}
	if prefix, err := netip.ParsePrefix(host); err == nil {
		rule.prefix = prefix
		return rule, true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		rule.prefix = netip.PrefixFrom(ip, ip.BitLen())
		return rule, ip.Zone() == ""
	}
	name, wild := strings.CutPrefix(host, "*.")
	rule.name, rule.wildcard = normalizedHostname(name), wild
	return rule, rule.name != ""
}

func normalizedHostname(host string) string {
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 || strings.Trim(host, "0123456789.") == "" {
		return ""
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return ""
			}
		}
	}
	return strings.ToLower(host)
}

// Match only the supplied destination. No DNS lookup is made here, so a
// permitted hostname can still resolve to any IP (including DNS rebinding).
func (f *proxyPolicy) allowsTarget(destination string) bool {
	if len(f.rules) == 0 {
		return true
	}
	host, p, err := net.SplitHostPort(destination)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	var name string
	if err != nil {
		name = normalizedHostname(host)
		if name == "" {
			return false
		}
	}
	for _, r := range f.rules {
		if r.port != "" && r.port != p {
			continue
		}
		if ip.IsValid() {
			if r.prefix.Contains(ip) {
				return true
			}
		} else if r.wildcard && strings.HasSuffix(name, "."+r.name) || !r.wildcard && name == r.name {
			return true
		}
	}
	return false
}
