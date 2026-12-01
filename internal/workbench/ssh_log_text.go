// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import "unicode/utf8"

type sshLogTextState uint8

const (
	sshLogGround sshLogTextState = iota
	sshLogEscape
	sshLogEscapeIntermediate
	sshLogCSI
	sshLogOSC
	sshLogString
)

// sshLogText turns the terminal stream into an inert UTF-8 transcript. Escape
// sequences and UTF-8 characters may both cross shell read boundaries.
type sshLogText struct {
	state        sshLogTextState
	stringEscape bool
	carriage     bool
	partial      [utf8.UTFMax]byte
	partialLen   int
}

func (f *sshLogText) append(dst, input []byte) []byte {
	if f.partialLen != 0 {
		input = append(f.partial[:f.partialLen:f.partialLen], input...)
		f.partialLen = 0
	}
	for len(input) != 0 {
		if !utf8.FullRune(input) {
			f.partialLen = copy(f.partial[:], input)
			break
		}
		r, n := utf8.DecodeRune(input)
		if n == 1 && input[0] >= 0x80 && input[0] <= 0x9f {
			r = rune(input[0]) // a single-byte C1 control
		}
		input = input[n:]
		dst = f.feed(dst, r)
	}
	return dst
}

func (f *sshLogText) feed(dst []byte, r rune) []byte {
	if f.state == sshLogOSC || f.state == sshLogString {
		if r == 0x9c || f.stringEscape && r == '\\' || r == 0x07 && f.state == sshLogOSC || r == 0x18 || r == 0x1a {
			f.state, f.stringEscape = sshLogGround, false
		} else {
			f.stringEscape = r == 0x1b
		}
		return dst
	}
	switch r {
	case 0x1b:
		f.state = sshLogEscape
		return dst
	case 0x9b:
		f.state = sshLogCSI
		return dst
	case 0x9d:
		f.state = sshLogOSC
		return dst
	case 0x90, 0x98, 0x9e, 0x9f:
		f.state = sshLogString
		return dst
	case 0x18, 0x1a:
		f.state = sshLogGround
		return dst
	}
	switch f.state {
	case sshLogEscape:
		switch {
		case r == '[':
			f.state = sshLogCSI
		case r == ']':
			f.state = sshLogOSC
		case r == 'P' || r == 'X' || r == '^' || r == '_':
			f.state = sshLogString
		case r >= 0x20 && r <= 0x2f:
			f.state = sshLogEscapeIntermediate
		case r >= 0x30:
			f.state = sshLogGround
		}
	case sshLogEscapeIntermediate:
		if r >= 0x30 {
			f.state = sshLogGround
		}
	case sshLogCSI:
		if r >= 0x40 {
			f.state = sshLogGround
		}
	case sshLogGround:
		switch {
		case r == '\r':
			f.carriage = true
		case r == '\n':
			f.carriage = false
			dst = append(dst, '\n')
		case r == '\t' || r >= 0x20 && (r < 0x7f || r >= 0xa0):
			if f.carriage {
				dst = append(dst, '\n')
				f.carriage = false
			}
			dst = utf8.AppendRune(dst, r)
		}
	}
	return dst
}

func (f *sshLogText) finish(dst []byte) []byte {
	if f.state == sshLogGround && f.partialLen != 0 {
		return f.feed(dst, utf8.RuneError)
	}
	return dst
}
