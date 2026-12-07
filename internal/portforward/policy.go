package portforward

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// Policy is the client authentication and destination allowlist a dynamic
// proxy (ModeSOCKS5 or ModeHTTPConnect) must carry. Start rejects a dynamic
// proxy without one, so a listener that lets a client choose its destination
// never opens unprotected.
//
// AllowTargets entries are "host" or "host:port", where host is a domain name,
// an IPv4 address, a bracketed IPv6 address, or a CIDR prefix. An entry without
// a port permits every port; an entry with a port permits only that port.
//
// DNS semantics: a domain entry matches the host name the client asked for,
// after case folding and trailing-dot removal. Resolution stays with the
// transport — the SSH server resolves a channel destination, and the local
// operating system resolves a remote forward's destination — so this package
// does not resolve names to test IP entries. A domain entry therefore trusts
// that name's resolution, while an IP or CIDR entry matches only a literal IP
// address the client requested. The exact, canonical address checked here is
// the address handed to the dialer, so a client cannot have one string checked
// and another dialed.
type Policy struct {
	Username string
	Password string
	// AllowTargets is the destination allowlist. It must name at least one
	// target unless AllowAll is set.
	AllowTargets []string
	// AllowAll disables the destination allowlist. It exists only for the
	// in-process, single-use browser proxy: a random loopback port with random
	// credentials whose purpose is to reach whatever the SSH host reaches. It is
	// never set from user configuration.
	AllowAll bool
}

// proxyPolicy is a validated Policy with its allowlist parsed once.
type proxyPolicy struct {
	username   string
	credential string
	allowAll   bool
	rules      []allowRule
}

// allowRule is one parsed allowlist entry. Exactly one of name, addr or prefix
// is set.
type allowRule struct {
	name   string
	addr   netip.Addr
	prefix netip.Prefix
	port   uint16 // zero permits every port
}

const maxAllowTargets = 256

// ValidatePolicy reports whether a dynamic proxy may start with this policy.
// It is exported so the settings UI can reject an incomplete rule before saving
// it, using the same rules Start enforces.
func ValidatePolicy(policy *Policy) error {
	_, err := compilePolicy(policy)
	return err
}

func compilePolicy(policy *Policy) (*proxyPolicy, error) {
	if policy == nil {
		return nil, errors.New("proxy policy is required")
	}
	username := strings.TrimSpace(policy.Username)
	if username == "" {
		return nil, errors.New("proxy authentication requires a user name")
	}
	if policy.Password == "" {
		return nil, errors.New("proxy authentication requires a credential")
	}
	if len(policy.AllowTargets) > maxAllowTargets {
		return nil, fmt.Errorf("proxy allowlist has more than %d entries", maxAllowTargets)
	}
	compiled := &proxyPolicy{username: username, credential: policy.Password, allowAll: policy.AllowAll}
	if compiled.allowAll {
		return compiled, nil
	}
	rules := make([]allowRule, 0, len(policy.AllowTargets))
	for _, entry := range policy.AllowTargets {
		rule, err := parseAllowTarget(entry)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	if len(rules) == 0 {
		return nil, errors.New("proxy allowlist requires at least one target")
	}
	compiled.rules = rules
	return compiled, nil
}

// authorize normalizes a client-requested destination and permits it only when
// an allowlist rule covers it. It returns the canonical host:port to dial.
func (policy *proxyPolicy) authorize(destination string) (string, error) {
	host, portText, err := net.SplitHostPort(destination)
	if err != nil || host == "" {
		return "", errors.New("proxy destination must be host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("proxy destination port must be 1-65535")
	}
	name, addr, isAddr, err := normalizeTargetHost(host)
	if err != nil {
		return "", err
	}
	canonicalHost := name
	if isAddr {
		canonicalHost = addr.String()
	}
	canonical := net.JoinHostPort(canonicalHost, strconv.Itoa(port))
	if policy.allowAll {
		return canonical, nil
	}
	for _, rule := range policy.rules {
		if rule.port != 0 && rule.port != uint16(port) {
			continue
		}
		switch {
		case isAddr && rule.addr.IsValid() && rule.addr == addr:
			return canonical, nil
		case isAddr && rule.prefix.IsValid() && rule.prefix.Contains(addr):
			return canonical, nil
		case !isAddr && rule.name != "" && rule.name == name:
			return canonical, nil
		}
	}
	return "", fmt.Errorf("proxy destination %s is not in the target allowlist", canonical)
}

// parseAllowTarget parses one "host" or "host:port" allowlist entry.
func parseAllowTarget(entry string) (allowRule, error) {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return allowRule{}, errors.New("proxy allowlist contains an empty target")
	}
	host, portText, hasPort, err := splitAllowHostPort(entry)
	if err != nil {
		return allowRule{}, err
	}
	var rule allowRule
	if hasPort {
		port, err := parseAllowPort(portText)
		if err != nil {
			return allowRule{}, fmt.Errorf("proxy allowlist target %q: %w", entry, err)
		}
		rule.port = port
	}
	if strings.Contains(host, "/") {
		prefix, err := netip.ParsePrefix(host)
		if err != nil {
			return allowRule{}, fmt.Errorf("proxy allowlist target %q: invalid network", entry)
		}
		rule.prefix = prefix.Masked()
		return rule, nil
	}
	name, addr, isAddr, err := normalizeTargetHost(host)
	if err != nil {
		return allowRule{}, fmt.Errorf("proxy allowlist target %q: %w", entry, err)
	}
	if isAddr {
		rule.addr = addr
	} else {
		rule.name = name
	}
	return rule, nil
}

func parseAllowPort(text string) (uint16, error) {
	if text == "" {
		return 0, errors.New("port is empty")
	}
	for index := range text {
		if text[index] < '0' || text[index] > '9' {
			return 0, errors.New("port must be 1-65535")
		}
	}
	port, err := strconv.Atoi(text)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("port must be 1-65535")
	}
	return uint16(port), nil
}

