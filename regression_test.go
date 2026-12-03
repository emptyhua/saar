package saar

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateFileArchive(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "input.txt"), filepath.Join(dir, "out.saar")
	if err := os.WriteFile(src, []byte("contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CreateArchive(nil, dst, src); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	r := NewReader(f)
	defer r.Close()
	file, err := r.Open("input.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(file)
	if err != nil || string(b) != "contents" {
		t.Fatalf("%q, %v", b, err)
	}
	if err := ExtractArchive(nil, dst, filepath.Join(dir, "extracted")); err != nil {
		t.Fatal(err)
	}
}

func TestExtractionUnsafePaths(t *testing.T) {
	for _, name := range []string{"../escaped", "nested/../../escaped", "/absolute", "link/file", "link", "link/subdir/"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dst := filepath.Join(dir, "out")
			outside := filepath.Join(dir, "outside")
			if err := os.MkdirAll(dst, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(outside, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(dst, "link")); err != nil {
				t.Fatal(err)
			}
			src := filepath.Join(dir, "in.saar")
			f, err := os.Create(src)
			if err != nil {
				t.Fatal(err)
			}
			w := NewWriter(f)
			if err := w.WriteHeader(Header{Path: name, IsDir: name == "link/subdir/"}); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte("payload")); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if err := ExtractArchive(nil, src, dst); err == nil {
				t.Fatalf("expected unsafe path error, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "escaped")); !os.IsNotExist(err) {
				t.Fatalf("escaped file: %v", err)
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("outside modified: %v %v", entries, err)
			}
		})
	}
}

func TestMalformedIndexEntries(t *testing.T) {
	for _, index := range []string{`[null]`, `[{"Path":"a","Offset":-1}]`, `[{"Path":"a","Size":-1}]`, `[{"Path":"a","Size":1}]`, `[{"Path":"a","Offset":1}]`, `[{"Path":"a"},{"Path":"a"}]`} {
		t.Run(index, func(t *testing.T) {
			b := append([]byte(index), 0, 0, 0, 0)
			binary.LittleEndian.PutUint32(b[len(index):], uint32(len(index)))
			if _, err := NewReader(bytes.NewReader(b)).List(); !errors.Is(err, ErrMalformed) {
				t.Fatalf("got %v", err)
			}
			if _, err := NewReader(bytes.NewReader(b)).Open("a"); !errors.Is(err, ErrMalformed) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestConsecutiveDuplicateHeader(t *testing.T) {
	var b bytes.Buffer
	w := NewWriter(&b)
	if err := w.WriteHeader(Header{Path: "a"}); err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("first"))
	if err := w.WriteHeader(Header{Path: "a"}); !errors.Is(err, ErrExist) {
		t.Fatalf("got %v", err)
	}
	w.Write([]byte("second"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := NewReader(bytes.NewReader(b.Bytes()))
	f, err := r.Open("a")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	if err != nil || string(data) != "firstsecond" {
		t.Fatalf("%q %v", data, err)
	}
}

type failingWriteCloser struct {
	writeErr, closeErr error
	closed             bool
}

func (w *failingWriteCloser) Write(p []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return len(p), nil
}
func (w *failingWriteCloser) Close() error { w.closed = true; return w.closeErr }

func TestWriterCloseErrors(t *testing.T) {
	writeErr, closeErr := errors.New("write failed"), errors.New("close failed")
	for _, stage := range []string{"data", "index", "marshal"} {
		t.Run(stage, func(t *testing.T) {
			dst := &failingWriteCloser{closeErr: closeErr}
			w := NewWriter(dst)
			h := Header{Path: "a"}
			if stage == "marshal" {
				h.Extra = make(chan int)
			}
			if err := w.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if stage != "marshal" {
				dst.writeErr = writeErr
			}
			if stage == "data" {
				w.Write([]byte("x"))
			}
			err := w.Close()
			if !dst.closed || !errors.Is(err, closeErr) {
				t.Fatalf("closed=%v err=%v", dst.closed, err)
			}
			if stage != "marshal" && !errors.Is(err, writeErr) {
				t.Fatalf("lost write error: %v", err)
			}
			if stage == "marshal" {
				var jsonErr *json.UnsupportedTypeError
				if !errors.As(err, &jsonErr) {
					t.Fatalf("lost marshal error: %v", err)
				}
			}
		})
	}
}
