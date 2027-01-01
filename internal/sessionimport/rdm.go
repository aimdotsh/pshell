package sessionimport

import (
	"bytes"
	"crypto/des"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Remote Desktop Manager (RDM) writes its JSON export (File > Export) either as
// a bare list of entries or as an object whose Connections list holds them.
// Each entry names its kind by ConnectionType, the number of Devolutions'
// connection type enumeration (some builds write the member name instead), and
// its folder as a backslash-separated Group path. SSH Shell entries keep their
// address, port, login and password under Terminal; RDP entries keep their
// address in Url and the login, Windows domain and password under RDP.
const (
	rdmRDP      = 1
	rdmGroup    = 25
	rdmSSHShell = 77

	// rdmDefaultRDPPort is the port an RDP entry uses when it names none.
	rdmDefaultRDPPort = 3389

	// RDM obfuscates each connection type's saved password with its own 3DES
	// key, derived from one of these GUID strings. The keys are built into
	// every RDM and do not depend on the user, the machine or a master
	// password, so the export holds the password in a form anyone can read,
	// not in a protected one.
	rdmSSHPasswordKey = "{D6037472-976A-4EAB-8135-DE779F4EDF29}"
	rdmRDPPasswordKey = "{9E6D0FD3-AD2B-4fe1-BBAC-F520BF2F1AE1}"
)

// rdmTypeNames maps the member names some RDM builds write in ConnectionType to
// their numbers. Names this table lacks read as a kind that is not imported.
var rdmTypeNames = map[string]int{
	"rdp": rdmRDP, "group": rdmGroup, "sshshell": rdmSSHShell,
	"credential": 26, "templategroup": 52, "smartfolder": 113, "root": 92,
	"datasource": 81, "repository": 109, "hub": 101, "document": 45,
	"contact": 31, "dataentry": 32, "datareport": 33, "sheet": 69, "customer": 55,
}

// rdmNotSessions are the entry kinds that are folders, credentials or records
// rather than something to connect to, so leaving them out is not a skipped
// session.
var rdmNotSessions = map[int]bool{
	rdmGroup: true, 26: true, 52: true, 113: true, 92: true, 81: true, 109: true,
	101: true, 45: true, 31: true, 32: true, 33: true, 69: true, 55: true,
}

// rdmConnectionType reads ConnectionType as the number RDM normally writes or as
// a member name. A value that is neither reads as 0, an entry kind that is not
// imported, rather than failing the whole file.
type rdmConnectionType int

func (kind *rdmConnectionType) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if number, err := strconv.Atoi(text); err == nil {
		*kind = rdmConnectionType(number)
	} else {
		*kind = rdmConnectionType(rdmTypeNames[strings.ToLower(text)])
	}
	return nil
}

type rdmEntry struct {
	Type     rdmConnectionType `json:"ConnectionType"`
	Name     string            `json:"Name"`
	Group    string            `json:"Group"`
	URL      string            `json:"Url"`
	Terminal rdmTerminal       `json:"Terminal"`
	RDP      rdmRDPSettings    `json:"RDP"`
	// PrivateKeyConnectionID is the session's own reference to the private key
	// entry a Link-mode key points at.
	PrivateKeyConnectionID rdmReference `json:"PrivateKeyConnectionID"`
}

// rdmReference is an optional reference to another entry, such as the
// session's PrivateKeyConnectionID. A damaged value is not readable, which its
// own entry reports rather than failing the whole file; a damaged reference is
// treated like a live one, so its entry never passes for one without a key.
type rdmReference struct {
	text      string
	malformed bool
}

func (ref *rdmReference) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		if !bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			ref.malformed = true
		}
		return nil
	}
	ref.text = text
	return nil
}

// rdmRDPSettings is the RDP part of an entry. The address is the entry's own
// Url. RDM keeps the login's Windows domain apart from the account name, and
// its port is 3389 unless the entry says otherwise.
type rdmRDPSettings struct {
	User         string      `json:"UserName"`
	Domain       string      `json:"Domain"`
	Port         rdmPort     `json:"Port"`
	SafePassword rdmPassword `json:"SafePassword"`
}

