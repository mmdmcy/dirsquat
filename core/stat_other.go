//go:build !unix

package core

import "os"

// On Windows (and anything not Unix) the original scanner had no mount
// boundary nor hard-link check: os.FileInfo does not carry the volume serial
// or file index there, so a hard-linked file counts once per link.
func deviceID(os.FileInfo) (uint64, bool) { return 0, false }

func inodeKey(os.FileInfo) ([2]uint64, bool) { return [2]uint64{}, false }
