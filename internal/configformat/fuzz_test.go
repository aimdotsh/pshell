package configformat

import (
	"strings"
	"testing"
)

func FuzzFormat(f *testing.F) {
	for _, s := range []string{`{"a":1,"a":2}`, `{"b":[`, "a:\n  - b\n", "[a]\nb = [1,2]\n", "\xff\x00", "a: " + strings.Repeat("x", 8192), strings.Repeat("[", 2048) + "0" + strings.Repeat("]", 2048)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		for _, kind := range []Kind{KindJSON, KindTOML, KindYAML} {
			out, err := Format(kind, src, 2)
			if err != nil && err.Error() == "" {
				t.Fatal("empty format error")
			}
			if kind == KindJSON && len(out) > maxJSONIndentBytes+3*len(src)+1 {
				t.Fatalf("%s expanded %d bytes to %d", kind, len(src), len(out))
			}
		}
	})
}

func FuzzFoldRanges(f *testing.F) {
	for _, s := range []string{"{\n\"a\":[\n1\n]\n}", "a:\n  b: 1\n", "[a]\nb=1\n", "\xff\r\n", "[[[", "a: |\n  x\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		lines := 1 + strings.Count(normalizeLineEndings(src), "\n")
		for _, kind := range []Kind{KindJSON, KindTOML, KindYAML} {
			for _, r := range FoldRanges(kind, src) {
				if r.Header < 0 || r.LastLine <= r.Header || r.LastLine >= lines {
					t.Fatal("invalid fold range")
				}
			}
		}
	})
}

func TestJSONIndentBudget(t *testing.T) {
	if !fitsJSONIndent([]byte(`[ { } ]`), maxJSONIndentBytes) {
		t.Fatal("empty object should only incur the outer indentation")
	}
	src := strings.Repeat("[", 2049) + "0" + strings.Repeat("]", 2049)
	if _, err := Format(KindJSON, src, 2); err == nil || !strings.Contains(err.Error(), "indentation") {
		t.Fatalf("expected indentation limit error, got %v", err)
	}
}