// splitAllowHostPort separates a domain, IPv4 or bracketed IPv6 host from an
// optional port. A bare IPv6 address (more than one colon) is a host with no
// port, so allowlist entries never need a port to write an address.
func splitAllowHostPort(entry string) (host, port string, hasPort bool, err error) {
	if strings.HasPrefix(entry, "[") {
		end := strings.IndexByte(entry, ']')
		if end < 0 {
			return "", "", false, errors.New("proxy allowlist target has an unterminated IPv6 address")
		}
		host = entry[1:end]
		rest := entry[end+1:]
		if rest == "" {
			return host, "", false, nil
		}
		if !strings.HasPrefix(rest, ":") {
			return "", "", false, errors.New("proxy allowlist target has an invalid port")
		}
		return host, rest[1:], true, nil
	}
	if strings.Count(entry, ":") > 1 {
		return entry, "", false, nil
	}
	if host, port, ok := strings.Cut(entry, ":"); ok {
		return host, port, true, nil
	}
	return entry, "", false, nil
}

// normalizeTargetHost canonicalizes a host name or IP literal. It returns
// isAddr true with the parsed address for an IP literal, and otherwise the
// lower-cased, trailing-dot-free domain name.
func normalizeTargetHost(host string) (name string, addr netip.Addr, isAddr bool, err error) {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "" {
		return "", netip.Addr{}, false, errors.New("proxy destination host is empty")
	}
	if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
		return "", parsed.Unmap(), true, nil
	}
	name, err = normalizeDomainName(host)
	if err != nil {
		return "", netip.Addr{}, false, err
	}
	return name, netip.Addr{}, false, nil
}

// normalizeDomainName keeps only the unambiguous ASCII form of a domain name.
// Rejecting anything else means two spellings a resolver might treat as the
// same name can never slip past a rule that matched only one of them.
func normalizeDomainName(host string) (string, error) {
	if strings.HasSuffix(host, ".") {
		host = strings.TrimSuffix(host, ".")
	}
	if host == "" || len(host) > 253 {
		return "", errors.New("proxy destination host is invalid")
	}
	lower := strings.ToLower(host)
	labels := strings.Split(lower, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return "", errors.New("proxy destination host is invalid")
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", errors.New("proxy destination host is invalid")
		}
		for index := range label {
			value := label[index]
			if value >= 'a' && value <= 'z' || value >= '0' && value <= '9' || value == '-' || value == '_' {
				continue
			}
			return "", errors.New("proxy destination host is invalid")
		}
	}
	return lower, nil
}
