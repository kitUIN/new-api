package common

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	rootcommon "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestServiceTierFromRequestRecognizesOpenAIFastAliases(t *testing.T) {
	tests := []struct {
		name    string
		request dto.Request
		want    string
	}{
		{
			name: "chat fast",
			request: &dto.GeneralOpenAIRequest{
				ServiceTier: []byte(`"fast"`),
			},
			want: "fast",
		},
		{
			name: "chat priority alias",
			request: &dto.GeneralOpenAIRequest{
				ServiceTier: []byte(`"priority"`),
			},
			want: "priority",
		},
		{
			name: "responses fast",
			request: &dto.OpenAIResponsesRequest{
				ServiceTier: "fast",
			},
			want: "fast",
		},
		{
			name:    "chat ultrafast",
			request: &dto.GeneralOpenAIRequest{ServiceTier: []byte(`"ultrafast"`)},
			want:    "ultrafast",
		},
		{
			name:    "responses ultrafast",
			request: &dto.OpenAIResponsesRequest{ServiceTier: "ultrafast"},
			want:    "ultrafast",
		},
		{
			name:    "compact priority",
			request: &dto.OpenAIResponsesCompactionRequest{ServiceTier: "priority"},
			want:    "priority",
		},
		{
			name: "invalid chat tier",
			request: &dto.GeneralOpenAIRequest{
				ServiceTier: []byte(`true`),
			},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, serviceTierFromRequest(tt.request))
		})
	}
}

func TestRefreshOpenAIFastModeBillingRequiresOpenAIPassthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)

	globalSettings := model_setting.GetGlobalSettings()
	originalGlobalPassthrough := globalSettings.PassThroughRequestEnabled
	t.Cleanup(func() {
		globalSettings.PassThroughRequestEnabled = originalGlobalPassthrough
	})

	tests := []struct {
		name                   string
		channelType            int
		tier                   string
		globalPassthrough      bool
		channelBodyPassthrough bool
		allowServiceTier       bool
		wantPassthrough        bool
		wantMultiplier         float64
	}{
		{
			name:             "ultrafast service tier allowance",
			channelType:      constant.ChannelTypeOpenAI,
			tier:             "ultrafast",
			allowServiceTier: true,
			wantPassthrough:  true,
			wantMultiplier:   8,
		},
		{
			name:           "filtered ultrafast request",
			channelType:    constant.ChannelTypeOpenAI,
			tier:           "ultrafast",
			wantMultiplier: 1,
		},
		{
			name:             "ultrafast on non OpenAI channel",
			channelType:      constant.ChannelTypeAzure,
			tier:             "ultrafast",
			allowServiceTier: true,
			wantPassthrough:  true,
			wantMultiplier:   1,
		},
		{
			name:           "filtered fast request",
			channelType:    constant.ChannelTypeOpenAI,
			tier:           "fast",
			wantMultiplier: 1,
		},
		{
			name:             "explicit service tier allowance",
			channelType:      constant.ChannelTypeOpenAI,
			tier:             "fast",
			allowServiceTier: true,
			wantPassthrough:  true,
			wantMultiplier:   OpenAIFastModeBillingMultiplier,
		},
		{
			name:                   "channel body passthrough",
			channelType:            constant.ChannelTypeOpenAI,
			tier:                   "priority",
			channelBodyPassthrough: true,
			wantPassthrough:        true,
			wantMultiplier:         OpenAIFastModeBillingMultiplier,
		},
		{
			name:              "global passthrough",
			channelType:       constant.ChannelTypeOpenAI,
			tier:              "fast",
			globalPassthrough: true,
			wantPassthrough:   true,
			wantMultiplier:    OpenAIFastModeBillingMultiplier,
		},
		{
			name:             "non OpenAI channel",
			channelType:      constant.ChannelTypeAzure,
			tier:             "fast",
			allowServiceTier: true,
			wantPassthrough:  true,
			wantMultiplier:   1,
		},
		{
			name:             "non fast tier",
			channelType:      constant.ChannelTypeOpenAI,
			tier:             "default",
			allowServiceTier: true,
			wantPassthrough:  true,
			wantMultiplier:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			globalSettings.PassThroughRequestEnabled = tt.globalPassthrough

			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			rootcommon.SetContextKey(ctx, constant.ContextKeyChannelType, tt.channelType)
			rootcommon.SetContextKey(ctx, constant.ContextKeyChannelSetting, dto.ChannelSettings{
				PassThroughBodyEnabled: tt.channelBodyPassthrough,
			})
			rootcommon.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{
				AllowServiceTier: tt.allowServiceTier,
			})

			info := &RelayInfo{
				ServiceTier:                  tt.tier,
				ServiceTierBillingMultiplier: 99,
			}
			info.RefreshOpenAIFastModeBilling(ctx)

			require.Equal(t, tt.wantPassthrough, info.ServiceTierPassthroughEnabled)
			require.Equal(t, tt.wantMultiplier, info.GetServiceTierBillingMultiplier())
		})
	}
}

