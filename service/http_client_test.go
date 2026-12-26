package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestRelayTransportIsolatesTLSConfig(t *testing.T) {
	previous := common.TLSInsecureSkipVerify
	common.TLSInsecureSkipVerify = true
	t.Cleanup(func() { common.TLSInsecureSkipVerify = previous })

	first, second := newRelayTransport(), newRelayTransport()
	require.NotSame(t, common.InsecureTLSConfig, first.TLSClientConfig)
	require.NotSame(t, first.TLSClientConfig, second.TLSClientConfig)
	require.True(t, first.TLSClientConfig.InsecureSkipVerify)

	// Cloning the first transport initializes its HTTP/2 protocols in place.
	first.Clone()
	require.Empty(t, second.TLSClientConfig.NextProtos)
	require.Empty(t, common.InsecureTLSConfig.NextProtos)
}
