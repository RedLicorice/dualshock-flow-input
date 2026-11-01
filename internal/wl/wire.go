// Package wl is a very small Wayland client: just enough to put one layer-shell overlay on screen and draw into it
// from software. Pure Go (the wire protocol is a few message types over a unix socket), so the daemon stays one static
// binary with no C libraries.
package wl

import (
	"encoding/binary"
	"errors"
)

var ne = binary.NativeEndian

// enc builds a message body.
type enc struct{ b []byte }

func (e *enc) u32(v uint32) *enc {
	e.b = ne.AppendUint32(e.b, v)
	return e
}
func (e *enc) i32(v int32) *enc { return e.u32(uint32(v)) }
func (e *enc) str(s string) *enc {
	e.u32(uint32(len(s) + 1))
	e.b = append(e.b, s...)
	e.b = append(e.b, 0)
	for len(e.b)%4 != 0 {
		e.b = append(e.b, 0)
	}
	return e
}

// dec reads a message body.
type dec struct {
	b   []byte
	err error
}

var errShort = errors.New("wayland: short message")

func (d *dec) u32() uint32 {
	if len(d.b) < 4 {
		d.err = errShort
		return 0
	}
	v := ne.Uint32(d.b)
	d.b = d.b[4:]
	return v
}

func (d *dec) str() string {
	n := int(d.u32())
	if d.err != nil || n < 1 || len(d.b) < n {
		d.err = errShort
		return ""
	}
	s := string(d.b[:n-1])
	n = (n + 3) &^ 3
	if n > len(d.b) {
		n = len(d.b)
	}
	d.b = d.b[n:]
	return s
}
