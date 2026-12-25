package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestListOpenAIAccountsChannelConcurrency(t *testing.T) {
	setupRelayRedis(t, `{"channel_default":7,"channels":{"3":5}}`)
	common.RedisEnabled = false
	require.NoError(t, DB.AutoMigrate(&OpenAIAccount{}))
	account := OpenAIAccount{Identity: t.Name()}
	require.NoError(t, DB.Create(&account).Error)
	defer DB.Delete(&account)
	for i, limit := range []*int{common.GetPointer(2), common.GetPointer(0), common.GetPointer(-1), nil} {
		require.NoError(t, DB.Create(&Channel{Id: i + 1, Status: 1 + i%2, OpenAIAccountID: account.ID, ConcurrencyLimit: limit}).Error)
	}
	key := relayChannelScope(1)
	localRelays.Lock()
	localRelays.scopes[key] = &localScope{running: map[string]bool{"active": true}, waiting: map[string]uint64{"queued": 1}}
	localRelays.Unlock()
	defer func() {
		localRelays.Lock()
		delete(localRelays.scopes, key)
		localRelays.Unlock()
	}()
	accounts, err := ListOpenAIAccounts()
	require.NoError(t, err)
	require.NotEmpty(t, accounts)
	require.Equal(t, account.ID, accounts[0].ID)
	channels := accounts[0].Channels
	require.Len(t, channels, 4)
	for i, limit := range []int{2, 0, 5, 7} {
		ch := channels[i]
		require.Equal(t, i+1, ch.ID)
		require.Equal(t, 1+i%2, ch.Status)
		require.Equal(t, limit, ch.ConcurrencyLimit)
		require.NotNil(t, ch.ConcurrencyUsed)
		require.Equal(t, []int64{2, 0, 0, 0}[i], *ch.ConcurrencyUsed)
	}
}
