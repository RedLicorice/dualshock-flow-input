package wl

import "image"

// Overlay keeps one connection and shows or hides a surface on it. Show reconnects by itself if the compositor went
// away; Hide frees the surface's memory but keeps the (tiny) connection.
type Overlay struct {
	c *Client
	s *Surface
	p Placement
}

// Show draws img, creating the surface if needed (or a new one when the placement changed).
func (o *Overlay) Show(p Placement, img *image.RGBA) error {
	if o.s != nil && o.p != p {
		o.Hide()
	}
	if o.c != nil && o.c.Err() != nil {
		o.Close()
	}
	if o.c == nil {
		c, err := Dial()
		if err != nil {
			return err
		}
		o.c = c
	}
	if o.s == nil {
		s, err := o.c.NewSurface(p)
		if err != nil {
			o.Close()
			return err
		}
		o.s, o.p = s, p
	}
	err := o.s.Draw(img)
	if err != nil && err != ErrBusy {
		o.Close()
	}
	return err
}

// Hide removes the overlay from the screen.
func (o *Overlay) Hide() {
	if o.s != nil {
		o.s.Close()
		o.s = nil
	}
}

// Visible says whether a surface is up.
func (o *Overlay) Visible() bool { return o.s != nil }

// Close drops the surface and the connection.
func (o *Overlay) Close() {
	o.Hide()
	if o.c != nil {
		o.c.Close()
		o.c = nil
	}
}
