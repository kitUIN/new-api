package model

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
)

func TestTimedRatioOptionSendsQQOnlyWhenPriceChanges(t *testing.T) {
	messages := make(chan string, 10)
	qq := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Message string }
		if r.URL.Path != "/api/nachoai/send_group_message" || common.DecodeJson(r.Body, &payload) != nil {
			http.Error(w, "unexpected QQ request", http.StatusBadRequest)
			return
		}
		messages <- payload.Message
	}))
	t.Cleanup(qq.Close)
	address, token, group := common.QQCallbackAddress, common.QQCallbackAccessToken, common.QQNotificationGroup
	common.QQCallbackAddress, common.QQCallbackAccessToken, common.QQNotificationGroup = qq.URL, "test-token", "test-group"
	config := ratio_setting.GetGroupRatioSetting().GroupTimedRatios
	oldRules, err := common.Marshal(config)
	require.NoError(t, err)
	oldOptions, oldWatcher := common.OptionMap, groupTimedRatioWatcher
	common.OptionMap = map[string]string{}
	groupTimedRatioWatcher = &ratio_setting.GroupTimedRatioWatcher{}
	t.Cleanup(func() {
		common.QQCallbackAddress, common.QQCallbackAccessToken, common.QQNotificationGroup = address, token, group
		common.OptionMap, groupTimedRatioWatcher = oldOptions, oldWatcher
		require.NoError(t, common.Unmarshal(oldRules, config))
		require.NoError(t, DB.Delete(&Option{Key: groupTimedRatiosOptionKey}).Error)
	})
	require.NoError(t, common.UnmarshalJsonStr("{}", config))
	notifyGroupTimedRatioChangesLocked() // Establish the same baseline as startup.
	receive := func(want string) {
		t.Helper()
		select {
		case message := <-messages:
			require.Contains(t, message, want)
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for QQ notification")
		}
	}

	require.NoError(t, UpdateOption(groupTimedRatiosOptionKey, `{"default":[{"enabled":true,"kind":"once","start":"2099-01-01T12:00","end":"2099-01-01T13:00","ratio":0}]}`))
	live := `{"default":[{"enabled":true,"kind":"daily","start":"00:00","end":"24:00","ratio":0}]}`
	require.NoError(t, UpdateOption(groupTimedRatiosOptionKey, live))
	receive("* default: 1 -> 0（限时倍率生效")
	require.NoError(t, updateOptionMap(groupTimedRatiosOptionKey, live)) // Database refresh.
	require.Error(t, UpdateOption(groupTimedRatiosOptionKey, "null"))
	require.NoError(t, UpdateOption(groupTimedRatiosOptionKey, "{}"))
	receive("* default: 0 -> 1（限时倍率结束")
	select {
	case message := <-messages:
		t.Fatalf("unexpected QQ notification: %s", message)
	case <-time.After(100 * time.Millisecond):
	}
}
