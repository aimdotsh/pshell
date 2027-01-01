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
	var optionPort uint16
	var result hostPaste
	endpoint := strings.TrimSpace(value)
	if prefix, rest, found := strings.Cut(endpoint, "://"); found {
		if prefix == "" {
			return hostPaste{}, false
		}
		result.scheme, endpoint = strings.ToLower(prefix), rest
	} else if split := strings.IndexFunc(endpoint, unicode.IsSpace); split >= 0 {
		result.scheme, endpoint = strings.ToLower(endpoint[:split]), strings.TrimSpace(endpoint[split:])
		if result.scheme == "ssh" {
			var ok bool
			endpoint, optionPort, ok = parseSSHHostArgs(endpoint)
			if !ok {
				return hostPaste{}, false
			}
		}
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
	if optionPort != 0 {
		if result.hasPort && result.port != optionPort {
			return hostPaste{}, false
		}
		result.port, result.hasPort = optionPort, true
	}
	return result, true
}

// Accept only one destination and the SSH options the form can represent.
func parseSSHHostArgs(command string) (string, uint16, bool) {
	var endpoint, login string
	var port uint16
	args := strings.Fields(command)
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch {
		case arg == "-l":
			if login != "" || len(args) == 0 || strings.HasPrefix(args[0], "-") {
				return "", 0, false
			}
			login, args = args[0], args[1:]
		case strings.HasPrefix(arg, "-p"):
			value := arg[2:]
			if value == "" && len(args) > 0 {
				value, args = args[0], args[1:]
			}
			number, err := strconv.ParseUint(value, 10, 16)
			if err != nil || number == 0 || port != 0 {
				return "", 0, false
			}
			port = uint16(number)
		case strings.HasPrefix(arg, "-") || endpoint != "":
			return "", 0, false
		default:
			endpoint = arg
		}
	}
	if login != "" {
		endpoint = login + "@" + endpoint
	}
	return endpoint, port, true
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

// endpointHost is the destination the paste names, inferred the way the host
// form infers one from a paste (hostPasteConnection, from the fresh dialog's
// SSH): the scheme names the protocol, a bare port names one by its number,
// and a port left out keeps the inferred protocol's default. The account is
// left out for Telnet, whose form does not take one from a paste.
func (paste hostPaste) endpointHost(current hostConnectionType) Host {
	connection := hostPasteConnection(paste, current)
	protocol, terminal := connection.protocol(), connection.terminal()
	port := paste.port
	if !paste.hasPort || port == 0 {
		port = Host{Protocol: protocol}.defaultPort()
	}
	user := paste.user
	if protocol == protocolTelnet {
		user = ""
	}
	return Host{Protocol: protocol, Terminal: terminal, Address: paste.address, User: user, Port: port}
}

// samePasteEndpoint reports whether the paste names the saved host, through the
// same destination rule the rest of the workbench applies (sameEndpoint) and
// the same target inference the form offer applies. A truly bare address — no
// scheme, no account and no explicit port — answers a host at the destination
// under any account: only the address itself was named, so any saved account
// there is a connection to it. A scheme, an account or a port names the whole
// destination, so those compare strictly.
func samePasteEndpoint(paste hostPaste, host Host) bool {
	candidate := paste.endpointHost(connectionSSH)
	if paste.bareAddress() {
		candidate.User = host.User
	}
	candidate.Address = canonicalEndpointAddress(candidate.Address)
	saved := host
	saved.Address = canonicalEndpointAddress(saved.Address)
	return sameEndpoint(candidate, saved)
}

// bareAddress reports whether the paste names an address alone, with no scheme,
// account or explicit port to narrow the destination.
func (paste hostPaste) bareAddress() bool {
	return paste.scheme == "" && paste.user == "" && !paste.hasPort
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

// hostPasteNamesEndpoint reports whether the pasted endpoint is one the name
// field should fill the form from. A name field holds a display name, so a
// plain word there is a name unless the text names an endpoint outright: a
// protocol, an account, a legal port, or an IP address. A plain name such as
// 生产服务器 — and a name carrying a port that is not one, such as 生产:主库 —
// stays a name.
func hostPasteNamesEndpoint(endpoint hostPaste) bool {
	if endpoint.scheme != "" || endpoint.user != "" || endpoint.port != 0 {
		return true
	}
	_, err := netip.ParseAddr(endpoint.address)
	return err == nil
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
