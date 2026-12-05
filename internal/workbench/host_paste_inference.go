package workbench

var hostPasteConnections = map[string]hostConnectionType{
	"ssh": connectionSSH, "telnet": connectionTelnet, "vnc": connectionVNC,
	"rdp": connectionRDP, "mosh": connectionMosh,
}

func hostPasteConnection(endpoint hostPaste, current hostConnectionType) hostConnectionType {
	if explicit, ok := hostPasteConnections[endpoint.scheme]; ok {
		return explicit
	}
	port := endpoint.port
	if port == 0 || port == (Host{Protocol: current.protocol()}).defaultPort() {
		return current
	}
	switch {
	case port == defaultPort:
		return connectionSSH
	case port == defaultTelnetPort:
		return connectionTelnet
	case port == defaultRDPPort:
		return connectionRDP
	case port >= 5900 && port <= 5999:
		return connectionVNC
	case port >= 60000 && port <= 61000:
		return connectionMosh
	default:
		return current
	}
}