// rdmTerminal is the SSH Shell part of an entry. PrivateKeyType is
// Devolutions' own enumeration of where the entry's private key lives; the
// remaining private key settings are read as loose fields because their names
// differ between RDM versions. SafePassword is the login password unless the
// entry configures a key, when it may be that key's passphrase instead.
type rdmTerminal struct {
	Host         string      `json:"Host"`
	Port         rdmPort     `json:"HostPort"`
	User         string      `json:"Username"`
	SafePassword rdmPassword `json:"SafePassword"`
	KeyType      *rdmKeyType `json:"PrivateKeyType"`
	raw          map[string]json.RawMessage
}

func (terminal *rdmTerminal) UnmarshalJSON(data []byte) error {
	type plain rdmTerminal
	if err := json.Unmarshal(data, (*plain)(terminal)); err != nil {
		return err
	}
	return json.Unmarshal(data, &terminal.raw)
}

// rdmPort is a port RDM writes as a number but that an edited or older export
// may hold as text. A field that is absent or null reads as 0, "the file named
// none", which keeps the protocol's default. A field that is present must name
// a port in 1–65535; anything else, including an explicit 0, is invalid and
// leaves the entry out rather than aiming its host and password at a default
// endpoint the file never named.
type rdmPort struct {
	value   int
	invalid bool
}

func (port *rdmPort) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		return nil
	}
	if quoted := strings.Trim(text, `"`); len(quoted) != len(text) {
		// The value is a JSON string. An empty one, or the word null written
		// as text, is not a port the file named; it is damaged rather than
		// absent, and its entry is left out instead of moved to a default
		// endpoint.
		if quoted == "" || quoted == "null" {
			port.invalid = true
			return nil
		}
		text = quoted
	}
	number, err := strconv.Atoi(text)
	if err != nil || number < 1 || number > 65535 {
		port.invalid = true
		return nil
	}
	port.value = number
	return nil
}

// rdmPassword is a SafePassword field: usually text, but a damaged or edited
// export may hold an object, list, number or boolean there. An absent or null
// field is no password; a malformed one is not decodable, which its own entry
// reports rather than failing the whole file.
type rdmPassword struct {
	text      string
	malformed bool
}

func (password *rdmPassword) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		if !bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			password.malformed = true
		}
		return nil
	}
	password.text = text
	return nil
}

// rdmKeyNoKey and the constants beside it are Terminal.PrivateKeyType,
// Devolutions' enumeration of where an SSH entry's private key lives: none, a
// file on disk, embedded data, a link to another entry, the user's default and
// a private vault key. rdmKeyUnknown marks a value outside that enumeration.
const (
	rdmKeyUnknown      = -1
	rdmKeyNoKey        = 0
	rdmKeyFile         = 1
	rdmKeyData         = 2
	rdmKeyLink         = 3
	rdmKeyMyDefault    = 4
	rdmKeyPrivateVault = 5
)

// rdmKeyTypeNames maps the member names some RDM builds write in
// PrivateKeyType to their numbers.
var rdmKeyTypeNames = map[string]int{
	"nokey": rdmKeyNoKey, "file": rdmKeyFile, "data": rdmKeyData,
	"link": rdmKeyLink, "mydefault": rdmKeyMyDefault, "privatevault": rdmKeyPrivateVault,
}

// rdmKeyType is one PrivateKeyType value. A field that is present and names a
// mode outside the enumeration reads as rdmKeyUnknown rather than as NoKey, so
// an unknown key configuration never passes for one without a key.
type rdmKeyType struct {
	mode  int
	known bool
}

