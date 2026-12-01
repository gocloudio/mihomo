package outbound

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/auth"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"
	"github.com/stretchr/testify/require"
)

func TestIPWOSOCKS5Authentication(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	addr := listener.Addr().(*net.TCPAddr)
	node, err := NewSocks5(Socks5Option{
		Name: "ipwo", Server: addr.IP.String(), Port: addr.Port,
		UserName: "account", Password: "proxy-pass",
	})
	require.NoError(t, err)
	proxy, err := WithIPWOSession(node, "_sid_01234567_time_30")
	require.NoError(t, err)
	result := make(chan error, 1)
	deadline := time.Now().Add(5 * time.Second)
	require.NoError(t, listener.SetDeadline(deadline))
	go func() {
		conn, err := listener.AcceptTCP()
		if err != nil {
			result <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(deadline)
		_, _, _, err = socks5.ServerHandshake(conn, auth.NewAuthenticator([]auth.AuthUser{
			{User: "account_sid_01234567_time_30", Pass: "proxy-pass"},
		}))
		result <- err
	}()
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	conn, err := proxy.DialContext(ctx, &C.Metadata{Host: "example.test", DstPort: 443})
	require.NoError(t, <-result)
	require.NoError(t, err)
	require.NoError(t, conn.Close())
}
