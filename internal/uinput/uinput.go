// Package uinput is a virtual keyboard: strokes written here arrive in every program, because to the compositor
// this is just another keyboard. Pure Go, raw ioctls.
package uinput

import (
	"encoding/binary"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"flow/internal/keys"
)

// ioctl numbers from linux/uinput.h (_IOW('U', n, ...) and _IO('U', n)).
const (
	uiDevCreate  = 0x5501
	uiDevDestroy = 0x5502
	uiDevSetup   = 0x405C5503 // _IOW('U', 3, struct uinput_setup) with the struct 92 bytes
	uiSetEvbit   = 0x40045564
	uiSetKeybit  = 0x40045565

	evSyn, evKey = 0, 1
	busVirtual   = 6
	maxKey       = 248 // every ordinary key; buttons and media keys stay out
)

// Keyboard is the virtual device.
type Keyboard struct{ f *os.File }

func ioctl(fd uintptr, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

// Open creates the device.
func Open(path, name string) (*Keyboard, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	fd := f.Fd()
	fail := func(what string, err error) (*Keyboard, error) {
		f.Close()
		return nil, fmt.Errorf("uinput %s: %w", what, err)
	}
	if err := ioctl(fd, uiSetEvbit, evKey); err != nil {
		return fail("EV_KEY", err)
	}
	if err := ioctl(fd, uiSetEvbit, evSyn); err != nil {
		return fail("EV_SYN", err)
	}
	for k := 1; k <= maxKey; k++ {
		if err := ioctl(fd, uiSetKeybit, uintptr(k)); err != nil {
			return fail("keybit", err)
		}
	}
	var setup [92]byte // input_id{bustype,vendor,product,version u16}, name[80], ff_effects_max u32
	binary.LittleEndian.PutUint16(setup[0:], busVirtual)
	binary.LittleEndian.PutUint16(setup[2:], 0x1209) // pid.codes test vendor
	binary.LittleEndian.PutUint16(setup[4:], 0xF10A)
	binary.LittleEndian.PutUint16(setup[6:], 1)
	copy(setup[8:87], name)
	if err := ioctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&setup[0]))); err != nil {
		return fail("setup", err)
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		return fail("create", err)
	}
	return &Keyboard{f: f}, nil
}

func modCodes(m keys.Mods) []uint16 {
	var out []uint16
	if m&keys.Ctrl != 0 {
		out = append(out, keys.KeyLeftCtrl)
	}
	if m&keys.Shift != 0 {
		out = append(out, keys.KeyLeftShift)
	}
	if m&keys.Alt != 0 {
		out = append(out, keys.KeyLeftAlt)
	}
	if m&keys.AltGr != 0 {
		out = append(out, keys.KeyRightAlt)
	}
	if m&keys.Super != 0 {
		out = append(out, keys.KeyLeftMeta)
	}
	return out
}

func ev(buf []byte, typ, code uint16, val int32) []byte {
	var e [24]byte // timeval (zero: the kernel stamps it), type, code, value
	binary.LittleEndian.PutUint16(e[16:], typ)
	binary.LittleEndian.PutUint16(e[18:], code)
	binary.LittleEndian.PutUint32(e[20:], uint32(val))
	return append(buf, e[:]...)
}

// Events encodes one stroke as the bytes written to the device: modifiers down, key down, key up, modifiers up.
func Events(s keys.Stroke) []byte {
	var b []byte
	mods := modCodes(s.Mods)
	for _, m := range mods {
		b = ev(b, evKey, m, 1)
	}
	if len(mods) > 0 {
		b = ev(b, evSyn, 0, 0)
	}
	b = ev(b, evKey, s.Code, 1)
	b = ev(b, evSyn, 0, 0)
	b = ev(b, evKey, s.Code, 0)
	b = ev(b, evSyn, 0, 0)
	for i := len(mods) - 1; i >= 0; i-- {
		b = ev(b, evKey, mods[i], 0)
	}
	if len(mods) > 0 {
		b = ev(b, evSyn, 0, 0)
	}
	return b
}

// Tap types one stroke.
func (k *Keyboard) Tap(s keys.Stroke) error {
	_, err := k.f.Write(Events(s))
	return err
}

// Close removes the device.
func (k *Keyboard) Close() error {
	_ = ioctl(k.f.Fd(), uiDevDestroy, 0)
	return k.f.Close()
}
