// Modified for pshell in 2026 under the Apache License, Version 2.0.

package completion

import (
	"bytes"
	"strings"
	"testing"
)

// relabeled returns encoded with its header marker replaced by marker.
func relabeled(encoded []byte, marker string) []byte {
	line, rest, ok := bytes.Cut(encoded, []byte("\n"))
	if !ok {
		panic("encoded catalog has no header line")
	}
	_, value, ok := bytes.Cut(line, []byte("\t"))
	if !ok {
		panic("encoded catalog header has no value")
	}
	return append(append([]byte(marker+"\t"), value...), append([]byte("\n"), rest...)...)
}

func TestALegacyHeaderStillDecodes(t *testing.T) {
	encoded := testCatalog(t).Encode()
	legacy := relabeled(encoded, legacyFormatKey)
	decoded, err := Decode(legacy)
	if err != nil {
		t.Fatalf("Decode of a legacy cache: %v", err)
	}
	if decoded.RootCount() != 2 || decoded.NodeCount() == 0 {
		t.Fatalf("legacy cache decoded to %+v", decoded)
	}
}

func TestAHeaderWithBothMarkersIsRefused(t *testing.T) {
	encoded := testCatalog(t).Encode()
	legacyLine := formatKey + "\t1\n" + legacyFormatKey + "\t1\n"
	copy := append([]byte(legacyLine), encoded[len(formatKey)+3:]...)
	if _, err := Decode(copy); err == nil {
		t.Fatal("a catalog carrying both markers was accepted")
	}
}

func TestEncodeWritesOnlyTheCurrentMarker(t *testing.T) {
	encoded := testCatalog(t).Encode()
	if !bytes.HasPrefix(encoded, []byte(formatKey+"\t")) {
		t.Fatalf("Encode wrote %q", encoded[:24])
	}
	if strings.Contains(string(encoded[:len(formatKey)+8]), legacyFormatKey) {
		t.Fatal("Encode wrote the legacy marker")
	}
}

func TestTheBuiltInCatalogCarriesTheCurrentMarker(t *testing.T) {
	if !bytes.HasPrefix(BuiltinBytes(), []byte(formatKey+"\t")) {
		t.Fatalf("built-in catalog starts with %q", BuiltinBytes()[:24])
	}
}
