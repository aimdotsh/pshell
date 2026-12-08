package portforward

import (
	"encoding/base64"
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
// A domain entry may end in a dot. That dot means the absolute name: the
// resolver must not try the search domains of the machine that resolves it. A
// target that asked for the absolute name only matches an absolute entry, so
// "service.example." is never answered by "service.example" plus a search
// domain, and the other way round. Matching compares the normalized name —
// case-folded, one trailing dot removed on both sides; dialing keeps the root
// label the client asked for, so the name the policy checked is the name the
// dialer receives.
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
	// target.
	AllowTargets []string
	// allowAll disables the destination allowlist and allowAnonymous drops the
	// client authentication. Neither is set from user configuration: they
	// belong to the browser's private listener, which BrowserPolicy builds.
	allowAll       bool
	allowAnonymous bool
}

// BrowserPolicy is the policy of the in-process browser proxy: a random
// loopback listener that reaches whatever the SSH host can reach, and asks for
// no credential, because Chromium speaks SOCKS5 without one and refuses a
// proxy that asks for it. It is the only policy that skips authentication or
// the destination allowlist, and it exists only for the browser this program
// launches.
func BrowserPolicy() *Policy {
	return &Policy{allowAll: true, allowAnonymous: true}
}

// proxyPolicy is a validated Policy with its allowlist parsed once.
type proxyPolicy struct {
	username   string
	credential string
	anonymous  bool
	allowAll   bool
	rules      []allowRule
}

// allowRule is one parsed allowlist entry. Exactly one of name, addr or prefix
// is set.
type allowRule struct {
	name     string
	absolute bool
	addr     netip.Addr
	prefix   netip.Prefix
	port     uint16 // zero permits every port
}

const maxAllowTargets = 256

// httpConnectCredentialLimit is the Base64 room the Proxy-Authorization line
// leaves for "user:secret" inside one httpConnectBufferSize-sized request
// header line.
const httpConnectCredentialLimit = httpConnectBufferSize - 32

// HTTPConnectCredentialLimit is the Base64 room one HTTP CONNECT
// authentication header leaves for the encoded "user:secret".
func HTTPConnectCredentialLimit() int { return httpConnectCredentialLimit }

// socks5CredentialLimit is the longest user name or secret a SOCKS5 client can
// carry: RFC 1929 counts them in one byte.
const socks5CredentialLimit = 255

// Socks5CredentialLimit is the longest user name or secret a SOCKS5 client can
// carry, in bytes.
func Socks5CredentialLimit() int { return socks5CredentialLimit }

// ValidatePolicy reports whether a dynamic proxy of this mode may start with
// this policy. It is exported so the settings UI can reject an incomplete rule
// before saving it, using the same rules Start enforces.
func ValidatePolicy(mode Mode, policy *Policy) error {
	_, err := compilePolicy(mode, policy)
	return err
}

func compilePolicy(mode Mode, policy *Policy) (*proxyPolicy, error) {
	if policy == nil {
		return nil, errors.New("proxy policy is required")
	}
	if policy.allowAnonymous {
		if mode != ModeSOCKS5 {
			return nil, errors.New("an anonymous proxy is only allowed for SOCKS5")
		}
		if policy.Username != "" || policy.Password != "" {
			return nil, errors.New("an anonymous proxy carries no credentials")
		}
		compiled, err := compileAllowlist(policy)
		if err != nil {
			return nil, err
		}
		compiled.anonymous = true
		return compiled, nil
	}
	username := strings.TrimSpace(policy.Username)
	if username == "" {
		return nil, errors.New("proxy authentication requires a user name")
	}
	if policy.Password == "" {
		return nil, errors.New("proxy authentication requires a credential")
	}
	if err := validateCredentials(mode, username, policy.Password); err != nil {
		return nil, err
	}
	compiled, err := compileAllowlist(policy)
	if err != nil {
		return nil, err
	}
	compiled.username, compiled.credential = username, policy.Password
	return compiled, nil
}

// validateCredentials rejects the credentials the protocol cannot carry: a
// SOCKS5 client counts them in one byte, an HTTP Basic client sends the user
// name before the first colon, and the Basic header has to fit in one
// httpConnectBufferSize-sized request line, or every well-formed
// authentication would be refused as an oversized header.
func validateCredentials(mode Mode, username, credential string) error {
	switch mode {
	case ModeSOCKS5:
		if len(username) > socks5CredentialLimit {
			return fmt.Errorf("the proxy user name must be at most %d bytes", socks5CredentialLimit)
		}
		if len(credential) > socks5CredentialLimit {
			return fmt.Errorf("the proxy secret must be at most %d bytes", socks5CredentialLimit)
		}
	case ModeHTTPConnect:
		if strings.Contains(username, ":") {
			return errors.New("the proxy user name must not contain a colon")
		}
		if strings.ContainsAny(username, "\r\n") || strings.ContainsAny(credential, "\r\n") {
			return errors.New("the proxy credentials must not contain a line break")
		}
		encoded := base64.StdEncoding.EncodedLen(len(username) + 1 + len(credential))
		if encoded > httpConnectCredentialLimit {
			return fmt.Errorf("the proxy credentials must fit in an HTTP CONNECT authentication header: at most %d bytes", httpConnectCredentialLimit)
		}
	}
	return nil
}

func compileAllowlist(policy *Policy) (*proxyPolicy, error) {
	if len(policy.AllowTargets) > maxAllowTargets {
		return nil, fmt.Errorf("proxy allowlist has more than %d entries", maxAllowTargets)
	}
	compiled := &proxyPolicy{allowAll: policy.allowAll}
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
	name, addr, isAddr, absolute, err := normalizeTargetHost(host)
	if err != nil {
		return "", err
	}
	canonicalHost := name
	if isAddr {
		canonicalHost = addr.String()
	} else if absolute {
		canonicalHost = name + "."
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
		case !isAddr && rule.name != "" && rule.name == name && (!rule.absolute || absolute):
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
	name, addr, isAddr, absolute, err := normalizeTargetHost(host)
	if err != nil {
		return allowRule{}, fmt.Errorf("proxy allowlist target %q: %w", entry, err)
	}
	if isAddr {
		rule.addr = addr
	} else {
		rule.name, rule.absolute = name, absolute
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
// lower-cased, trailing-dot-free domain name and whether the client asked for
// the absolute name.
func normalizeTargetHost(host string) (name string, addr netip.Addr, isAddr bool, absolute bool, err error) {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "" {
		return "", netip.Addr{}, false, false, errors.New("proxy destination host is empty")
	}
	if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
		return "", parsed.Unmap(), true, false, nil
	}
	absolute = strings.HasSuffix(host, ".")
	name, err = normalizeDomainName(host)
	if err != nil {
		return "", netip.Addr{}, false, false, err
	}
	return name, netip.Addr{}, false, absolute, nil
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
