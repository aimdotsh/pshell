package workbench

import (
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
