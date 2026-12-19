package remotetools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only ordinary files and directories are exposed. NUL records avoid treating
// whitespace, glob characters or a localized ls date as a field separator.
type ContainerEntry struct {
	Name      string
	Directory bool
}

const ContainerDownloadLimit = 16 << 20
const containerListLimit = 1 << 20

var ErrContainerFileLarge = errors.New("container file too large")

const containerListScript = `set -e
cd "$1"
[ -r . ] && [ -x . ] || exit 1
for f in ./* ./.[!.]* ./..?*; do
 [ ! -L "$f" ] || continue
 if [ -d "$f" ]; then kind=d
 elif [ -f "$f" ]; then kind=f
 else continue
 fi
 printf '%s%s\000' "$kind" "${f#./}"
done`

func printablePath(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}

func containerRead(ctx context.Context, r Runner, c Container, name, script string, limit int) ([]byte, error) {
	if r == nil || runnerSystem(r) == "windows" || !c.Running() || !containerIDPattern.MatchString(c.ID) || !path.IsAbs(name) || path.Clean(name) != name || !printablePath(name) {
		return nil, ErrMalformed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The path is a positional parameter, never part of the inner shell script.
	cmd := "docker exec " + c.ID + " /bin/sh -c " + quoteContainerArgument(script) + " pshell " + quoteContainerArgument(name)
	data, err := r.RunCommand(ctx, cmd, limit)
	if err != nil {
		return nil, err
	}
	return data, ctx.Err()
}

func ListContainerFiles(ctx context.Context, r Runner, c Container, dir string) ([]ContainerEntry, error) {
	raw, err := containerRead(ctx, r, c, dir, containerListScript, containerListLimit)
	if err != nil {
		return nil, err
	}
	if len(raw) > containerListLimit {
		return nil, ErrMalformed
	}
	var files []ContainerEntry
	for len(raw) > 0 {
		record, rest, ok := bytes.Cut(raw, []byte{0})
		if !ok || len(record) < 2 || record[0] != 'd' && record[0] != 'f' || len(files) >= 10000 {
			return nil, ErrMalformed
		}
		raw = rest
		name := string(record[1:])
		if name == "." || name == ".." || strings.Contains(name, "/") {
			return nil, ErrMalformed
		}
		if !printablePath(name) {
			continue
		}
		files = append(files, ContainerEntry{name, record[0] == 'd'})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Directory != files[j].Directory {
			return files[i].Directory
		}
		return files[i].Name < files[j].Name
	})
	return files, nil
}

func ReadContainerFile(ctx context.Context, r Runner, c Container, name string) ([]byte, error) {
	// Bound traffic as well as memory, including for files that grow while read.
	script := fmt.Sprintf(`[ ! -L "$1" ] && [ -f "$1" ] && head -c %d < "$1"`, ContainerDownloadLimit+1)
	data, err := containerRead(ctx, r, c, name, script, ContainerDownloadLimit+1)
	if err != nil {
		return nil, err
	}
	if len(data) > ContainerDownloadLimit {
		return nil, ErrContainerFileLarge
	}
	return data, nil
}
