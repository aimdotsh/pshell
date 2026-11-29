// Modified for pshell in 2026 under the Apache License, Version 2.0.

// Command portablezip packs the Windows program as a portable copy: the
// executable beside a pshell-data folder, which is what makes pshell keep
// everything next to itself (see internal/datadir).
//
//	portablezip -program pshell.exe -time 2026-10-29T12:00:00Z -o pshell-0.1.8-windows-amd64.zip
//
// The archive is a function of the program and the time, so rebuilding a commit
// gives the same bytes.
package main

import (
	"archive/zip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/vivaui/viva/tools/winpkg"
	"pshell/internal/datadir"
)

const readme = `pshell portable
===============

Keep pshell.exe, conpty, and pshell-data together. pshell stores this copy's
host settings, trusted hosts, and saved passwords in pshell-data.

- Install a new version by replacing pshell.exe and conpty. Keep pshell-data.
- The vault key is also in pshell-data. Store the folder somewhere you trust.
- Move pshell-data away from the executable to use the standard profile.

pshell 便携版
============

请将 pshell.exe、conpty 和 pshell-data 放在同一目录。主机设置、已知主机和
保存的密码都存放在 pshell-data 中。

- 更新时，替换 pshell.exe 和 conpty，保留 pshell-data。
- 凭据库密钥也在 pshell-data 中。请妥善保存该目录。
- 如需使用默认资料目录，请移走 pshell-data。
`

func main() {
	program := flag.String("program", "", "the Windows executable")
	stamp := flag.String("time", "", "modification time of every entry, RFC 3339")
	out := flag.String("o", "", "the archive to write")
	var extras []winpkg.ExtraFile
	flag.Func("file", "ship SRC as DEST inside the archive (repeatable, SRC=DEST)", func(value string) error {
		source, destination, ok := strings.Cut(value, "=")
		if !ok || source == "" || destination == "" {
			return errors.New("expected SRC=DEST")
		}
		extras = append(extras, winpkg.ExtraFile{Source: source, Destination: destination})
		return nil
	})
	flag.Parse()
	if *program == "" || *stamp == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	modified, err := time.Parse(time.RFC3339, *stamp)
	if err != nil {
		fmt.Fprintln(os.Stderr, "portablezip: -time:", err)
		os.Exit(2)
	}
	if err := run(*program, *out, modified, extras); err != nil {
		fmt.Fprintln(os.Stderr, "portablezip:", err)
		os.Exit(1)
	}
}

func run(program, archive string, modified time.Time, extras []winpkg.ExtraFile) (err error) {
	if err := winpkg.CheckExtraFiles(extras); err != nil {
		return err
	}
	sort.Slice(extras, func(a, b int) bool { return extras[a].Destination < extras[b].Destination })
	source, err := os.Open(program)
	if err != nil {
		return err
	}
	defer source.Close()
	temporary := archive + ".tmp"
	file, err := os.Create(temporary)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(temporary)
		} else {
			err = os.Rename(temporary, archive)
		}
	}()
	return write(file, source, modified, extras)
}

func write(out io.Writer, program io.Reader, modified time.Time, extras []winpkg.ExtraFile) error {
	writer := zip.NewWriter(out)
	header := &zip.FileHeader{Name: "pshell.exe", Method: zip.Deflate, Modified: modified}
	header.SetMode(0o755)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	if _, err := io.Copy(entry, program); err != nil {
		return err
	}
	// The folder has a file in it: an archive tool may drop an empty directory
	// on extraction, and then the copy would not be portable.
	note := &zip.FileHeader{Name: path.Join(datadir.PortableName, "README.txt"), Method: zip.Deflate, Modified: modified}
	note.SetMode(0o644)
	entry, err = writer.CreateHeader(note)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(entry, readme); err != nil {
		return err
	}
	for _, extra := range extras {
		source, err := os.Open(extra.Source)
		if err != nil {
			return err
		}
		header := &zip.FileHeader{Name: extra.Destination, Method: zip.Deflate, Modified: modified}
		header.SetMode(0o644)
		entry, err := writer.CreateHeader(header)
		if err == nil {
			_, err = io.Copy(entry, source)
		}
		if closeErr := source.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return writer.Close()
}
