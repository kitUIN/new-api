package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const relaySessionContextKey = "relay_session"

var relaySessionLastCleanup atomic.Int64

func relaySessionIdentity(c *gin.Context, modelName, group string) (string, string) {
	if meta, ok := resolveChannelAffinityMeta(c, modelName, group, false); ok {
		// Use the original value, never the group-dependent affinity cache key.
		if meta.KeySourceType == "gjson" {
			return "body:" + meta.KeySourcePath, meta.KeyValue
		}
		return meta.KeySourceType + ":" + meta.KeySourceKey, meta.KeyValue
	}
	for _, header := range []string{"Session_id", "X-Session-ID", "X-Conversation-ID"} {
		if value := strings.TrimSpace(c.GetHeader(header)); value != "" {
			return "header:" + header, value
		}
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return "", ""
	}
	body, err := storage.Bytes()
	if err != nil {
		return "", ""
	}
	for _, path := range []string{"session_id", "conversation_id", "prompt_cache_key", "metadata.session_id", "metadata.user_id"} {
		value := gjson.GetBytes(body, path)
		if value.Type == gjson.String && strings.TrimSpace(value.String()) != "" {
			return "body:" + path, strings.TrimSpace(value.String())
		}
	}
	return "", ""
}

// PrepareRelaySession returns true if the session has already determined
// the routing and billing group, before applying the key's current policies.
func PrepareRelaySession(c *gin.Context, modelName string) (bool, error) {
	userID := c.GetInt("id")
	tokenID := c.GetInt("token_id")
	if userID <= 0 || tokenID <= 0 || modelName == "" {
		return false, nil
	}
	group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	source, value := relaySessionIdentity(c, modelName, group)
	if value == "" {
		return false, nil
	}
	now := time.Now().Unix()
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s:%s", userID, tokenID, source, value))))
	// Bound the displayed key without letting oversized keys bypass the lock.
	if len(value) > 1024 {
		value = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(value)))
	}
	session := &model.RelaySession{
		ID: id, UserID: userID, Username: c.GetString("username"),
		TokenID: tokenID, TokenName: c.GetString("token_name"),
		GroupRevision:   common.GetContextKeyInt(c, constant.ContextKeyTokenGroupRevision),
		RerouteSessions: common.GetContextKeyBool(c, constant.ContextKeyTokenRerouteSessions),
		SessionKey:      value, Source: source, ModelName: modelName,
		RequestedGroup: group, LastGroup: group, CreatedAt: now, LastSeenAt: now,
	}
	if err := model.TouchRelaySession(session); err != nil {
		return false, err
	}
	lastCleanup := relaySessionLastCleanup.Load()
	if now-lastCleanup >= 600 && relaySessionLastCleanup.CompareAndSwap(lastCleanup, now) {
		if err := model.DeleteExpiredRelaySessions(); err != nil {
			common.SysError("relay session cleanup failed: " + err.Error())
		}
	}
	stored, err := model.GetRelaySessionForRouting(id)
	if err != nil {
		return false, err
	}
	return restoreSessionRoute(c, stored, session.GroupRevision, modelName)
}

// PreviewSessionRoute uses an existing session ID from the admin view. It
// never renews a lock, touches an unclaimed row or acknowledges a group edit.
func PreviewSessionRoute(c *gin.Context, id, modelName string, token *model.Token) (bool, error) {
	if id == "" {
		return false, nil
	}
	stored, err := model.GetRelaySessionForRouting(id)
	if err != nil || stored.UserID != token.UserId || stored.TokenID != token.Id {
		return false, errSessionChannelUnavailable
	}
	if token.RerouteSessions && setting.SessionRerouteOnTokenGroupChangeEnabled.Load() && stored.SeenGroupRevision < token.GroupRevision && stored.GroupRevision < token.GroupRevision {
		return false, nil
	}
	return restoreSessionRoute(c, stored, token.GroupRevision, modelName)
}

