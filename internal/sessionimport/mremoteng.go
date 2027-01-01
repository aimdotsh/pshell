// Based on motty/internal/sessionimport/mremoteng.go (Apache-2.0).
// Modified for pshell: bounded XML tokens and tree, explicit protocol allowlist,
// no password, key or command extraction.
package sessionimport

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	maxMRemoteDepth    = maxGroupDepth + 2 // Connections, folders, Connection
	maxMRemoteElements = 20000
	maxMRemoteToken    = 128 << 10
)

// Limit each token before encoding/xml can allocate a large attribute list.
// The decoder uses ReadByte directly when the reader implements io.ByteReader.
type mRemoteReader struct {
	*strings.Reader
	remaining int
}

func (r *mRemoteReader) ReadByte() (byte, error) {
	if r.remaining == 0 {
		return 0, errors.New("XML token too large")
	}
	r.remaining--
	return r.Reader.ReadByte()
}

// ParseMRemoteNG reads connection attributes from a confCons.xml tree.
func ParseMRemoteNG(path string) (Result, error) {
	data, err := readFile(path)
	if err != nil {
		return Result{}, err
	}
	input := &mRemoteReader{Reader: strings.NewReader(data)}
	decoder := xml.NewDecoder(input)
	// readFile already converted BOM-marked UTF-16.
	decoder.CharsetReader = func(name string, r io.Reader) (io.Reader, error) {
		if strings.EqualFold(name, "utf-16") {
			return r, nil
		}
		return nil, errors.New("unsupported encoding")
	}
	source := filepath.Base(path)
	result := Result{PasswordsOmitted: true}
	type frame struct {
		group     string
		container bool
	}
	var stack []frame
	elements := 0
	malformed := errors.New("invalid mRemoteNG connections XML")
	for {
		input.remaining = maxMRemoteToken + 1
		token, err := decoder.Token()
		if input.remaining == 0 {
			return Result{}, fmt.Errorf("mRemoteNG XML token exceeds %d bytes", maxMRemoteToken)
		}
		if err == io.EOF {
			break
		}
		// Decoder errors can quote arbitrary file contents.
		if err != nil {
			return Result{}, malformed
		}
		switch el := token.(type) {
		case xml.Directive:
			return Result{}, errors.New("mRemoteNG XML directives and DOCTYPE are not allowed")
		case xml.CharData:
			if len(stack) == 0 && strings.TrimSpace(string(el)) != "" {
				return Result{}, malformed
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.StartElement:
			elements++
			if elements > maxMRemoteElements {
				return Result{}, fmt.Errorf("mRemoteNG XML exceeds %d elements", maxMRemoteElements)
			}
			if len(stack) >= maxMRemoteDepth {
				return Result{}, fmt.Errorf("mRemoteNG XML depth exceeds %d", maxMRemoteDepth)
			}
			attrs := make(map[string]string)
			for _, a := range el.Attr {
				if a.Name.Space != "" {
					continue
				}
				switch a.Name.Local {
				case "Type", "Name", "Protocol", "Port", "Hostname", "Username", "Domain", "Descr", "FullFileEncryption":
					if _, exists := attrs[a.Name.Local]; exists {
						return Result{}, malformed
					}
					attrs[a.Name.Local] = strings.TrimSpace(a.Value)
				}
			}
			if len(stack) == 0 {
				if elements != 1 || el.Name.Local != "Connections" {
					return Result{}, malformed
				}
				if strings.EqualFold(attrs["FullFileEncryption"], "true") || attrs["FullFileEncryption"] == "1" {
					return Result{}, errors.New("fully encrypted mRemoteNG files are unsupported")
				}
				stack = append(stack, frame{container: true})
				continue
			}
			parent := stack[len(stack)-1]
			stack = append(stack, frame{})
			if !parent.container || el.Name.Local != "Node" {
				continue
			}
			switch strings.ToLower(attrs["Type"]) {
			case "container":
				group := parent.group
				if name := clean(attrs["Name"], maxNameLength); name != "" {
					if group != "" {
						group += "/"
					}
					group += name
				}
				stack[len(stack)-1] = frame{group: group, container: true}
			case "connection":
				entry := Entry{Name: attrs["Name"], Group: parent.group, Host: attrs["Hostname"], User: attrs["Username"], Notes: attrs["Descr"], Source: source}
				switch strings.ToLower(attrs["Protocol"]) {
				case "ssh2":
					entry.Protocol, entry.Port = SSH, 22
				case "rdp":
					entry.Protocol, entry.Port = RDP, 3389
					entry.User = rdpLoginUser(entry.User, attrs["Domain"])
				case "vnc":
					entry.Protocol, entry.Port = VNC, 5900
				default:
					result.Skipped++
					continue
				}
				if port := attrs["Port"]; port != "" {
					n, err := strconv.ParseUint(port, 10, 16)
					if err != nil || n == 0 {
						result.warn("%s: invalid mRemoteNG port, connection skipped", source)
						continue
					}
					entry.Port = int(n)
				}
				if len(result.Entries) >= MaxEntries {
					return Result{}, fmt.Errorf("mRemoteNG exceeds %d connections", MaxEntries)
				}
				result.add(entry)
			}
		}
	}
	if elements == 0 {
		return Result{}, malformed
	}
	return result, nil
}
