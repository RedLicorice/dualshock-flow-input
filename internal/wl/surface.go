package wl

import (
	"errors"
	"fmt"
	"image"
	"os"
	"sync"
	"syscall"
	"time"
)

// Placement says where and how big the overlay is, in logical pixels.
type Placement struct {
	W, H   int
	Scale  int    // buffer pixels per logical pixel (2 is sharp on a HiDPI screen)
	Anchor uint32 // edges to stick to; none means centred
	Margin [4]int // top, right, bottom, left
}

// ErrBusy means both buffers are still held by the compositor: try again in a moment.
var ErrBusy = errors.New("wayland: no free buffer")

type buffer struct {
	id   uint32
	off  int
	free bool
}

// Surface is one overlay.
type Surface struct {
	c          *Client
	p          Placement
	surf, ls   uint32
	pool       uint32
	data       []byte
	bufs       [2]*buffer
	mu         sync.Mutex
	configured chan struct{}
	closed     bool
	stride     int
}

// NewSurface puts an overlay layer surface on screen. It never takes keyboard focus and passes every click through.
func (c *Client) NewSurface(p Placement) (*Surface, error) {
	if p.Scale < 1 {
		p.Scale = 1
	}
	s := &Surface{c: c, p: p, configured: make(chan struct{}, 1)}
	s.surf = c.newID()
	if err := c.send(c.compositor, opCompositorCreateSurface, (&enc{}).u32(s.surf)); err != nil {
		return nil, err
	}
	region := c.newID() // an empty input region: clicks fall through to what is below
	_ = c.send(c.compositor, opCompositorCreateRegion, (&enc{}).u32(region))
	_ = c.send(s.surf, opSurfaceSetInputRegion, (&enc{}).u32(region))
	_ = c.send(region, opRegionDestroy, nil)
	_ = c.send(s.surf, opSurfaceSetBufferScale, (&enc{}).i32(int32(p.Scale)))

	s.ls = c.newID()
	c.on(s.ls, func(op uint16, d *dec) {
		switch op {
		case 0: // configure
			serial := d.u32()
			_ = c.send(s.ls, opLSAck, (&enc{}).u32(serial))
			select {
			case s.configured <- struct{}{}:
			default:
			}
		case 1: // closed
			s.mu.Lock()
			s.closed = true
			s.mu.Unlock()
		}
	})
	ns := "flow"
	_ = c.send(c.layer, opLayerGetLayerSurface, (&enc{}).u32(s.ls).u32(s.surf).u32(0).u32(layerOverlay).str(ns))
	_ = c.send(s.ls, opLSSetSize, (&enc{}).u32(uint32(p.W)).u32(uint32(p.H)))
	_ = c.send(s.ls, opLSSetAnchor, (&enc{}).u32(p.Anchor))
	_ = c.send(s.ls, opLSSetExclusive, (&enc{}).i32(-1))
	_ = c.send(s.ls, opLSSetMargin, (&enc{}).i32(int32(p.Margin[0])).i32(int32(p.Margin[1])).i32(int32(p.Margin[2])).i32(int32(p.Margin[3])))
	_ = c.send(s.ls, opLSSetKeyboard, (&enc{}).u32(0))
	if err := c.send(s.surf, opSurfaceCommit, nil); err != nil {
		return nil, err
	}
	select {
	case <-s.configured:
	case <-c.done:
		return nil, c.Err()
	case <-time.After(2 * time.Second):
		s.Close()
		return nil, errors.New("wayland: overlay was not configured (no answer from the compositor)")
	}
	if err := s.alloc(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Size is the pixel size Draw wants.
func (s *Surface) Size() (w, h int) { return s.p.W * s.p.Scale, s.p.H * s.p.Scale }

func (s *Surface) alloc() error {
	w, h := s.Size()
	s.stride = w * 4
	per := s.stride * h
	total := per * 2
	dir := os.Getenv("XDG_RUNTIME_DIR")
	f, err := os.CreateTemp(dir, "flow-shm-")
	if err != nil {
		return err
	}
	os.Remove(f.Name()) // the open file keeps it alive; nothing is left behind if we crash
	defer f.Close()
	if err := f.Truncate(int64(total)); err != nil {
		return err
	}
	s.data, err = syscall.Mmap(int(f.Fd()), 0, total, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return err
	}
	c := s.c
	s.pool = c.newID()
	if err := c.send(c.shm, opShmCreatePool, (&enc{}).u32(s.pool).i32(int32(total)), int(f.Fd())); err != nil {
		return err
	}
	for i := range s.bufs {
		b := &buffer{id: c.newID(), off: i * per, free: true}
		s.bufs[i] = b
		c.on(b.id, func(op uint16, d *dec) {
			if op == 0 { // release
				s.mu.Lock()
				b.free = true
				s.mu.Unlock()
			}
		})
		if err := c.send(s.pool, opPoolCreateBuffer, (&enc{}).u32(b.id).i32(int32(b.off)).i32(int32(w)).i32(int32(h)).i32(int32(s.stride)).u32(0)); err != nil {
			return err
		}
	}
	return nil
}

// Draw copies the picture into a free buffer and shows it. img must be Size() big. Premultiplied RGBA in, ARGB8888 out.
func (s *Surface) Draw(img *image.RGBA) error {
	w, h := s.Size()
	if img.Rect.Dx() != w || img.Rect.Dy() != h {
		return fmt.Errorf("overlay wants %dx%d, got %dx%d", w, h, img.Rect.Dx(), img.Rect.Dy())
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("wayland: overlay was closed by the compositor")
	}
	var b *buffer
	for _, c := range s.bufs {
		if c != nil && c.free {
			b = c
			break
		}
	}
	if b == nil {
		s.mu.Unlock()
		return ErrBusy
	}
	b.free = false
	s.mu.Unlock()

	dst := s.data[b.off : b.off+s.stride*h]
	for y := 0; y < h; y++ {
		src := img.Pix[y*img.Stride : y*img.Stride+w*4]
		row := dst[y*s.stride : y*s.stride+w*4]
		for x := 0; x < len(src); x += 4 {
			row[x], row[x+1], row[x+2], row[x+3] = src[x+2], src[x+1], src[x], src[x+3]
		}
	}
	c := s.c
	_ = c.send(s.surf, opSurfaceAttach, (&enc{}).u32(b.id).i32(0).i32(0))
	_ = c.send(s.surf, opSurfaceDamageBuffer, (&enc{}).i32(0).i32(0).i32(int32(w)).i32(int32(h)))
	return c.send(s.surf, opSurfaceCommit, nil)
}

// Close takes the overlay off screen and frees its memory.
func (s *Surface) Close() {
	c := s.c
	if c.Err() == nil {
		_ = c.send(s.ls, opLSDestroy, nil)
		_ = c.send(s.surf, opSurfaceDestroy, nil)
		for _, b := range s.bufs {
			if b != nil {
				_ = c.send(b.id, opBufferDestroy, nil)
			}
		}
		if s.pool != 0 {
			_ = c.send(s.pool, opPoolDestroy, nil)
		}
	}
	c.off(s.ls)
	for _, b := range s.bufs {
		if b != nil {
			c.off(b.id)
		}
	}
	if s.data != nil {
		_ = syscall.Munmap(s.data)
		s.data = nil
	}
}