func restoreSessionRoute(c *gin.Context, stored *model.RelaySession, revision int, modelName string) (bool, error) {
	if stored.GroupRevision > revision || stored.SeenGroupRevision > revision {
		return false, errors.New("令牌分组已变更，请重试")
	}
	c.Set(relaySessionContextKey, stored)
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	target := stored.OverrideGroup
	if target != "" {
		if err := validateRelaySessionGroup(target, userGroup, modelName); err != nil {
			return false, err
		}
		model.TraceGroup(c, "manual", target)
	} else if stored.GroupRevision < revision && stored.LastChannelID > 0 {
		// Keep the old selector for virtual groups so normal member, model,
		// opening-hour and breaker checks still apply. For key-specific lists
		// the old concrete member must remain accessible to this user.
		target = stored.LastGroup
		root := stored.RequestedGroup
		if ratio_setting.IsGroupCombination(root) || root == "auto" || IsRuleAutoGroup(root) {
			target = root
		}
		if !GroupInUserUsableGroups(userGroup, target) ||
			(!ratio_setting.ContainsGroupRatio(target) && target != "auto" && !IsRuleAutoGroup(target)) {
			return false, errSessionChannelUnavailable
		}
		model.TraceGroup(c, "resume", target)
	} else {
		return false, nil
	}
	common.SetContextKey(c, constant.ContextKeyUsingGroup, target)
	common.SetContextKey(c, constant.ContextKeyTokenGroup, target)
	common.SetContextKey(c, constant.ContextKeyTokenModelGroupCombinationEnabled, false)
	return true, nil
}

func currentRelaySession(c *gin.Context) *model.RelaySession {
	if c == nil {
		return nil
	}
	value, _ := c.Get(relaySessionContextKey)
	session, _ := value.(*model.RelaySession)
	return session
}

var errSessionChannelUnavailable = errors.New("会话锁定的渠道不可用，请联系管理员在活跃会话中修改渠道")

func lockedRelaySession(c *gin.Context) *model.RelaySession {
	if s := currentRelaySession(c); s != nil && s.LastChannelID > 0 {
		return s
	}
	return nil
}

func RefreshRelaySessionActivity(c *gin.Context, at time.Time) {
	if session := lockedRelaySession(c); session != nil {
		if err := session.RefreshActivity(at.Unix()); err != nil {
			common.SysError("relay session activity update failed: " + err.Error())
		}
	}
}

// Routes without an admission draw must claim before dialing. Never write
// back the channel on completion, which could undo a concurrent admin edit.
func ClaimRelaySessionRoute(c *gin.Context) error {
	session := currentRelaySession(c)
	if session == nil {
		return nil
	}
	group := common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	if group == "" {
		group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	}
	channelID := common.GetContextKeyInt(c, constant.ContextKeyChannelId)
	if session.LastChannelID == 0 {
		if err := session.ClaimRoute(group, channelID); err != nil {
			return err
		}
	}
	if session.LastGroup == group && session.LastChannelID != channelID && c.GetInt(quotaRotationKey) == channelID && !routing.IsPreview(c) {
		if err := session.RotateQuotaChannel(channelID); err != nil {
			return err
		}
	}
	if session.LastChannelID != channelID || session.LastGroup != group {
		return errSessionChannelUnavailable
	}
	if r := routing.From(c); r != nil {
		r.Decision.SessionLocked = true
	}
	return nil
}

func validateRelaySessionGroup(group, userGroup, modelName string) error {
	if !ratio_setting.ContainsGroupRatio(group) || ratio_setting.IsGroupCombination(group) || group == "auto" || IsRuleAutoGroup(group) {
		return errors.New("请选择有效的普通分组")
	}
	if !GroupInUserUsableGroups(userGroup, group) {
		return fmt.Errorf("用户无权访问 %s 分组", group)
	}
	if !model.HasAvailableChannelForGroupModel(group, modelName) {
		return fmt.Errorf("分组 %s 没有模型 %s 的可用渠道", group, modelName)
	}
	return nil
}

func GetRelaySessionGroups(session *model.RelaySession) ([]string, error) {
	user, err := model.GetUserById(session.UserID, false)
	if err != nil {
		return nil, err
	}
	groups := make([]string, 0)
	for group := range GetUserUsableGroups(user.Group) {
		if validateRelaySessionGroup(group, user.Group, session.ModelName) == nil {
			groups = append(groups, group)
		}
	}
	sort.Strings(groups)
	return groups, nil
}

func SetRelaySessionGroup(session *model.RelaySession, group string) error {
	if session.LastChannelID > 0 {
		return errors.New("会话已锁定，请同时指定目标分组和渠道")
	}
	if group != "" {
		user, err := model.GetUserById(session.UserID, false)
		if err != nil {
			return err
		}
		if err := validateRelaySessionGroup(group, user.Group, session.ModelName); err != nil {
			return err
		}
	}
	updated, err := model.UpdateRelaySessionGroup(session.ID, group)
	if err != nil {
		return err
	}
	if !updated {
		return errors.New("会话已过期，请刷新后重试")
	}
	return nil
}
