// Package evdev reads a Linux input device (the gamepad) and can take it exclusively.
// Pure Go: raw syscalls, no cgo, no helper libraries.
package evdev

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// Event is one struct input_event (24 bytes on 64-bit Linux; the timestamp is dropped).
type Event struct {
	Type, Code uint16
	Value      int32
}

const eventSize = 24

// EVIOCGRAB = _IOW('E', 0x90, int)
const eviocgrab = 0x40044590

// Device is an open event node.
type Device struct {
	f       *os.File
	Path    string
	grabbed bool
}

// Open opens an event node for reading.
func Open(path string) (*Device, error) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	return &Device{f: f, Path: path}, nil
}

func (d *Device) ioctl(req, arg uintptr) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, d.f.Fd(), req, arg)
	if e != 0 {
		return e
	}
	return nil
}

// Grab takes the device exclusively: no other program sees its events. The kernel drops the grab when the file closes,
// so a crash never leaves the pad stuck.
func (d *Device) Grab(on bool) error {
	if d.grabbed == on {
		return nil
	}
	v := 0
	if on {
		v = 1
	}
	if err := d.ioctl(eviocgrab, uintptr(v)); err != nil {
		return fmt.Errorf("grab %s: %w", d.Path, err)
	}
	d.grabbed = on
	return nil
}

// Read blocks until at least one event arrives and returns every event in that read.
func (d *Device) Read(buf []byte) ([]Event, error) {
	n, err := d.f.Read(buf)
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0, n/eventSize)
	for off := 0; off+eventSize <= n; off += eventSize {
		b := buf[off : off+eventSize]
		out = append(out, Event{
			Type:  binary.LittleEndian.Uint16(b[16:]),
			Code:  binary.LittleEndian.Uint16(b[18:]),
			Value: int32(binary.LittleEndian.Uint32(b[20:])),
		})
	}
	return out, nil
}

// BufSize is a read buffer that holds a burst of events.
const BufSize = eventSize * 64

// Close releases the device (and the grab).
func (d *Device) Close() error { return d.f.Close() }

// AbsRange reads min/max of an absolute axis (EVIOCGABS), for sanity checks and calibration.
func (d *Device) AbsRange(axis uint16) (min, max int32, err error) {
	var info [6]int32 // value, minimum, maximum, fuzz, flat, resolution
	req := uintptr(2<<30 | 24<<16 | 'E'<<8 | (0x40 + uintptr(axis)))
	if err = d.ioctl(req, uintptr(unsafe.Pointer(&info[0]))); err != nil {
		return 0, 0, err
	}
	return info[1], info[2], nil
}

// ioc builds a read ioctl number for the 'E' (evdev) family: _IOC(_IOC_READ, 'E', nr, size).
func ioc(nr, size uintptr) uintptr { return 2<<30 | size<<16 | 'E'<<8 | nr }

// AbsValue is the axis' value right now (EVIOCGABS), whatever events were lost on the way.
func (d *Device) AbsValue(axis uint16) (int32, error) {
	var info [6]int32
	if err := d.ioctl(ioc(0x40+uintptr(axis), 24), uintptr(unsafe.Pointer(&info[0]))); err != nil {
		return 0, err
	}
	return info[0], nil
}

// KeyState is the set of keys and buttons held right now (EVIOCGKEY), as a bitmap indexed by key code.
func (d *Device) KeyState() ([]byte, error) {
	bits := make([]byte, 96) // KEY_MAX 0x2ff
	if err := d.ioctl(ioc(0x18, uintptr(len(bits))), uintptr(unsafe.Pointer(&bits[0]))); err != nil {
		return nil, err
	}
	return bits, nil
}

// FindByName looks through /proc/bus/input/devices for an input device with exactly this name and returns its event node.
func FindByName(name string) (string, error) {
	raw, err := os.ReadFile("/proc/bus/input/devices")
	if err != nil {
		return "", err
	}
	return findIn(string(raw), name)
}

func findIn(devices, name string) (string, error) {
	for _, block := range strings.Split(devices, "\n\n") {
		var gotName string
		var handlers string
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "N: Name="):
				gotName = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
			case strings.HasPrefix(line, "H: Handlers="):
				handlers = strings.TrimPrefix(line, "H: Handlers=")
			}
		}
		if gotName != name {
			continue
		}
		for _, h := range strings.Fields(handlers) {
			if strings.HasPrefix(h, "event") {
				return "/dev/input/" + h, nil
			}
		}
	}
	return "", errors.New("no input device named " + name)
}
