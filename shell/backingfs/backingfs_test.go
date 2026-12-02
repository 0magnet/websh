package backingfs_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/0magnet/afero"

	"github.com/0magnet/websh/shell"
	"github.com/0magnet/websh/shell/backingfs"
)

// mapBacking is a Backing in a map, for the tests.
type mapBacking struct {
	files       map[string][]byte
	directories map[string]bool
}

func mapBackingNew() *mapBacking {
	return &mapBacking{files: map[string][]byte{}, directories: map[string]bool{".": true}}
}

type mapFile struct {
	backing *mapBacking
	name    string
	reader  *bytes.Reader
	written bytes.Buffer
	writing bool
}

func (file *mapFile) Read(buffer []byte) (int, error) { return file.reader.Read(buffer) }
func (file *mapFile) Write(buffer []byte) (int, error) {
	return file.written.Write(buffer)
}
func (file *mapFile) Seek(offset int64, whence int) (int64, error) {
	return file.reader.Seek(offset, whence)
}
func (file *mapFile) Close() error {
	if file.writing {
		file.backing.files[file.name] = bytes.Clone(file.written.Bytes())
	}
	return nil
}

func (backing *mapBacking) FileOpen(name string, flag int) (backingfs.BackingFile, error) {
	content, found := backing.files[name]
	if !found && (flag&os.O_CREATE == 0 || !backing.directories[path.Dir(name)]) || backing.directories[name] && flag != os.O_RDONLY {
		return nil, fs.ErrNotExist
	}
	writing := flag&os.O_RDWR != 0
	if writing && flag&os.O_TRUNC != 0 {
		content = nil
	}
	if !found {
		backing.files[name] = nil
	}
	file := &mapFile{backing: backing, name: name, reader: bytes.NewReader(content), writing: writing}
	file.written.Write(content)
	return file, nil
}

func (backing *mapBacking) FileRemove(name string) error {
	delete(backing.files, name)
	delete(backing.directories, name)
	return nil
}

func (backing *mapBacking) DirectoryTreeCreate(name string) error {
	for ; name != "."; name = path.Dir(name) {
		backing.directories[name] = true
	}
	return nil
}

func (backing *mapBacking) DirectoryTreeRemove(name string) error {
	for key := range backing.files {
		if key == name || strings.HasPrefix(key, name+"/") {
			delete(backing.files, key)
		}
	}
	for key := range backing.directories {
		if key == name || strings.HasPrefix(key, name+"/") {
			delete(backing.directories, key)
		}
	}
	return nil
}

func (backing *mapBacking) DirectoryEntriesRead(name string) ([]backingfs.Entry, error) {
	if !backing.directories[name] {
		return nil, errors.New("not a directory")
	}
	var entries []backingfs.Entry
	for key := range backing.files {
		if path.Dir(key) == name {
			entries = append(entries, backingfs.Entry{Name: path.Base(key)})
		}
	}
	for key := range backing.directories {
		if key != "." && path.Dir(key) == name {
			entries = append(entries, backingfs.Entry{Name: path.Base(key), Directory: true})
		}
	}
	return entries, nil
}

func TestFsFiles(t *testing.T) {
	filesystem := backingfs.New(mapBackingNew())
	if err := filesystem.MkdirAll("/a/b", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := afero.WriteFile(filesystem, "/a/b/f", []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := filesystem.OpenFile("/a/b/f", os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("two\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if content, err := afero.ReadFile(filesystem, "/../a/./b/f"); err != nil || string(content) != "one\ntwo\n" {
		t.Errorf("read %q %v", content, err)
	}
	if err := filesystem.Rename("/a", "/c"); err != nil {
		t.Fatal(err)
	}
	status, err := filesystem.Stat("/c/b/f")
	if err != nil || status.Size() != 8 || status.IsDir() || !status.ModTime().IsZero() {
		t.Errorf("stat %v %v", status, err)
	}
	if _, err := filesystem.Stat("/a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("/a after rename: %v", err)
	}
	if err := filesystem.Remove("/c"); err == nil {
		t.Error("removed a directory with entries")
	}
	names, err := afero.ReadDir(filesystem, "/c/b")
	if err != nil || len(names) != 1 || names[0].Name() != "f" {
		t.Errorf("readdir %v %v", names, err)
	}
}

// TestShellOnBacking runs the shell of NewWithOptions on a backing, with a
// fixed clock and identity and the applets a terminal needs left out.
func TestShellOnBacking(t *testing.T) {
	var stdout, stderr bytes.Buffer
	slept := time.Duration(0)
	sh, err := shell.NewWithOptions(shell.Options{
		FS:              backingfs.New(mapBackingNew()),
		Stdin:           strings.NewReader(""),
		Stdout:          &stdout,
		Stderr:          &stderr,
		Environment:     []string{"HOME=/", "PATH=/bin", "B=2", "A=1"},
		Directory:       "/",
		Clock:           func() time.Time { return time.Unix(86400, 0).UTC() },
		Sleep:           func(ctx context.Context, duration time.Duration) error { slept += duration; return nil },
		Hostname:        "host",
		Uname:           "system",
		AppletsLeftOut:  []string{"edit", "clear"},
		BinStubsSkipped: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	script := "export A B; date; hostname; uname; sleep 5; env | grep -E '^(A|B)='; echo x | tee f > /dev/null; cat f; sh -c 'echo $0 $1' zero one; ls /; clear"
	if _, err := sh.Run(context.Background(), script); err != nil {
		t.Logf("run: %v", err)
	}
	want := "Fri Jan  2 00:00:00 UTC 1970\nhost\nsystem\nA=1\nB=2\nx\nzero one\nf\n"
	if stdout.String() != want || slept != 5*time.Second || !strings.Contains(stderr.String(), "clear") {
		t.Errorf("stdout %q, want %q; slept %v; stderr %q", stdout.String(), want, slept, stderr.String())
	}
}

// TestShellSameOnEveryHost checks the output that once followed the host:
// the ls -l owner, Windows path separators and awk's CRLF, and du's order.
func TestShellSameOnEveryHost(t *testing.T) {
	var stdout, stderr bytes.Buffer
	sh, err := shell.NewWithOptions(shell.Options{
		FS:               backingfs.New(mapBackingNew()),
		Stdin:            strings.NewReader(""),
		Stdout:           &stdout,
		Stderr:           &stderr,
		Environment:      []string{"HOME=/", "PATH=/bin"},
		Directory:        "/",
		BinStubsSkipped:  true,
		LongListingOwner: "cx",
	})
	if err != nil {
		t.Fatal(err)
	}
	script := "printf abc > f; mkdir -p d/e; printf xy > d/e/g; ls -l; dirname /a/b/c.txt; cd d/e; cd ..; pwd; cd /; echo 'a 1' | awk '{print $2}'; du"
	if _, err := sh.Run(context.Background(), script); err != nil {
		t.Logf("run: %v", err)
	}
	want := "drwxr-xr-x\tcx\tcx\t0\tJan  1 00:00\td\n-rw-r--r--\tcx\tcx\t3\tJan  1 00:00\tf\n/a/b\n/d\n1\n3\t.\n0\td\n2\td/e\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q; stderr %q", stdout.String(), want, stderr.String())
	}
}
