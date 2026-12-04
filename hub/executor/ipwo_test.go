package executor

import (
	"testing"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/stretchr/testify/require"
)

func TestIPWOProxyCredentialsFromYAML(t *testing.T) {
	cfg, err := config.Parse([]byte(`
proxies:
  - name: ipwo
    type: http
    server: us.ipwo.net
    port: 7878
    username: "account_custom_zone_GLOBAL_sid_21759976_time_10"
    password: "proxy-pass"
rules:
  - MATCH,DIRECT
`))
	require.NoError(t, err)
	proxy := cfg.Proxies["ipwo"]
	require.NotNil(t, proxy)
	sessionProxy, ok := proxy.(interface {
		WithIPWOSession(string) (C.Proxy, error)
	})
	require.True(t, ok)
	_, err = sessionProxy.WithIPWOSession("_sid_01234567_time_30")
	require.NoError(t, err)
}
