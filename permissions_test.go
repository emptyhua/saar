package saar

import (
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func requireUnixPermissions(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("requires Unix permission semantics")
	}
}

func assertPermissions(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s: mode %04o, want %04o", path, got, want)
	}
}

func TestArchivePermissionsRoundTrip(t *testing.T) {
	requireUnixPermissions(t)
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]fs.FileMode{"script": 0751, "secret": 0600, "readonly": 0444} {
		path := filepath.Join(src, "nested", name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	// A read-only directory must remain writable until its contents are extracted.
	if err := os.Chmod(filepath.Join(src, "nested"), 0550); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(src, "nested"), 0755); os.Chmod(filepath.Join(dst, "nested"), 0755) })
	archive := filepath.Join(dir, "archive.saar")
	if err := CreateArchive(nil, archive, src); err != nil {
		t.Fatal(err)
	}
	if err := ExtractArchive(nil, archive, dst); err != nil {
		t.Fatal(err)
	}
	assertPermissions(t, filepath.Join(dst, "nested"), 0550)
	for name, mode := range map[string]fs.FileMode{"script": 0751, "secret": 0600, "readonly": 0444} {
		path := filepath.Join(dst, "nested", name)
		assertPermissions(t, path, mode)
		data, err := os.ReadFile(path)
		if err != nil || string(data) != name {
			t.Fatalf("%s: %q %v", name, data, err)
		}
	}
}

func TestExplicitZeroPermissions(t *testing.T) {
	requireUnixPermissions(t)
	dir := t.TempDir()
	archive := filepath.Join(dir, "archive.saar")
	dst := filepath.Join(dir, "dst")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWriter(f)
	mode := fs.FileMode(0)
	for _, h := range []Header{{Path: "locked", IsDir: true, Mode: &mode}, {Path: "locked/file", Mode: &mode}} {
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if !h.IsDir {
			if _, err := w.Write([]byte("data")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(dst, "locked"), 0700) })
	if err := ExtractArchive(nil, archive, dst); err != nil {
		t.Fatal(err)
	}
	assertPermissions(t, filepath.Join(dst, "locked"), 0)
	if err := os.Chmod(filepath.Join(dst, "locked"), 0700); err != nil {
		t.Fatal(err)
	}
	assertPermissions(t, filepath.Join(dst, "locked/file"), 0)
}

func TestLegacyArchiveWithoutPermissions(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "old.saar")
	dst := filepath.Join(dir, "dst")
	// Literal old-format index ensures compatibility does not depend on NewWriter.
	index := `[{"Path":"folder","IsDir":true,"Offset":0,"Size":0},{"Path":"folder/file","Offset":0,"Size":4}]`
	data := append([]byte("data"+index), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(data[len(data)-4:], uint32(len(index)))
	if err := os.WriteFile(archive, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ExtractArchive(nil, archive, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "folder/file"))
	if err != nil || string(got) != "data" {
		t.Fatalf("%q %v", got, err)
	}
	// Compare to ordinary creations under the same umask, without changing it.
	control := filepath.Join(dir, "control")
	if err := os.Mkdir(control, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(control, "file"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "file"} {
		info, err := os.Stat(filepath.Join(control, name))
		if err != nil {
			t.Fatal(err)
		}
		assertPermissions(t, filepath.Join(dst, "folder", name), info.Mode().Perm())
	}
}
