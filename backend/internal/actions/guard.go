package actions

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

var ErrBlockedAddress = errors.New("webhook address is private or internal, which is not allowed")

var (
	publicIPv6     = netip.MustParsePrefix("2000::/3")
	reservedRanges = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
	}
)

func isPublicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	if addr.Is6() && !publicIPv6.Contains(addr) {
		return false
	}
	return !slices.ContainsFunc(reservedRanges, func(p netip.Prefix) bool { return p.Contains(addr) })
}

func refusePrivateAddress(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil || !isPublicAddress(target.Addr()) {
		return ErrBlockedAddress
	}
	return nil
}

func NewPublicWebhookClient(allowedHosts []string) *http.Client {
	trusted := &net.Dialer{Timeout: webhookTimeout, KeepAlive: 30 * time.Second}
	guarded := &net.Dialer{Timeout: webhookTimeout, KeepAlive: 30 * time.Second, Control: refusePrivateAddress}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if slices.Contains(allowedHosts, address) {
			return trusted.DialContext(ctx, network, address)
		}
		return guarded.DialContext(ctx, network, address)
	}

	client := NewWebhookClient()
	client.Transport = transport
	return client
}
