// Based on the Xftp format documented by t8y2/motty internal/sessionimport/xftp.go
// (Apache-2.0). pshell imports only SFTP and bounds the entire selection.
package sessionimport

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxXftpSize  = 1 << 20
	maxXftpLines = 4096
)

type xftpBatch struct {
	result               Result
	items                int
	expanded, compressed int64
}

// ParseXftp reads a single profile, Sessions tree or ZIP-based .xts export.
func ParseXftp(name string) (Result, error) { return parseXftpPaths([]string{name}) }

func parseXftpPaths(paths []string) (Result, error) {
	var b xftpBatch
	if len(paths) > MaxEntries {
		return Result{}, errors.New("too many Xftp selections")
	}
	for _, name := range paths {
		if err := b.read(name); err != nil {
			return Result{}, fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
	}
	if len(b.result.Entries)+b.result.Skipped == 0 {
		return Result{}, errors.New("no .xfp profiles found")
	}
	return b.result, nil
}

func (b *xftpBatch) read(name string) error {
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if info.IsDir() {
		root, err := os.OpenRoot(name)
		if err != nil {
			return err
		}
		defer root.Close()
		return b.folder(root, ".", 0)
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular Xftp file")
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xfp":
		if err := b.count(1); err != nil {
			return err
		}
		return b.file(os.DirFS(filepath.Dir(name)), filepath.Base(name))
	case ".xts":
		if info.Size() > maxArchiveSize-b.compressed {
			return errors.New("Xftp archives exceed 64 MiB")
		}
		b.compressed += info.Size()
		return b.archive(name)
	}
	return errors.New("expected .xfp, ZIP-based .xts or Sessions folder")
}

func (b *xftpBatch) count(n int) error {
	b.items += n
	if b.items > MaxEntries {
		return fmt.Errorf("more than %d Xftp items", MaxEntries)
	}
	return nil
}

func (b *xftpBatch) folder(root *os.Root, dir string, depth int) error {
	if depth > maxGroupDepth {
		return errors.New("Xftp folder nesting too deep")
	}
	f, err := root.Open(filepath.FromSlash(dir))
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(MaxEntries - b.items + 1)
	f.Close()
	if err != nil && err != io.EOF {
		return err
	}
	if err := b.count(len(entries)); err != nil {
		return err
	}
	slices.SortFunc(entries, func(a, c fs.DirEntry) int { return strings.Compare(a.Name(), c.Name()) })
	for _, e := range entries {
		name := path.Join(dir, e.Name())
		if e.Type()&fs.ModeSymlink != 0 || strings.ContainsAny(e.Name(), `\:`) {
			return errors.New("unsafe Xftp folder entry")
		}
		if e.IsDir() {
			if err := b.folder(root, name, depth+1); err != nil {
				return err
			}
		} else if strings.EqualFold(path.Ext(name), ".xfp") {
			if !e.Type().IsRegular() {
				return errors.New("non-regular Xftp profile")
			}
			if err := b.file(root.FS(), name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *xftpBatch) file(files fs.FS, name string) error {
	f, err := files.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return b.profile(f, name)
}

func (b *xftpBatch) archive(filename string) error {
	z, err := zip.OpenReader(filename)
	if z != nil {
		defer z.Close()
	}
	if err != nil {
		return errors.New("expected a ZIP-based Xftp .xts export")
	}
	if err := b.count(len(z.File)); err != nil {
		return err
	}
	for _, m := range z.File {
		name := m.Name
		if !utf8.ValidString(name) {
			var ok bool
			name, ok = decodeGB18030Verified([]byte(name))
			if !ok {
				return errors.New("invalid Xftp archive filename")
			}
		}
		name = strings.ReplaceAll(name, `\`, "/")
		if !fs.ValidPath(strings.TrimSuffix(name, "/")) || strings.ContainsAny(name, ":\x00") || m.Mode()&fs.ModeSymlink != 0 {
			return errors.New("unsafe Xftp archive path")
		}
		if strings.Count(name, "/") > maxGroupDepth {
			return errors.New("Xftp archive nesting too deep")
		}
		if m.Mode().IsDir() || !strings.EqualFold(path.Ext(name), ".xfp") {
			continue
		}
		if !m.Mode().IsRegular() || m.UncompressedSize64 > maxXftpSize || m.UncompressedSize64 > uint64(maxArchiveSize-b.expanded) {
			return errors.New("invalid or oversized Xftp archive profile")
		}
		r, err := m.Open()
		if err != nil {
			return err
		}
		err = b.profile(r, name)
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

var xftpEscapes = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "\r", `\t`, "\t")

func (b *xftpBatch) profile(r io.Reader, name string) error {
	limit := min(int64(maxXftpSize), maxArchiveSize-b.expanded)
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return errors.New("Xftp data exceeds 1 MiB per profile or 64 MiB total")
	}
	b.expanded += int64(len(data))
	text := decode(data)
	if strings.Count(strings.TrimSuffix(text, "\n"), "\n") >= maxXftpLines {
		return fmt.Errorf("%s: too many Xftp lines", name)
	}
	if strings.ContainsRune(text, 0) {
		return fmt.Errorf("%s: invalid Xftp text", name)
	}
	// parseINI keeps the last value for repeated keys. Never let a
	// second protocol override an FTP declaration.
	inConnection, seenConnection, seenProtocol := false, false, false
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section, _, ok := strings.Cut(line[1:], "]")
			if !ok {
				return fmt.Errorf("%s: malformed Xftp section", name)
			}
			inConnection = strings.EqualFold(section, "Connection")
			if inConnection {
				if seenConnection {
					return fmt.Errorf("%s: repeated Xftp connection", name)
				}
				seenConnection = true
			}
		} else if key, _, ok := strings.Cut(line, "="); inConnection && ok && strings.EqualFold(strings.TrimSpace(key), "protocol") {
			if seenProtocol {
				return fmt.Errorf("%s: repeated Xftp protocol", name)
			}
			seenProtocol = true
		}
	}
	ini := parseINI(text)
	conn, _ := ini.section("Connection")
	v := conn.values
	if v["host"] == "" || v["protocol"] == "" {
		return fmt.Errorf("%s: missing Xftp host or protocol", name)
	}
	switch strings.ToUpper(v["protocol"]) {
	case "1", "SFTP":
	case "0", "FTP":
		b.result.SkippedFTP = append(b.result.SkippedFTP, name)
		b.result.Skipped++
		return nil
	default:
		b.result.Skipped++
		return nil
	}
	group, base := path.Split(name)
	auth, _ := ini.section("Connection:Authentication")
	entry := Entry{Protocol: SSH, Source: name, Name: strings.TrimSuffix(base, path.Ext(base)), Group: strings.TrimSuffix(group, "/"), Host: v["host"], User: v["username"], Notes: xftpEscapes.Replace(v["description"])}
	if entry.User == "" {
		entry.User = auth.values["username"]
	}
	if v["userkey"] != "" || auth.values["userkey"] != "" {
		b.result.Keys++
	}
	if raw := v["port"]; raw != "" {
		port, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || port == 0 {
			return fmt.Errorf("%s: invalid Xftp port", name)
		}
		entry.Port = int(port)
	}
	before := len(b.result.Entries)
	// Detach the retained fields from the decoded profile, which can contain credentials.
	entry.Host = strings.Clone(entry.Host)
	entry.User = strings.Clone(entry.User)
	entry.Notes = strings.Clone(entry.Notes)
	b.result.add(entry)
	if len(b.result.Entries) == before {
		return fmt.Errorf("%s: invalid Xftp host", name)
	}
	return nil
}
