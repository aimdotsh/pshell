// Based on the format described in motty/internal/sessionimport/filezilla.go
// (Apache-2.0). pshell bounds XML input and imports only SFTP metadata.
package sessionimport

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	maxFileZillaDepth = maxGroupDepth + 4 // FileZilla3, Servers, Server, field
	maxFileZillaNodes = MaxEntries * 40
)

type fileZillaFolder struct {
	Text    string            `xml:",chardata"`
	Name    string            `xml:"Name"`
	Sites   []fileZillaServer `xml:"Server"`
	Recent  []fileZillaServer `xml:"RecentServer"`
	Folders []fileZillaFolder `xml:"Folder"`
}

// Only bind metadata. Pass is never decoded, regardless of Logontype.
type fileZillaServer struct {
	Name                       string
	Label                      string `xml:"name,attr"`
	Host, Port, User, Comments string
	Protocol                   []string
}

// ParseFileZilla recognizes both exports by their container, even when renamed.
func ParseFileZilla(path string) (Result, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Result{}, err
	}
	if !info.Mode().IsRegular() {
		return Result{}, errors.New("expected a regular FileZilla file")
	}
	data, err := readFileBytes(path)
	if err != nil {
		return Result{}, err
	}
	data = bytes.TrimPrefix(data, []byte(bom))
	if err := validateFileZillaXML(data); err != nil {
		return Result{}, err
	}
	var doc struct {
		XMLName       xml.Name `xml:"FileZilla3"`
		Servers       []fileZillaFolder
		RecentServers []struct {
			Sites []fileZillaServer `xml:"Server"`
		}
	}
	if xml.Unmarshal(data, &doc) != nil || len(doc.Servers)+len(doc.RecentServers) == 0 {
		return Result{}, errors.New("expected FileZilla Servers or RecentServers")
	}
	var result Result
	source := filepath.Base(path)
	for _, root := range doc.Servers {
		root.collect(&result, source, "")
	}
	for _, recent := range doc.RecentServers {
		for _, site := range recent.Sites {
			site.add(&result, source, "")
		}
	}
	return result, nil
}

// Check even ignored subtrees before recursive decoding. Decoder errors may
// quote input, so never forward them to the UI.
func validateFileZillaXML(data []byte) error {
	invalid := errors.New("invalid FileZilla XML")
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, nodes := 0, 0
	for {
		token, err := d.Token()
		if err == io.EOF {
			if nodes == 0 {
				return invalid
			}
			return nil
		}
		if err != nil {
			return invalid
		}
		switch t := token.(type) {
		case xml.Directive:
			return errors.New("FileZilla XML directives including DOCTYPE are prohibited")
		case xml.StartElement:
			if depth == 0 && nodes > 0 {
				return invalid
			}
			depth++
			nodes++
			if depth > maxFileZillaDepth {
				return fmt.Errorf("FileZilla XML depth exceeds %d", maxFileZillaDepth)
			}
			if nodes > maxFileZillaNodes {
				return fmt.Errorf("FileZilla XML element count exceeds %d", maxFileZillaNodes)
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) != 0 {
				return invalid
			}
		}
	}
}

func (folder fileZillaFolder) collect(result *Result, source, group string) {
	for _, site := range folder.Sites {
		site.add(result, source, group)
	}
	for _, site := range folder.Recent {
		site.add(result, source, "")
	}
	for _, child := range folder.Folders {
		name := clean(child.Name, maxNameLength)
		if name == "" {
			name = clean(child.Text, maxNameLength)
		}
		path := group
		if name != "" {
			if path != "" {
				path += "/"
			}
			path += name
		}
		child.collect(result, source, path)
	}
}

func (site fileZillaServer) add(result *Result, source, group string) {
	// FileZilla ServerProtocol 1 is SFTP. Never infer it from a port.
	if len(site.Protocol) != 1 || strings.TrimSpace(site.Protocol[0]) != "1" || strings.TrimSpace(site.Host) == "" {
		result.Skipped++
		return
	}
	port := 22
	if value := strings.TrimSpace(site.Port); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 65535 {
			result.Skipped++
			return
		}
		port = n
	}
	name := strings.TrimSpace(site.Name)
	if name == "" {
		name = site.Label
	}
	result.add(Entry{Protocol: SSH, Name: name, Group: group, Host: site.Host, Port: port, User: site.User, Notes: strings.TrimSpace(site.Comments), Source: source})
}
