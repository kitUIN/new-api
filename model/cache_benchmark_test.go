package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func BenchmarkUserCacheMiss(b *testing.B) {
	redis := common.RedisEnabled
	common.RedisEnabled = false
	b.Cleanup(func() { common.RedisEnabled = redis })
	for _, n := range []int{0, 32} {
		b.Run(fmt.Sprintf("lots=%d", n), func(b *testing.B) {
			user := User{Username: "bench-user", AffCode: "bench-user", Group: "bench", Quota: 100}
			for i := range n {
				expiry := common.GetTimestamp() + int64(i+1)*86400
				user.TemporaryLots = append(user.TemporaryLots, types.TemporaryLot{Quota: 1, Description: "grant", ExpiresAt: expiry})
				user.DividendQuota++
			}
			if n > 0 {
				user.NextQuotaExpiry = user.TemporaryLots[0].ExpiresAt
			}
			require.NoError(b, DB.Create(&user).Error)
			b.Cleanup(func() { require.NoError(b, DB.Unscoped().Delete(&user).Error) })
			b.ReportAllocs()
			for b.Loop() {
				base, err := GetUserCache(user.Id)
				if err != nil || base.Quota != user.Quota+user.DividendQuota {
					b.Fatalf("unexpected cache result: %v, %v", base, err)
				}
			}
		})
	}
}

func BenchmarkCachedChannelDraw(b *testing.B) {
	enabled, groups, channels := common.MemoryCacheEnabled, group2model2channels, channelsIDM
	common.MemoryCacheEnabled = true
	b.Cleanup(func() { common.MemoryCacheEnabled, group2model2channels, channelsIDM = enabled, groups, channels })
	for _, n := range []int{1, 16, 128} {
		b.Run(fmt.Sprintf("channels=%d", n), func(b *testing.B) {
			ids := make([]int, n)
			channelsIDM = make(map[int]*Channel, n)
			for i := range ids {
				ids[i] = i + 1
				channelsIDM[i+1] = &Channel{Id: i + 1, Status: common.ChannelStatusEnabled,
					Priority: common.GetPointer(-int64(i / 8)), Weight: common.GetPointer(uint(i + 1))}
			}
			group2model2channels = map[string]map[string][]int{"bench": {"m": ids}}
			b.ReportAllocs()
			for b.Loop() {
				ch, err := GetRandomSatisfiedChannel("bench", "m", 0)
				if err != nil || ch == nil || ch.Id > 8 {
					b.Fatalf("unexpected channel: %v, %v", ch, err)
				}
			}
		})
	}
}
