package telegram_test

import (
	"testing"
	"time"

	"github.com/drybin/minter-pools-ar/pkg/telegram"
	"github.com/stretchr/testify/require"
)

func TestNewRestyWithSOCKS5_BadScheme(t *testing.T) {
	_, err := telegram.NewRestyWithSOCKS5("http://127.0.0.1:1080", time.Second)
	require.Error(t, err)
}

func TestNewRestyWithSOCKS5_EmptyHost(t *testing.T) {
	_, err := telegram.NewRestyWithSOCKS5("socks5://", time.Second)
	require.Error(t, err)
}

func TestNewRestyWithSOCKS5_OK(t *testing.T) {
	c, err := telegram.NewRestyWithSOCKS5("socks5://127.0.0.1:9", time.Second)
	require.NoError(t, err)
	require.NotNil(t, c)
}

func TestNewRestyWithSOCKS5_SOCKS5h(t *testing.T) {
	c, err := telegram.NewRestyWithSOCKS5("socks5h://127.0.0.1:9", time.Second)
	require.NoError(t, err)
	require.NotNil(t, c)
}
