package wl

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Object ids and opcodes of the few protocol requests used (wayland.xml and wlr-layer-shell-unstable-v1.xml).
const (
	idDisplay = 1

	opDisplaySync, opDisplayGetRegistry = 0, 1
	opRegistryBind                      = 0
	opCompositorCreateSurface           = 0
	opCompositorCreateRegion            = 1
	opRegionDestroy                     = 0
	opShmCreatePool                     = 0
	opPoolCreateBuffer, opPoolDestroy   = 0, 1
	opBufferDestroy                     = 0
	opSurfaceDestroy                    = 0
	opSurfaceAttach                     = 1
	opSurfaceCommit                     = 6
	opSurfaceSetInputRegion             = 5
	opSurfaceSetBufferScale             = 8
	opSurfaceDamageBuffer               = 9
	opLayerGetLayerSurface              = 0
	opLSSetSize, opLSSetAnchor          = 0, 1
	opLSSetExclusive, opLSSetMargin     = 2, 3
	opLSSetKeyboard, opLSAck            = 4, 6
	opLSDestroy                         = 7

	layerOverlay = 3
)

// Anchor edges (zwlr_layer_surface_v1.anchor).
const (
	AnchorTop    = 1
	AnchorBottom = 2
	AnchorLeft   = 4
	AnchorRight  = 8
)

type global struct{ name, version uint32 }

// Client is one connection to the compositor.
type Client struct {
	conn *net.UnixConn
	wmu  sync.Mutex // serialises writes

	mu       sync.Mutex
	nextID   uint32
	handlers map[uint32]func(op uint16, d *dec)
	globals  map[string]global
	err      error
	done     chan struct{}

	compositor, shm, layer uint32
}

// ErrNoLayerShell means the compositor cannot place an overlay.
var ErrNoLayerShell = errors.New("wayland: compositor has no wlr-layer-shell")

// Dial connects and binds what an overlay needs.
func Dial() (*Client, error) {
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		name = "wayland-0"
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), name)
	}
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, nextID: 2, handlers: map[uint32]func(uint16, *dec){}, globals: map[string]global{}, done: make(chan struct{})}
	c.handlers[idDisplay] = c.onDisplay
	go c.readLoop()

	reg := c.newID()
	c.on(reg, func(op uint16, d *dec) {
		if op == 0 { // global
			n, iface, v := d.u32(), d.str(), d.u32()
			if d.err == nil {
				c.mu.Lock()
				c.globals[iface] = global{n, v}
				c.mu.Unlock()
			}
		}
	})
	if err := c.send(idDisplay, opDisplayGetRegistry, (&enc{}).u32(reg)); err != nil {
		c.Close()
		return nil, err
	}
	if err := c.roundtrip(); err != nil {
		c.Close()
		return nil, err
	}
	bind := func(iface string, want uint32) (uint32, error) {
		c.mu.Lock()
		g, ok := c.globals[iface]
		c.mu.Unlock()
		if !ok {
			return 0, fmt.Errorf("wayland: no %s", iface)
		}
		v := min(g.version, want)
		id := c.newID()
		return id, c.send(reg, opRegistryBind, (&enc{}).u32(g.name).str(iface).u32(v).u32(id))
	}
	if c.compositor, err = bind("wl_compositor", 4); err == nil {
		if c.shm, err = bind("wl_shm", 1); err == nil {
			if c.layer, err = bind("zwlr_layer_shell_v1", 1); err != nil {
				err = ErrNoLayerShell
			}
		}
	}
	if err == nil {
		err = c.roundtrip()
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) newID() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextID
	c.nextID++
	return id
}

func (c *Client) on(id uint32, h func(op uint16, d *dec)) {
	c.mu.Lock()
	c.handlers[id] = h
	c.mu.Unlock()
}

func (c *Client) off(id uint32) {
	c.mu.Lock()
	delete(c.handlers, id)
	c.mu.Unlock()
}

// Err is the connection's failure, if it has one.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
		close(c.done)
	}
	c.mu.Unlock()
}

func (c *Client) onDisplay(op uint16, d *dec) {
	if op == 0 { // error
		obj, code, msg := d.u32(), d.u32(), d.str()
		c.fail(fmt.Errorf("wayland error on object %d (code %d): %s", obj, code, msg))
	}
}

func (c *Client) send(obj uint32, op uint16, body *enc, fds ...int) error {
	if err := c.Err(); err != nil {
		return err
	}
	var b []byte
	if body != nil {
		b = body.b
	}
	msg := make([]byte, 8, 8+len(b))
	ne.PutUint32(msg, obj)
	ne.PutUint32(msg[4:], uint32(8+len(b))<<16|uint32(op))
	msg = append(msg, b...)
	c.wmu.Lock()
	defer c.wmu.Unlock()
	var err error
	if len(fds) > 0 {
		_, _, err = c.conn.WriteMsgUnix(msg, syscall.UnixRights(fds...), nil)
	} else {
		_, err = c.conn.Write(msg)
	}
	if err != nil {
		c.fail(err)
	}
	return err
}

func (c *Client) readLoop() {
	var acc []byte
	buf := make([]byte, 16384)
	for {
		n, err := c.conn.Read(buf)
		if err != nil {
			c.fail(err)
			return
		}
		acc = append(acc, buf[:n]...)
		for len(acc) >= 8 {
			size := int(ne.Uint32(acc[4:]) >> 16)
			if size < 8 || size > len(acc) {
				if size < 8 {
					c.fail(errors.New("wayland: bad message size"))
					return
				}
				break
			}
			obj, op := ne.Uint32(acc), uint16(ne.Uint32(acc[4:]))
			body := append([]byte(nil), acc[8:size]...)
			acc = acc[size:]
			c.mu.Lock()
			h := c.handlers[obj]
			c.mu.Unlock()
			if h != nil {
				h(op, &dec{b: body})
			}
		}
	}
}

// roundtrip waits until the compositor has handled everything sent so far.
func (c *Client) roundtrip() error {
	cb := c.newID()
	ch := make(chan struct{})
	c.on(cb, func(op uint16, d *dec) { close(ch); c.off(cb) })
	if err := c.send(idDisplay, opDisplaySync, (&enc{}).u32(cb)); err != nil {
		return err
	}
	select {
	case <-ch:
		return nil
	case <-c.done:
		return c.Err()
	case <-time.After(3 * time.Second):
		return errors.New("wayland: compositor did not answer")
	}
}

// Close drops the connection (the compositor removes every surface of it).
func (c *Client) Close() {
	c.fail(errors.New("closed"))
	c.conn.Close()
}
