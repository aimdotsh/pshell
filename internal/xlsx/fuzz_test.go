package xlsx

import (
	"strings"
	"testing"
)

func FuzzRead(f *testing.F) {
	data, err := Write(Sheet{Name: "Hosts", Header: []string{"host"}, Rows: [][]Cell{{TextCell("example")}}})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Add(data[:len(data)/2])
	f.Add([]byte("PK\x03\x04../../\xff"))
	f.Fuzz(func(t *testing.T, data []byte) {
		result, err := Read(data)
		checkRows(t, result.Rows, err)
	})
}

// Mutate decompressed XML directly so ZIP checksums don't block coverage.
func FuzzSheetRows(f *testing.F) {
	for _, xml := range []string{`<row><c t="s"><v>0</v></c></row>`, `<row r="999999999999999999999999"><c/>`, `<row r="1" r="2">`, strings.Repeat(`<row><c r="XFD1"><v>1</v></c></row>`, 31), "<row>\xff"} {
		f.Add([]byte(xml))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		rows, err := sheetRows(data, []string{"host"})
		checkRows(t, rows, err)
	})
}

func checkRows(t *testing.T, rows []Row, err error) {
	t.Helper()
	if err != nil && err.Error() == "" {
		t.Fatal("empty workbook error")
	}
	total := 0
	for _, row := range rows {
		total += len(row.Cells)
	}
	if total > maxCells || len(rows) > maxRows {
		t.Fatalf("expanded to %d rows and %d cells", len(rows), total)
	}
}

func TestSheetRowsExpansionLimits(t *testing.T) {
	for _, xml := range []string{
		strings.Repeat(`<row><c r="XFD1"><v>1</v></c></row>`, maxCells/MaxColumns+1),
		strings.Repeat(`<row r="1"><c><v>1</v></c></row>`, maxRows+1),
	} {
		if _, err := sheetRows([]byte(xml), nil); err != ErrTooLarge {
			t.Fatalf("expected ErrTooLarge, got %v", err)
		}
	}
}
