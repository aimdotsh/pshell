// Based on t8y2/motty internal/sessionimport/uniterm.go (Apache-2.0).
// Modified for pshell in 2026: bounded connection metadata only, no unlock or credentials.

package sessionimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"pshell/internal/serial"
)

const uniTermFieldLimit = 64 << 10

var errUniTermJSON = errors.New("invalid UniTerm .utm JSON")

type uniTermGroup struct{ ID, ParentID, Name string }

// Deliberately omit authentication, key paths, scripts and prompt responses.
type uniTermSession struct {
	Name, Type, GroupID, Host, User, Remark, RDPDomain string
	ProxyID, TunnelSSHConnID                           string
	Port                                               json.Number
	SerialPort, SerialParity                           string
	SerialBaudRate, SerialDataBits, SerialStopBits     json.Number
}

// Check bounds before allocating record slices. Include ignored fields and
// unsupported sessions. Never propagate decoder errors containing input.
func checkUniTermJSON(data []byte) error {
	if !utf8.Valid(data) || !json.Valid(data) {
		return errUniTermJSON
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	records := 0
	var walk func(int, string) error
	walk = func(depth int, field string) error {
		tok, err := d.Token()
		if err != nil {
			return errUniTermJSON
		}
		switch v := tok.(type) {
		case string:
			if len(v) > uniTermFieldLimit {
				return errors.New("UniTerm string exceeds 64 KiB")
			}
		case json.Number:
			if len(v) > 64 {
				return errors.New("UniTerm number exceeds 64 bytes")
			}
		case json.Delim:
			if depth >= maxGroupDepth {
				return errors.New("UniTerm JSON exceeds 32 levels")
			}
			seen := map[string]bool{}
			for d.More() {
				key := ""
				if v == '{' {
					k, err := d.Token()
					if err != nil {
						return errUniTermJSON
					}
					var ok bool
					key, ok = k.(string)
					if !ok {
						return errUniTermJSON
					}
					if len(key) > maxNameLength || len(seen) >= 1024 {
						return errors.New("UniTerm object exceeds 1024 fields or 200-byte field name limit")
					}
					key = strings.ToUpper(key)
					if seen[key] {
						return errors.New("duplicate UniTerm field")
					}
					seen[key] = true
				} else if depth == 1 && (field == "GROUPS" || field == "CONNECTIONS") {
					records++
					if records > MaxEntries {
						return fmt.Errorf("UniTerm exceeds %d groups and connections", MaxEntries)
					}
				}
				if err := walk(depth+1, key); err != nil {
					return err
				}
			}
			if _, err := d.Token(); err != nil {
				return errUniTermJSON
			}
		}
		return nil
	}
	return walk(0, "")
}

// ParseUniTerm reads the plaintext metadata in both protected and plain exports.
func ParseUniTerm(path string) (Result, error) {
	data, err := readFileBytes(path)
	if err != nil {
		return Result{}, err
	}
	data = bytes.TrimPrefix(data, []byte(bom))
	if err := checkUniTermJSON(data); err != nil {
		return Result{}, err
	}
	var doc struct {
		Format      string
		Groups      []uniTermGroup
		Connections []uniTermSession
	}
	if json.Unmarshal(data, &doc) != nil || doc.Format != "uniterm" || doc.Connections == nil {
		return Result{}, errUniTermJSON
	}
	paths, err := uniTermPaths(doc.Groups)
	if err != nil {
		return Result{}, err
	}
	result := Result{CredentialsOmitted: true}
	for i, c := range doc.Connections {
		e, ok, err := c.entry()
		if err != nil {
			return Result{}, fmt.Errorf("UniTerm connection %d: %w", i+1, err)
		}
		if !ok {
			result.Skipped++
			continue
		}
		group, known := paths[c.GroupID]
		if !known {
			return Result{}, errors.New("unknown UniTerm connection group")
		}
		e.Group, e.Source = group, filepath.Base(path)
		result.add(e)
	}
	return result, nil
}

func uniTermPaths(records []uniTermGroup) (map[string]string, error) {
	groups := map[string]uniTermGroup{}
	for _, g := range records {
		if g.ID == "" || groups[g.ID].ID != "" ||
			len(g.ID) > maxNameLength || len(g.Name) > maxNameLength ||
			strings.ContainsAny(g.Name, "/\\") || clean(g.Name, maxNameLength) == "" {
			return nil, errors.New("invalid, duplicate or oversized UniTerm group")
		}
		groups[g.ID] = g
	}
	paths := map[string]string{"": ""}
	for id := range groups {
		var names []string
		for cur := id; cur != ""; cur = groups[cur].ParentID {
			g, ok := groups[cur]
			if !ok {
				return nil, errors.New("unknown UniTerm parent group")
			}
			if len(names) >= maxGroupDepth {
				return nil, errors.New("UniTerm group cycle or depth exceeds 32")
			}
			names = append(names, clean(g.Name, maxNameLength))
		}
		slices.Reverse(names)
		paths[id] = strings.Join(names, "/")
		if len(paths[id]) > maxGroupLength {
			return nil, errors.New("UniTerm group path exceeds 512 bytes")
		}
	}
	return paths, nil
}

func (c uniTermSession) entry() (Entry, bool, error) {
	e := Entry{
		Name: c.Name, Host: strings.TrimSpace(c.Host), User: c.User,
		Notes: strings.ReplaceAll(strings.ReplaceAll(c.Remark, "\r\n", "\n"), "\r", "\n"),
	}
	kind := strings.ToLower(strings.TrimSpace(c.Type))
	if kind == "" {
		return Entry{}, false, errors.New("missing connection type")
	}
	// Dropping a route would silently turn a routed connection into a direct one.
	if c.ProxyID != "" || c.TunnelSSHConnID != "" {
		return Entry{}, false, nil
	}
	switch kind {
	case "ssh", "sftp", "scp":
		e.Protocol, e.Port = SSH, 22
	case "vnc":
		e.Protocol, e.Port = VNC, 5900
	case "rdp":
		e.Protocol, e.Port = RDP, 3389
		e.User = rdmRDPUser(rdmRDPSettings{User: c.User, Domain: c.RDPDomain})
	case "telnet":
		e.Protocol, e.Port, e.User = Telnet, 23, ""
	case "serial":
		e.Protocol, e.Host, e.User = Serial, strings.TrimSpace(c.SerialPort), ""
		line, ok := c.line()
		if !ok {
			return Entry{}, false, nil
		}
		e.Line = line
	default:
		return Entry{}, false, nil
	}
	if len(e.Name) > maxNameLength || len(e.Host) > 255 || len(e.User) > 128 {
		return Entry{}, false, errors.New("name, host or login exceeds 200, 255 or 128 bytes respectively")
	}
	if e.Host == "" || strings.HasPrefix(e.Host, "-") ||
		strings.ContainsFunc(e.Host+e.User, unicode.IsControl) ||
		strings.ContainsFunc(e.Notes, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return Entry{}, false, errors.New("invalid address, login or notes")
	}
	if e.Protocol != Serial {
		if strings.ContainsAny(e.Host, " /\\@") {
			return Entry{}, false, errors.New("invalid host")
		}
		if c.Port != "" {
			port, err := c.Port.Int64()
			if err != nil || port < 0 || port > 65535 {
				return Entry{}, false, errors.New("invalid port")
			}
			if port != 0 {
				e.Port = int(port)
			}
		}
	}
	return e, true, nil
}

func (c uniTermSession) line() (string, bool) {
	parity := map[string]string{"": "N", "none": "N", "odd": "O", "even": "E", "mark": "M", "space": "S"}[strings.ToLower(strings.TrimSpace(c.SerialParity))]
	if parity == "" {
		return "", false
	}
	baud, bits, stop := c.SerialBaudRate, c.SerialDataBits, c.SerialStopBits
	if baud == "" || baud == "0" {
		baud = "115200"
	}
	if bits == "" || bits == "0" {
		bits = "8"
	}
	switch stop {
	case "", "0", "1.0":
		stop = "1"
	case "2.0":
		stop = "2"
	}
	settings, err := serial.ParseLine(fmt.Sprintf("%s %s%s%s", baud, bits, parity, stop), 0)
	if err != nil {
		return "", false
	}
	return settings.String(), true
}
