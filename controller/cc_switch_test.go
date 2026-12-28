package controller

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestTokenCCSwitchPreferences(t *testing.T) {
	db := setupTokenControllerTestDB(t)
	token := seedToken(t, db, 1, "key", "not-returned")
	old := common.OptionMap
	t.Cleanup(func() { common.OptionMap = old })
	common.OptionMap = map[string]string{
		"CCSwitchProfiles": `{"profiles":[{"id":"one","name":"private","model":"alpha","reasoning_effort":"high","websocket":false}],"default_id":""}`,
		"CCSwitchBindings": `{"default":"one"}`,
	}
	read := func(userID int) tokenAPIResponse {
		ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/", nil, userID)
		ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(token.Id)}}
		GetTokenCCSwitch(ctx)
		return decodeAPIResponse(t, recorder)
	}
	require.False(t, read(2).Success)
	result := read(1)
	require.True(t, result.Success)
	require.JSONEq(t, `{"model":"alpha","reasoning_effort":"high","websocket":false}`, string(result.Data))
	require.NoError(t, db.Model(token).Update("group", "unbound").Error)
	require.Equal(t, "null", string(read(1).Data))
	require.NoError(t, db.AutoMigrate(&model.User{}))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "user", Group: "default"}).Error)
	require.NoError(t, db.Model(token).Update("group", "").Error)
	require.JSONEq(t, string(result.Data), string(read(1).Data))
}
