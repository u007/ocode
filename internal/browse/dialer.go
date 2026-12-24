package browse

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// errPrivateAddr is returned when the guard refuses a connection to a
// private/blocked address. Part 03 maps it to an "SSRF blocked" nav event
// via errors.Is — the error survives net.Dial's *net.OpError wrapping.
var errPrivateAddr = errors.New("browse: connection to private address blocked")

// NewSafeDialer is the exported wrapper of newSafeDialer, used by the cdp
// egress proxy tests and the browse supervisor wiring (Task 05).
func NewSafeDialer(allowPrivate bool) *net.Dialer { return newSafeDialer(allowPrivate) }

// newSafeDialer returns a net.Dialer whose Control hook validates the
// RESOLVED IP the socket is about to connect to. This is the authoritative
// SSRF guard: it runs after DNS resolution, at connect time, so DNS
// rebinding (public at lookup, private at dial) and encoding tricks
// (decimal/octal literals) cannot bypass it — Control only ever sees the
// canonical address the OS is actually dialing. With allowPrivate=true
// (local mode: user-initiated loopback/LAN dev servers) the guard stands
// down.
func newSafeDialer(allowPrivate bool) *net.Dialer {
	return &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			if allowPrivate {
				return nil
			}
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				// Fail closed: an address we cannot classify is never dialed.
				return fmt.Errorf("browse: unparseable dial address %q: %w", address, err)
			}
			if isPrivateIP(ap.Addr()) {
				return fmt.Errorf("%w: %s", errPrivateAddr, ap.Addr())
			}
			return nil
		},
	}
}
