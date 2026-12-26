package workbench

import (
	"io"
	"strings"
	"testing"

	"pshell/internal/sftpclient"
)

type previewFile struct {
	sftpclient.Remote
	text string
}

func (f previewFile) Open(string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f.text)), nil
}

func TestReadRemoteFileUTF8ByteBoundary(t *testing.T) {
	for _, tc := range []struct {
		text  string
		limit int
		want  string
	}{
		{"A中文日志", 2, "A"}, {"A中文日志", 3, "A"}, {"A中文日志", 4, "A中"},
		{"A🌱B", 4, "A"}, {"A🌱B", 5, "A🌱"}, {"éX", 1, ""}, {"éX", 3, "éX"},
		{"A\xffB", 2, "A�"}, {"A\xe4", 2, "A�"}, {"\xff中", 2, "�"},
	} {
		text, cut, err := readRemoteFile(previewFile{text: tc.text}, "test.log", tc.limit)
		if err != nil || text != tc.want || cut != (tc.limit < len(tc.text)) {
			t.Errorf("limit %d on %q got %q, cut %v, err %v", tc.limit, tc.text, text, cut, err)
		}
	}
}
