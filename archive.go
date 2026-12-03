package saar

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ProgressFunc func(p1 string, p2 string, err error)

func CreateArchive(progFunc ProgressFunc, dst string, srcs ...string) (rterr error) {
	dstFp, err := os.Create(dst)
	if err != nil {
		return err
	}

	dstAr := NewWriter(dstFp)

	defer func() {
		if err := dstAr.Close(); err != nil {
			if rterr == nil {
				rterr = err
			}
		}
	}()

	af := func(p string, rp string, isDir bool) error {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		hdr := Header{Path: rp, IsDir: isDir, Mode: &mode}

		if err := dstAr.WriteHeader(hdr); err != nil {
			return err
		}

		if isDir {
			return nil
		}

		rfp, err := os.Open(p)
		if err != nil {
			return err
		}
		defer rfp.Close()

		_, err = io.Copy(dstAr, rfp)
		return err
	}

	for _, src := range srcs {
		src, err = filepath.Abs(src)
		if err != nil {
			return err
		}

		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return fmt.Errorf("%s:%w", p, err)
			}

			rp, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}

			rp = filepath.ToSlash(rp)

			if rp == "." {
				if d.IsDir() {
					return nil
				}
				rp = filepath.Base(src)
			}

			err = af(p, rp, d.IsDir())
			if progFunc != nil {
				progFunc(p, rp, err)
			}

			return err
		})

		if err != nil {
			return err
		}
	}

	return nil
}

func ExtractArchive(progFunc ProgressFunc, src string, dst string) error {
	err := os.MkdirAll(dst, 0755)
	if err != nil {
		return err
	}

	root, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer root.Close()

	srcFp, err := os.Open(src)
	if err != nil {
		return err
	}

	srcAr := NewReader(srcFp)
	defer srcAr.Close()

	hdrs, err := srcAr.List()
	if err != nil {
		return err
	}

	var directories []Header
	xf := func(hdr Header, lp string) (retErr error) {
		if hdr.IsDir {
			err := root.MkdirAll(lp, 0755)
			if err != nil {
				return err
			}
			if hdr.Mode != nil {
				directories = append(directories, hdr)
			}
		} else {
			lfp, err := root.Create(lp)
			if err != nil {
				return err
			}
			defer func() { retErr = errors.Join(retErr, lfp.Close()) }()

			afp, err := srcAr.Open(hdr.Path)
			if err != nil {
				return err
			}

			_, err = io.Copy(lfp, afp)
			if err != nil {
				return err
			}
			if hdr.Mode != nil {
				return lfp.Chmod(hdr.Mode.Perm())
			}
		}

		return nil
	}

	for _, hdr := range hdrs {
		name := filepath.FromSlash(hdr.Path)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("%w:unsafe path %q", ErrMalformed, hdr.Path)
		}
		lp := filepath.Join(dst, filepath.FromSlash(hdr.Path))
		err := xf(hdr, name)
		if progFunc != nil {
			progFunc(hdr.Path, lp, err)
		}
		if err != nil {
			return err
		}
	}

	// Apply directory permissions only after all children have been written.
	// Deepest first also supports indexes whose directories are out of order.
	sort.SliceStable(directories, func(i, j int) bool {
		return strings.Count(filepath.Clean(filepath.FromSlash(directories[i].Path)), string(filepath.Separator)) >
			strings.Count(filepath.Clean(filepath.FromSlash(directories[j].Path)), string(filepath.Separator))
	})
	for _, hdr := range directories {
		dir, err := root.Open(filepath.FromSlash(hdr.Path))
		if err != nil {
			return fmt.Errorf("restore permissions %q: %w", hdr.Path, err)
		}
		err = errors.Join(dir.Chmod(hdr.Mode.Perm()), dir.Close())
		if err != nil {
			return fmt.Errorf("restore permissions %q: %w", hdr.Path, err)
		}
	}

	return nil
}
