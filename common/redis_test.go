package common

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
)

func TestRedisUpdatesPreserveExpiration(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previous := RDB
	RDB = client
	t.Cleanup(func() { RDB = previous; _ = client.Close() })

	update := func() {
		t.Helper()
		require.NoError(t, RedisIncr("count", 1))
		require.NoError(t, RedisHIncrBy("user", "Quota", -3))
		require.NoError(t, RedisHSetField("user", "Group", "new"))
	}
	update()
	require.Empty(t, server.Keys())
	require.NoError(t, server.Set("count", "4"))
	server.HSet("user", "Quota", "10", "Group", "old")
	update()
	require.Equal(t, "old", server.HGet("user", "Group"))
	require.Equal(t, "10", server.HGet("user", "Quota"))

	const ttl = 1450 * time.Millisecond
	server.SetTTL("count", ttl)
	server.SetTTL("user", ttl)
	update()
	require.Equal(t, ttl, server.TTL("count"))
	require.Equal(t, ttl, server.TTL("user"))
	server.FastForward(time.Second)
	update()
	count, err := server.Get("count")
	require.NoError(t, err)
	require.Equal(t, "6", count)
	require.Equal(t, "4", server.HGet("user", "Quota"))
	require.Equal(t, "new", server.HGet("user", "Group"))
	require.Error(t, RedisHIncrBy("user", "Group", 1))
	server.FastForward(ttl - time.Second)
	update()
	require.Empty(t, server.Keys())
}
