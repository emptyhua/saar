package saar

import (
	"fmt"
	"io/fs"
)

type Header struct {
	Path   string
	IsDir  bool
	Offset int64
	Size   int64
	Extra  interface{}
	// Mode stores permission bits (0777). Nil means no permissions were recorded.
	// A pointer distinguishes legacy archives from an explicit mode of 0000.
	Mode *fs.FileMode `json:",omitempty"`
}

var ErrNotExist = fmt.Errorf("saar:file not exist")
var ErrExist = fmt.Errorf("saar:file existed")
var ErrIsDir = fmt.Errorf("saar:can't open directory")
var ErrHeaderRequired = fmt.Errorf("WriteHeader() required")
var ErrClosed = fmt.Errorf("saar:file closed")
var ErrMalformed = fmt.Errorf("saar:malformed archive")
