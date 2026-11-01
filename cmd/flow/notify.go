package main

import (
	"net"
	"os"
	"strconv"
	"time"
)

// heartbeat speaks the systemd notify protocol by hand (one datagram on $NOTIFY_SOCKET): "ready" when the virtual
// keyboard exists, and a watchdog ping from the main loop, so a hung daemon is killed and the pad grab goes with it.
type heartbeat struct {
	conn     net.Conn
	every    time.Duration
	lastPing time.Time
}

func newHeartbeat() *heartbeat {
	h := &heartbeat{}
	addr := os.Getenv("NOTIFY_SOCKET")
	if addr == "" {
		return h
	}
	if addr[0] == '@' {
		addr = "\x00" + addr[1:]
	}
	if c, err := net.Dial("unixgram", addr); err == nil {
		h.conn = c
	}
	if us, err := strconv.ParseInt(os.Getenv("WATCHDOG_USEC"), 10, 64); err == nil && us > 0 {
		h.every = time.Duration(us) * time.Microsecond / 3
	}
	return h
}

func (h *heartbeat) send(s string) {
	if h.conn != nil {
		_, _ = h.conn.Write([]byte(s))
	}
}

func (h *heartbeat) ready()    { h.send("READY=1") }
func (h *heartbeat) stopping() { h.send("STOPPING=1") }

// ping is called every second by the main loop; it only notifies when the watchdog interval asks.
func (h *heartbeat) ping() {
	if h.every > 0 && time.Since(h.lastPing) >= h.every {
		h.lastPing = time.Now()
		h.send("WATCHDOG=1")
	}
}
