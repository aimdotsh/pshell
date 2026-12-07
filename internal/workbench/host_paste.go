package workbench

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

type hostPaste struct {
	scheme, user, address string
	// A zero port with hasPort set represents an invalid explicit port.
	port    uint16
	hasPort bool
}

func parseHostPaste(value string) (hostPaste, bool) {
	var result hostPaste
	endpoint := strings.TrimSpace(value)
	if prefix, rest, found := strings.Cut(endpoint, "://"); found {
		if prefix == "" {
			return hostPaste{}, false
		}
		result.scheme, endpoint = strings.ToLower(prefix), rest
	} else if split := strings.IndexFunc(endpoint, unicode.IsSpace); split >= 0 {
		result.scheme, endpoint = strings.ToLower(endpoint[:split]), strings.TrimSpace(endpoint[split:])
	}
	switch result.scheme {
	case "", "ssh", "telnet", "vnc", "rdp", "mosh":
	default:
		return hostPaste{}, false
	}
	if strings.ContainsAny(endpoint, "/?#") || strings.ContainsFunc(endpoint, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return hostPaste{}, false
	}
	if user, rest, found := strings.Cut(endpoint, "@"); found {
		if user == "" || strings.ContainsAny(user, ":[]") || strings.Contains(rest, "@") {
			return hostPaste{}, false
		}
		result.user, endpoint = user, rest
	}

	var port string
	switch {
	case strings.HasPrefix(endpoint, "["):
		address, suffix, found := strings.Cut(endpoint[1:], "]")
		if !found || !hostPasteIPv6(address) {
			return hostPaste{}, false
		}
		result.address = address
		port, result.hasPort = strings.CutPrefix(suffix, ":")
		if suffix != "" && !result.hasPort {
			return hostPaste{}, false
		}
	case hostPasteIPv6(endpoint):
		result.address = endpoint
	default:
		result.address, port, result.hasPort = strings.Cut(endpoint, ":")
		if strings.ContainsAny(port, ":[]") || !hostPasteHostname(result.address) {
			return hostPaste{}, false
		}
	}
	if number, err := strconv.ParseUint(port, 10, 16); err == nil {
		result.port = uint16(number)
	}
	return result, true
}

// displayText is the endpoint as a person reads it: user@host:port, with the
// port only when the endpoint named one.
func (paste hostPaste) displayText() string {
	address := paste.address
	if paste.hasPort && paste.port != 0 {
		address = net.JoinHostPort(address, strconv.Itoa(int(paste.port)))
	}
	if paste.user != "" {
		address = paste.user + "@" + address
	}
	return address
}

// isCompleteEndpoint reports whether the paste is something a host can be made
// from: an explicit port must be a legal one, not the placeholder a malformed
// number leaves behind.
func (paste hostPaste) isCompleteEndpoint() bool {
	return !paste.hasPort || paste.port != 0
}

// endpointHost is the destination the paste names: its scheme fills in the
// protocol, and a port left out is the default one of that protocol.
func (paste hostPaste) endpointHost() Host {
	protocol, terminal := protocolSSH, terminalSSH
	switch paste.scheme {
	case "telnet":
		protocol = protocolTelnet
	case "vnc":
		protocol = protocolVNC
	case "rdp":
		protocol = protocolRDP
	case "mosh":
		terminal = terminalMosh
	}
	port := paste.port
	if !paste.hasPort || port == 0 {
		port = Host{Protocol: protocol}.defaultPort()
	}
	return Host{Protocol: protocol, Terminal: terminal, Address: paste.address, User: paste.user, Port: port}
}

// samePasteEndpoint reports whether the paste names the saved host, through the
// same destination rule the rest of the workbench applies (sameEndpoint).
func samePasteEndpoint(paste hostPaste, host Host) bool {
	candidate := paste.endpointHost()
	candidate.Address = canonicalEndpointAddress(candidate.Address)
	saved := host
	saved.Address = canonicalEndpointAddress(saved.Address)
	return sameEndpoint(candidate, saved)
}

// canonicalEndpointAddress folds an address into the form comparisons see as
// equal: an IPv6 address whatever of its writings it was typed in, a host name
// case-insensitively.
func canonicalEndpointAddress(address string) string {
	if parsed, err := netip.ParseAddr(strings.Trim(address, "[]")); err == nil {
		return parsed.String()
	}
	return strings.ToLower(address)
}

func hostPasteIPv6(value string) bool {
	address, err := netip.ParseAddr(value)
	return err == nil && address.Is6()
}

func hostPasteHostname(value string) bool {
	for _, label := range strings.Split(strings.TrimSuffix(value, "."), ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
				return false
			}
		}
	}
	return true
}