func (kind *rdmKeyType) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if text == "null" || text == "" {
		return nil
	}
	kind.known = true
	if number, err := strconv.Atoi(text); err == nil {
		kind.mode = number
		return nil
	}
	if mode, named := rdmKeyTypeNames[strings.ToLower(text)]; named {
		kind.mode = mode
		return nil
	}
	kind.mode = rdmKeyUnknown
	return nil
}

// sessionNamesAKey reports whether the session itself still points at a
// private key entry: a non-empty PrivateKeyConnectionID, or one damaged beyond
// reading, which counts the same to stay on the safe side.
func (entry rdmEntry) sessionNamesAKey() bool {
	return entry.PrivateKeyConnectionID.text != "" || entry.PrivateKeyConnectionID.malformed
}

// rdmTerminalKeepsAKey reports whether an SSH entry configures a private key
// or certificate, which makes its SafePassword a passphrase and not the login
// password. An explicit PrivateKeyType decides: NoKey keeps the login password,
// and every mode that names a key — a file, embedded data, a link, the user's
// default or a private vault key — is one, as is a mode this reader does not
// know. NoKey contradicted by the session's own key-entry reference is an
// unclear key configuration, and its SafePassword is not offered as a login
// password. Without the field, the loose private-key settings of older exports
// and the session's own key-entry reference decide: any non-empty one means a
// key is configured.
func rdmTerminalKeepsAKey(entry rdmEntry) bool {
	if entry.Terminal.KeyType == nil {
		return entry.Terminal.usesLooseKeyFields() || entry.sessionNamesAKey()
	}
	if !entry.Terminal.KeyType.known || entry.Terminal.KeyType.mode != rdmKeyNoKey {
		return true
	}
	return entry.sessionNamesAKey()
}

// usesLooseKeyFields reports whether the entry's loose private-key settings
// name a key. The field that holds the key type itself is not one of them: its
// value is an enumeration, and the string NoKey is not a key file.
func (terminal rdmTerminal) usesLooseKeyFields() bool {
	for name, value := range terminal.raw {
		lower := strings.ToLower(name)
		if strings.Contains(lower, "prompt") || lower == "privatekeytype" ||
			!strings.Contains(lower, "privatekey") && !strings.Contains(lower, "keyfile") {
			continue
		}
		var text string
		if json.Unmarshal(value, &text) == nil && strings.TrimSpace(text) != "" {
			return true
		}
	}
	return false
}

