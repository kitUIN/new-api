package model

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

const testCCProfiles = `{"profiles":[
	{"id":"a","name":"A","model":"alpha","reasoning_effort":"high","websocket":true},
	{"id":"b","name":"B","model":"beta","reasoning_effort":"xhigh","context_window":1000000,"auto_compact_token_limit":900000,"websocket":false}
],"default_id":"a"}`

func TestCCSwitchOptions(t *testing.T) {
	old := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() {
		common.OptionMap = old
		require.NoError(t, DB.Where(commonKeyCol+" IN ?", []string{ccProfilesKey, ccBindingsKey}).Delete(&Option{}).Error)
	})
	require.Nil(t, ResolveCCSwitchPreferences("vip"))
	require.NoError(t, UpdateOption(ccProfilesKey, testCCProfiles))
	require.NoError(t, UpdateOption(ccBindingsKey, `{"vip":"b"}`))
	require.Equal(t, "alpha", ResolveCCSwitchPreferences("other").Model)
	require.True(t, ResolveCCSwitchPreferences("other").WebSocket)
	vip := ResolveCCSwitchPreferences("vip")
	require.Equal(t, "beta", vip.Model)
	require.False(t, vip.WebSocket)
	require.EqualValues(t, 900000, *vip.AutoCompactTokenLimit)

	for _, change := range [][2]string{
		{"900000", "900001"}, {"1000000", "-1"}, {"900000", "1.5"},
		{"xhigh", "unsupported"}, {"alpha", " "}, {`"b"`, `"a"`}, {`"B"`, `"A"`},
		{`"default_id":"a"`, `"default_id":"missing"`},
	} {
		require.Error(t, UpdateOption(ccProfilesKey, strings.Replace(testCCProfiles, change[0], change[1], 1)))
	}
	require.Error(t, UpdateOption(ccBindingsKey, `{"vip":"missing"}`))
	require.Error(t, UpdateOption(ccProfilesKey, emptyCCProfiles))
	require.Equal(t, testCCProfiles, common.OptionMap[ccProfilesKey])
	var saved []Option
	require.NoError(t, DB.Find(&saved, commonKeyCol+" IN ?", []string{ccProfilesKey, ccBindingsKey}).Error)
	require.Len(t, saved, 2)
	common.OptionMap = map[string]string{}
	require.NoError(t, applyCCSwitchOptions(saved, false))
	require.Equal(t, vip, ResolveCCSwitchPreferences("vip"))
	require.NoError(t, UpdateOption(ccBindingsKey, "{}"))
	require.Equal(t, "alpha", ResolveCCSwitchPreferences("vip").Model)
	require.NoError(t, UpdateOption(ccProfilesKey, emptyCCProfiles))
	require.Nil(t, ResolveCCSwitchPreferences("vip"))
}
