package outbound

import (
	"errors"
	"regexp"
	"strings"

	C "github.com/metacubex/mihomo/constant"
)

var ipwoSessionParams = regexp.MustCompile(`(?:_(?:sid|time)_[0-9]+)+(_|$)`)

func ipwoSessionUsername(username, session string) string {
	if i := strings.Index(username, "_custom_"); i >= 0 {
		return username[:i] + ipwoSessionParams.ReplaceAllString(username[i:], "$1") + session
	}
	return ipwoSessionParams.ReplaceAllString(username, "$1") + session
}

// WithIPWOSession copies the adapter so concurrent connections can use different credentials.
func WithIPWOSession(node C.ProxyAdapter, session string) (C.ProxyAdapter, error) {
	if wrapper, ok := node.(*autoCloseProxyAdapter); ok {
		sessionNode, err := WithIPWOSession(wrapper.ProxyAdapter, session)
		if err != nil {
			return nil, err
		}
		return NewAutoCloseProxyAdapter(sessionNode.(ProxyAdapter)), nil
	}
	switch node := node.(type) {
	case *Socks5:
		if node.user != "" && node.pass != "" {
			copy := *node
			copy.user = ipwoSessionUsername(node.user, session)
			return &copy, nil
		}
	case *Http:
		if node.user != "" && node.pass != "" {
			copy := *node
			copy.user = ipwoSessionUsername(node.user, session)
			return &copy, nil
		}
	}
	return nil, errors.New("IPWO session requires an HTTP or SOCKS5 node with username and password")
}
