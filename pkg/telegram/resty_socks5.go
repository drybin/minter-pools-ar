package telegram

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/drybin/minter-pools-ar/pkg/wrap"
	"github.com/go-resty/resty/v2"
	"golang.org/x/net/proxy"
)

// NewRestyWithSOCKS5 returns a Resty client that connects through a SOCKS5 proxy.
// proxyURL must use socks5:// or socks5h:// (equivalent here), e.g. socks5://127.0.0.1:1080
// or socks5://user:pass@host:1080.
func NewRestyWithSOCKS5(proxyURL string, timeout time.Duration) (*resty.Client, error) {
	u, err := url.Parse(strings.TrimSpace(proxyURL))
	if err != nil {
		return nil, wrap.Errorf("invalid TG_SOCKS5_PROXY: %w", err)
	}
	if u.Scheme != "socks5" && u.Scheme != "socks5h" {
		return nil, wrap.Errorf(`TG_SOCKS5_PROXY must use socks5:// or socks5h:// (got %q)`, u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, wrap.Errorf("TG_SOCKS5_PROXY: host is empty")
	}
	port := u.Port()
	if port == "" {
		port = "1080"
	}
	addr := net.JoinHostPort(host, port)

	var auth *proxy.Auth
	if u.User != nil {
		pw, _ := u.User.Password()
		auth = &proxy.Auth{
			User:     u.User.Username(),
			Password: pw,
		}
	}

	base, err := proxy.SOCKS5("tcp", addr, auth, proxy.Direct)
	if err != nil {
		return nil, wrap.Errorf("TG_SOCKS5_PROXY: %w", err)
	}

	transport := &http.Transport{
		// Do not chain HTTP(S)_PROXY on top of SOCKS dialer.
		Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		DialContext: func(_ context.Context, network, address string) (net.Conn, error) {
			return base.Dial(network, address)
		},
	}

	c := resty.New()
	c.SetTimeout(timeout)
	c.SetTransport(transport)
	return c, nil
}