// ParseRDM reads a Remote Desktop Manager JSON export. SSH Shell and RDP
// entries come out with their folders and, when the entry saves a login
// password, that password; entries of other kinds are counted as skipped. An
// entry whose port is damaged, whose password cannot be read or whose private
// key settings are unclear keeps its neighbours: only that entry is left out,
// warned about, or imported without a password.
func ParseRDM(path string) (Result, error) {
	data, err := readFileBytes(path)
	if err != nil {
		return Result{}, err
	}
	data = bytes.TrimPrefix(data, []byte(bom))
	var entries []rdmEntry
	switch first := firstJSONByte(data); first {
	case '[':
		err = json.Unmarshal(data, &entries)
	case '{':
		var export struct {
			Connections *[]rdmEntry `json:"Connections"`
		}
		if err = json.Unmarshal(data, &export); err == nil {
			if export.Connections == nil {
				return Result{}, errors.New("not a Remote Desktop Manager export: it has no Connections list")
			}
			entries = *export.Connections
		}
	default:
		err = errors.New("it is not JSON")
	}
	if err != nil {
		return Result{}, fmt.Errorf("not a Remote Desktop Manager export: %s", electermJSONProblem(err))
	}
	var result Result
	source := filepath.Base(path)
	shortened, unreadable := false, 0
	for _, entry := range entries {
		if entry.Type != rdmSSHShell && entry.Type != rdmRDP {
			if !rdmNotSessions[int(entry.Type)] {
				result.Skipped++
			}
			continue
		}
		if len(result.Entries) >= MaxEntries {
			result.warn("%s: more than %d sessions; the rest were not read", source, MaxEntries)
			break
		}
		group, cut := netcattyGroup(strings.ReplaceAll(entry.Group, `\`, "/"))
		shortened = shortened || cut
		kind, host, user, port := SSH, entry.Terminal.Host, entry.Terminal.User, entry.Terminal.Port
		key, secret := rdmSSHPasswordKey, entry.Terminal.SafePassword
		if entry.Type == rdmRDP {
			kind, host, user = RDP, entry.URL, rdpLoginUser(entry.RDP.User, entry.RDP.Domain)
			port = entry.RDP.Port
			key, secret = rdmRDPPasswordKey, entry.RDP.SafePassword
		}
		if port.invalid {
			result.warn("%s: %q names a port that is not usable; it was not imported", source, entry.Name)
			continue
		}
		if entry.Type == rdmRDP {
			if port.value == 0 {
				port.value = rdmDefaultRDPPort
			}
		} else if rdmTerminalKeepsAKey(entry) {
			// A private key entry may keep its passphrase in SafePassword, not
			// the login password.
			result.Keys++
			secret = rdmPassword{}
		}
		password := ""
		if secret.malformed {
			unreadable++
		} else if secret.text != "" {
			if password = rdmDeobfuscate(secret.text, key); password == "" {
				unreadable++
			}
		}
		before := len(result.Entries)
		result.add(Entry{
			Name: entry.Name, Group: group, Protocol: kind, Host: host, Port: port.value,
			User: user, Password: password, Source: source,
		})
		if len(result.Entries) > before && password != "" {
			result.PlainSecrets++
		}
	}
	if shortened {
		result.warn("%s: folders nested more than %d levels deep were shortened", source, maxGroupDepth)
	}
	if unreadable > 0 {
		result.warn("%s: %d saved passwords are protected in a form that cannot be read and were not imported", source, unreadable)
	}
	return result, nil
}

// firstJSONByte is the first byte of data that is not whitespace, so an object
// and an array export are told apart before parsing.
func firstJSONByte(data []byte) byte {
	if trimmed := bytes.TrimLeft(data, " \t\r\n"); len(trimmed) > 0 {
		return trimmed[0]
	}
	return 0
}

// rdpLoginUser is the account an RDP entry signs in as. RDM keeps the Windows
// domain in its own field; pshell's RDP host accepts it before the account name
// ("CORP\alice"), as Windows writes it. An account that already names a domain
// or is a user principal name is left as it is.
func rdpLoginUser(user, domain string) string {
	user, domain = strings.TrimSpace(user), strings.TrimSpace(domain)
	if user == "" || domain == "" || strings.ContainsAny(user, `\@`) {
		return user
	}
	return domain + `\` + user
}

// rdmDeobfuscate undoes RDM's password obfuscation: base64 of 3DES-ECB with
// PKCS#7 padding, keyed by the MD5 of a constant string (two-key 3DES, as .NET
// builds from a 16-byte key). It returns "" for anything that does not decode
// to clean UTF-8 text, such as a password RDM protected some other way.
func rdmDeobfuscate(encoded, key string) string {
	cipherText, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil || len(cipherText) == 0 || len(cipherText)%des.BlockSize != 0 {
		return ""
	}
	sum := md5.Sum([]byte(key))
	block, err := des.NewTripleDESCipher(append(sum[:], sum[:8]...))
	if err != nil {
		return ""
	}
	plain := make([]byte, len(cipherText))
	for offset := 0; offset < len(plain); offset += des.BlockSize {
		block.Decrypt(plain[offset:], cipherText[offset:])
	}
	padding := int(plain[len(plain)-1])
	if padding < 1 || padding > des.BlockSize || padding > len(plain) {
		return ""
	}
	for _, value := range plain[len(plain)-padding:] {
		if int(value) != padding {
			return ""
		}
	}
	plain = plain[:len(plain)-padding]
	if !utf8.Valid(plain) || bytes.IndexByte(plain, 0) >= 0 {
		return ""
	}
	return string(plain)
}