func TestForcedServiceTierDoesNotLeakIntoRetriedChannel(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	rootcommon.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	rootcommon.SetContextKey(ctx, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: true})
	info := &RelayInfo{Request: &dto.OpenAIResponsesRequest{ServiceTier: "ultrafast"}, ServiceTier: "ultrafast"}
	for _, mode := range []dto.ServiceTierMode{dto.ServiceTierFast, dto.ServiceTierUltrafast, dto.ServiceTierDisabled, dto.ServiceTierPassthrough} {
		rootcommon.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{ServiceTierMode: mode})
		info.RefreshOpenAIFastModeBilling(ctx)
		require.Equal(t, "ultrafast", info.ServiceTier)
		require.True(t, info.ShouldStripServiceTierFromBillingInput())
		if mode.IsForced() {
			require.Equal(t, string(mode), info.ForcedServiceTier)
		} else {
			require.Empty(t, info.ForcedServiceTier)
		}
		if mode == dto.ServiceTierPassthrough {
			require.Equal(t, 8.0, info.GetServiceTierBillingMultiplier())
		} else {
			require.Equal(t, 1.0, info.GetServiceTierBillingMultiplier())
		}
	}
}

func TestScheduledServiceTierUsesRequestStartForBothPriceAndPayload(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	rootcommon.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	const at int64 = 1840000021
	for _, tc := range []struct {
		before, after dto.ServiceTierMode
	}{
		{dto.ServiceTierFast, dto.ServiceTierPassthrough},
		{dto.ServiceTierPassthrough, dto.ServiceTierUltrafast},
		{dto.ServiceTierUltrafast, dto.ServiceTierDisabled},
	} {
		rootcommon.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{
			ServiceTierMode: tc.before, ServiceTierSchedule: &dto.ServiceTierSchedule{At: at, Mode: tc.after},
		})
		for _, when := range []time.Time{time.Unix(at, -1), time.Unix(at, 0), time.Unix(at+60, 0)} {
			want := tc.before
			if when.Unix() >= at {
				want = tc.after
			}
			info := GenRelayInfoResponses(ctx, &dto.OpenAIResponsesRequest{ServiceTier: "priority"})
			info.StartTime = when
			info.RefreshOpenAIFastModeBilling(ctx)
			expectedRate := 1.0
			if want == dto.ServiceTierPassthrough {
				expectedRate = OpenAIFastModeBillingMultiplier
			}
			require.Equal(t, expectedRate, info.GetServiceTierBillingMultiplier())
			info.InitChannelMeta(ctx)
			require.Equal(t, expectedRate, info.GetServiceTierBillingMultiplier())
			require.Equal(t, want, info.ChannelOtherSettings.ServiceTierMode)
			if want.IsForced() {
				require.Equal(t, string(want), info.ForcedServiceTier)
			} else {
				require.Empty(t, info.ForcedServiceTier)
			}
		}
	}
}

func TestShouldStripServiceTierFromBillingInput(t *testing.T) {
	require.True(t, (&RelayInfo{
		ServiceTier:                   "fast",
		ServiceTierPassthroughEnabled: false,
	}).ShouldStripServiceTierFromBillingInput())
	require.True(t, (&RelayInfo{
		ServiceTier:                   "fast",
		ServiceTierPassthroughEnabled: true,
		ServiceTierBillingMultiplier:  OpenAIFastModeBillingMultiplier,
	}).ShouldStripServiceTierFromBillingInput())
	require.False(t, (&RelayInfo{
		ServiceTier:                   "default",
		ServiceTierPassthroughEnabled: true,
		ServiceTierBillingMultiplier:  1,
	}).ShouldStripServiceTierFromBillingInput())
}
