package model

import (
	"context"
	"crypto/hmac"
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// T3CodeUsageToken is only accepted by the quota reader. Binding it to the
// current access token lets rotation revoke it without storing another secret.
func T3CodeUsageToken(userID int, accessToken string) string {
	accessToken = strings.TrimSpace(accessToken)
	if userID <= 0 || accessToken == "" || common.CryptoSecret == "" {
		return ""
	}
	id := strconv.Itoa(userID)
	return "t3q1." + id + "." + common.GenerateHMAC("new-api:t3code:usage:v1:"+id+":"+accessToken)
}

// ValidateT3CodeUsageToken never accepts a relay key or a system access token.
// Read revocation and group changes directly from the database on each poll.
func ValidateT3CodeUsageToken(ctx context.Context, token string) (int, string, error) {
	prefix, rest, ok := strings.Cut(token, ".")
	if !ok || prefix != "t3q1" {
		return 0, "", ErrTokenInvalid
	}
	id, signature, ok := strings.Cut(rest, ".")
	userID, err := strconv.Atoi(id)
	if !ok || err != nil || userID <= 0 || len(signature) != 64 {
		return 0, "", ErrTokenInvalid
	}
	var user User
	err = DB.WithContext(ctx).Select("id", "group", "access_token", "role", "status").First(&user, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, "", ErrTokenInvalid
	}
	if err != nil {
		return 0, "", err
	}
	expected := T3CodeUsageToken(user.Id, user.GetAccessToken())
	if !hmac.Equal([]byte(token), []byte(expected)) || user.Status != common.UserStatusEnabled ||
		user.Role < common.RoleCommonUser || !common.IsValidateRole(user.Role) {
		return 0, "", ErrTokenInvalid
	}
	return user.Id, user.Group, nil
}
