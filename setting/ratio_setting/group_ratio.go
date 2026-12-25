package ratio_setting

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/types"
	"github.com/expr-lang/expr"
)

var defaultGroupRatio = map[string]float64{
	"default": 1,
	"vip":     1,
	"svip":    1,
}

var groupRatioMap = types.NewRWMap[string, float64]()

var defaultGroupGroupRatio = map[string]map[string]float64{
	"vip": {
		"edit_this": 0.9,
	},
}

var groupGroupRatioMap = types.NewRWMap[string, map[string]float64]()

const (
	UpstreamGroupRatioBindingSourceChannel  = "channel"
	UpstreamGroupRatioBindingSourceProvider = "provider"
)

type UpstreamGroupRatioBinding struct {
	SourceType       string  `json:"source_type"`
	SourceID         int     `json:"source_id"`
	UpstreamGroup    string  `json:"upstream_group"`
	Offset           float64 `json:"offset,omitempty"`
	OffsetExpression string  `json:"-"`
}

func (binding *UpstreamGroupRatioBinding) UnmarshalJSON(data []byte) error {
	var payload struct {
		SourceType       string          `json:"source_type"`
		SourceID         int             `json:"source_id"`
		UpstreamGroup    string          `json:"upstream_group"`
		Offset           json.RawMessage `json:"offset"`
		OffsetExpression string          `json:"offset_expr"`
	}
	if err := common.Unmarshal(data, &payload); err != nil {
		return err
	}

	binding.SourceType = payload.SourceType
	binding.SourceID = payload.SourceID
	binding.UpstreamGroup = payload.UpstreamGroup
	binding.OffsetExpression = strings.TrimSpace(payload.OffsetExpression)
	binding.Offset = 0

	if len(payload.Offset) == 0 || common.GetJsonType(payload.Offset) == "null" {
		return nil
	}
	switch common.GetJsonType(payload.Offset) {
	case "string":
		var offsetExpression string
		if err := common.Unmarshal(payload.Offset, &offsetExpression); err != nil {
			return err
		}
		binding.OffsetExpression = strings.TrimSpace(offsetExpression)
	case "number":
		if err := common.Unmarshal(payload.Offset, &binding.Offset); err != nil {
			return err
		}
	default:
		return errors.New("upstream group ratio binding offset must be a number or expression string")
	}
	return nil
}

func (binding UpstreamGroupRatioBinding) MarshalJSON() ([]byte, error) {
	payload := map[string]interface{}{
		"source_type":    binding.SourceType,
		"source_id":      binding.SourceID,
		"upstream_group": binding.UpstreamGroup,
	}
	if expression := strings.TrimSpace(binding.OffsetExpression); expression != "" {
		payload["offset"] = expression
	} else if binding.Offset != 0 {
		payload["offset"] = binding.Offset
	}
	return common.Marshal(payload)
}

var upstreamGroupRatioBindingMap = types.NewRWMap[string, UpstreamGroupRatioBinding]()

const (
	GroupTypeBilling = "billing"
	GroupTypeUser    = "user"
)

var groupTypesMap = types.NewRWMap[string, string]()

type GroupCombinationMember struct {
	Group  string   `json:"group"`
	Models []string `json:"models"`
}

// GroupCombinationConfig accepts both the current ordered-member format and
// the legacy model-to-channel format. Updates are parsed into temporary maps
// first so malformed configuration cannot clear the active routes.
type GroupCombinationConfig struct {
	mutex        sync.RWMutex
	members      map[string][]GroupCombinationMember
	signatures   map[string]string
	legacyRoutes map[string]map[string]int
}

func newGroupCombinationConfig() *GroupCombinationConfig {
	return &GroupCombinationConfig{
		members:      make(map[string][]GroupCombinationMember),
		legacyRoutes: make(map[string]map[string]int),
	}
}

func cloneGroupCombinationMembers(source map[string][]GroupCombinationMember) map[string][]GroupCombinationMember {
	cloned := make(map[string][]GroupCombinationMember, len(source))
	for group, members := range source {
		memberCopies := make([]GroupCombinationMember, len(members))
		for i, member := range members {
			memberCopies[i] = GroupCombinationMember{
				Group:  member.Group,
				Models: append([]string(nil), member.Models...),
			}
		}
		cloned[group] = memberCopies
	}
	return cloned
}

func cloneLegacyGroupCombinationRoutes(source map[string]map[string]int) map[string]map[string]int {
	cloned := make(map[string]map[string]int, len(source))
	for group, routes := range source {
		routeCopies := make(map[string]int, len(routes))
		for modelName, channelID := range routes {
			routeCopies[modelName] = channelID
		}
		cloned[group] = routeCopies
	}
	return cloned
}

func parseGroupCombinations(jsonStr string) (map[string][]GroupCombinationMember, map[string]map[string]int, error) {
	if common.GetJsonType(json.RawMessage(jsonStr)) != "object" {
		return nil, nil, errors.New("group combinations must be a JSON object")
	}

	rawCombinations := make(map[string]json.RawMessage)
	if err := common.Unmarshal([]byte(jsonStr), &rawCombinations); err != nil {
		return nil, nil, err
	}

	members := make(map[string][]GroupCombinationMember)
	legacyRoutes := make(map[string]map[string]int)
	for group, rawValue := range rawCombinations {
		switch common.GetJsonType(rawValue) {
		case "array":
			var groupMembers []GroupCombinationMember
			if err := common.Unmarshal(rawValue, &groupMembers); err != nil {
				return nil, nil, fmt.Errorf("invalid combination members for %s: %w", group, err)
			}
			members[group] = groupMembers
		case "object":
			var routes map[string]int
			if err := common.Unmarshal(rawValue, &routes); err != nil {
				return nil, nil, fmt.Errorf("invalid legacy combination routes for %s: %w", group, err)
			}
			legacyRoutes[group] = routes
		default:
			return nil, nil, fmt.Errorf("combination group %s must use an array or object", group)
		}
	}

	if err := validateGroupCombinationMembers(members, legacyRoutes); err != nil {
		return nil, nil, err
	}
	if err := validateLegacyGroupCombinationRoutes(legacyRoutes); err != nil {
		return nil, nil, err
	}
	return members, legacyRoutes, nil
}

func buildMemberSignatures(combinations map[string][]GroupCombinationMember) map[string]string {
	recordsByGroup := make(map[string][]string)
	for rootGroup, members := range combinations {
		for index, member := range members {
			models := append([]string(nil), member.Models...)
			sort.Strings(models)
			recordsByGroup[member.Group] = append(recordsByGroup[member.Group], strings.Join([]string{
				rootGroup,
				strconv.Itoa(index),
				strings.Join(models, "\x00"),
			}, "\x00"))
		}
	}

	signatures := make(map[string]string, len(recordsByGroup))
	for group, records := range recordsByGroup {
		sort.Strings(records)
		signatures[group] = common.Sha1([]byte(strings.Join(records, "\x01")))
	}
	return signatures
}

// Signatures are published with the configuration, never recomputed per request.
func GroupCombinationMemberSignature(group string) (string, bool) {
	cfg := groupRatioSetting.GroupCombinations
	if cfg == nil {
		return "", false
	}
	cfg.mutex.RLock()
	defer cfg.mutex.RUnlock()
	signature, ok := cfg.signatures[group]
	return signature, ok
}

func GroupCombinationSignatures() map[string]string {
	cfg := groupRatioSetting.GroupCombinations
	if cfg == nil {
		return nil
	}
	cfg.mutex.RLock()
	defer cfg.mutex.RUnlock()
	return maps.Clone(cfg.signatures)
}

func (c *GroupCombinationConfig) replace(members map[string][]GroupCombinationMember, legacyRoutes map[string]map[string]int) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.members = cloneGroupCombinationMembers(members)
	c.signatures = buildMemberSignatures(c.members)
	c.legacyRoutes = cloneLegacyGroupCombinationRoutes(legacyRoutes)
}

func (c *GroupCombinationConfig) UnmarshalJSON(data []byte) error {
	members, legacyRoutes, err := parseGroupCombinations(string(data))
	if err != nil {
		return err
	}
	c.replace(members, legacyRoutes)
	return nil
}

func (c *GroupCombinationConfig) MarshalJSON() ([]byte, error) {
	if c == nil {
		return common.Marshal(map[string]any{})
	}
	c.mutex.RLock()
	defer c.mutex.RUnlock()

	combined := make(map[string]any, len(c.members)+len(c.legacyRoutes))
	for group, members := range cloneGroupCombinationMembers(c.members) {
		combined[group] = members
	}
	for group, routes := range cloneLegacyGroupCombinationRoutes(c.legacyRoutes) {
		combined[group] = routes
	}
	return common.Marshal(combined)
}

// GroupCombinations maps a selectable combination group to ordered concrete
// groups and the models each group may serve. Billing and logging use the
// selected concrete group.
var groupCombinations = newGroupCombinationConfig()

var defaultGroupSpecialUsableGroup = map[string]map[string]string{
	"vip": {
		"append_1":   "vip_special_group_1",
		"-:remove_1": "vip_removed_group_1",
	},
}

type GroupRatioSetting struct {
	GroupDrawingResolutions    *GroupDrawingResolutionsConfig                  `json:"group_drawing_resolutions"`
	SubscriptionModelRatios    *types.RWMap[string, map[string]float64]        `json:"subscription_model_ratios"`
	GroupTimedRatios           *GroupTimedRatioConfig                          `json:"group_timed_ratios"`
	GroupOpeningHours          *GroupOpeningHoursConfig                        `json:"group_opening_hours"`
	GroupRatio                 *types.RWMap[string, float64]                   `json:"group_ratio"`
	GroupGroupRatio            *types.RWMap[string, map[string]float64]        `json:"group_group_ratio"`
	GroupSpecialUsableGroup    *types.RWMap[string, map[string]string]         `json:"group_special_usable_group"`
	UpstreamGroupRatioBindings *types.RWMap[string, UpstreamGroupRatioBinding] `json:"upstream_group_ratio_bindings"`
	GroupTypes                 *types.RWMap[string, string]                    `json:"group_types"`
	GroupCombinations          *GroupCombinationConfig                         `json:"group_combinations"`
}

var groupRatioSetting GroupRatioSetting

func init() {
	groupSpecialUsableGroup := types.NewRWMap[string, map[string]string]()
	groupSpecialUsableGroup.AddAll(defaultGroupSpecialUsableGroup)

	groupRatioMap.AddAll(defaultGroupRatio)
	groupGroupRatioMap.AddAll(defaultGroupGroupRatio)

	groupRatioSetting = GroupRatioSetting{
		GroupDrawingResolutions:    &GroupDrawingResolutionsConfig{},
		SubscriptionModelRatios:    types.NewRWMap[string, map[string]float64](),
		GroupTimedRatios:           &GroupTimedRatioConfig{},
		GroupOpeningHours:          &GroupOpeningHoursConfig{},
		GroupSpecialUsableGroup:    groupSpecialUsableGroup,
		GroupRatio:                 groupRatioMap,
		GroupGroupRatio:            groupGroupRatioMap,
		UpstreamGroupRatioBindings: upstreamGroupRatioBindingMap,
		GroupTypes:                 groupTypesMap,
		GroupCombinations:          groupCombinations,
	}

	config.GlobalConfig.Register("group_ratio_setting", &groupRatioSetting)
}

func GetGroupRatioSetting() *GroupRatioSetting {
	if groupRatioSetting.GroupSpecialUsableGroup == nil {
		groupRatioSetting.GroupSpecialUsableGroup = types.NewRWMap[string, map[string]string]()
		groupRatioSetting.GroupSpecialUsableGroup.AddAll(defaultGroupSpecialUsableGroup)
	}
	if groupRatioSetting.UpstreamGroupRatioBindings == nil {
		groupRatioSetting.UpstreamGroupRatioBindings = upstreamGroupRatioBindingMap
	}
	if groupRatioSetting.GroupTypes == nil {
		groupRatioSetting.GroupTypes = groupTypesMap
	}
	if groupRatioSetting.GroupCombinations == nil {
		groupRatioSetting.GroupCombinations = groupCombinations
	}
	return &groupRatioSetting
}

func GetGroupType(name string) string {
	if groupRatioSetting.GroupTypes == nil {
		return GroupTypeBilling
	}
	t, ok := groupRatioSetting.GroupTypes.Get(name)
	if !ok {
		return GroupTypeBilling
	}
	return t
}

// SubscriptionModelRatio returns a request-local copy of an exact model override.
func SubscriptionModelRatio(group, model string) *float64 {
	if groupRatioSetting.SubscriptionModelRatios == nil {
		return nil
	}
	ratios, _ := groupRatioSetting.SubscriptionModelRatios.Get(group)
	ratio, ok := ratios[model]
	if !ok || ratio == 1 {
		return nil
	}
	return &ratio
}

func CheckSubscriptionModelRatios(value string) error {
	var groups map[string]map[string]*float64
	if err := common.UnmarshalJsonStr(value, &groups); err != nil {
		return err
	}
	if groups == nil {
		return errors.New("正价订阅倍率必须为 JSON 对象")
	}
	for group, models := range groups {
		if strings.TrimSpace(group) == "" || group != strings.TrimSpace(group) || models == nil {
			return errors.New("请指定分组和模型倍率")
		}
		for model, ratio := range models {
			if strings.TrimSpace(model) == "" || model != strings.TrimSpace(model) || strings.Contains(model, "*") || ratio == nil || *ratio < 0 {
				return fmt.Errorf("分组 %s 需要指定具体模型和非负的正价订阅倍率", group)
			}
		}
	}
	return nil
}

func GetGroupTypesCopy() map[string]string {
	if groupRatioSetting.GroupTypes == nil {
		return map[string]string{}
	}
	return groupRatioSetting.GroupTypes.ReadAll()
}

func GroupTypes2JSONString() string {
	if groupRatioSetting.GroupTypes == nil {
		return "{}"
	}
	return groupRatioSetting.GroupTypes.MarshalJSONString()
}

func CheckGroupTypes(jsonStr string) error {
	groupTypes := make(map[string]string)
	if err := common.Unmarshal([]byte(jsonStr), &groupTypes); err != nil {
		return err
	}
	for group, groupType := range groupTypes {
		switch groupType {
		case GroupTypeBilling, GroupTypeUser:
		default:
			return fmt.Errorf("invalid group type for %s: %s", group, groupType)
		}
	}
	return nil
}

func UpdateGroupTypesByJSONString(jsonStr string) error {
	if err := CheckGroupTypes(jsonStr); err != nil {
		return err
	}
	if groupRatioSetting.GroupTypes == nil {
		groupRatioSetting.GroupTypes = groupTypesMap
	}
	return types.LoadFromJsonString(groupRatioSetting.GroupTypes, jsonStr)
}

func GetGroupCombinationsCopy() map[string][]GroupCombinationMember {
	if groupRatioSetting.GroupCombinations == nil {
		return map[string][]GroupCombinationMember{}
	}
	groupRatioSetting.GroupCombinations.mutex.RLock()
	defer groupRatioSetting.GroupCombinations.mutex.RUnlock()
	return cloneGroupCombinationMembers(groupRatioSetting.GroupCombinations.members)
}

func GetLegacyGroupCombinationsCopy() map[string]map[string]int {
	if groupRatioSetting.GroupCombinations == nil {
		return map[string]map[string]int{}
	}
	groupRatioSetting.GroupCombinations.mutex.RLock()
	defer groupRatioSetting.GroupCombinations.mutex.RUnlock()
	return cloneLegacyGroupCombinationRoutes(groupRatioSetting.GroupCombinations.legacyRoutes)
}

func GroupCombinations2JSONString() string {
	if groupRatioSetting.GroupCombinations == nil {
		return "{}"
	}
	data, err := common.Marshal(groupRatioSetting.GroupCombinations)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func IsGroupCombination(group string) bool {
	if groupRatioSetting.GroupCombinations == nil {
		return false
	}
	groupRatioSetting.GroupCombinations.mutex.RLock()
	defer groupRatioSetting.GroupCombinations.mutex.RUnlock()
	_, hasMembers := groupRatioSetting.GroupCombinations.members[group]
	_, hasLegacyRoutes := groupRatioSetting.GroupCombinations.legacyRoutes[group]
	return hasMembers || hasLegacyRoutes
}

func IsLegacyGroupCombination(group string) bool {
	if groupRatioSetting.GroupCombinations == nil {
		return false
	}
	groupRatioSetting.GroupCombinations.mutex.RLock()
	defer groupRatioSetting.GroupCombinations.mutex.RUnlock()
	_, ok := groupRatioSetting.GroupCombinations.legacyRoutes[group]
	return ok
}

func GetGroupCombinationMembers(group string) ([]GroupCombinationMember, bool) {
	if groupRatioSetting.GroupCombinations == nil {
		return nil, false
	}
	groupRatioSetting.GroupCombinations.mutex.RLock()
	members, configured := groupRatioSetting.GroupCombinations.members[group]
	groupRatioSetting.GroupCombinations.mutex.RUnlock()
	if !configured {
		return nil, false
	}
	memberCopies := make([]GroupCombinationMember, len(members))
	for i, member := range members {
		memberCopies[i] = GroupCombinationMember{
			Group:  member.Group,
			Models: append([]string(nil), member.Models...),
		}
	}
	return memberCopies, true
}

func GetGroupCombinationChannelID(group, modelName string) (int, bool, bool) {
	if groupRatioSetting.GroupCombinations == nil {
		return 0, false, false
	}
	groupRatioSetting.GroupCombinations.mutex.RLock()
	routes, configured := groupRatioSetting.GroupCombinations.legacyRoutes[group]
	if configured {
		routes = cloneLegacyGroupCombinationRoutes(map[string]map[string]int{group: routes})[group]
	}
	groupRatioSetting.GroupCombinations.mutex.RUnlock()
	if !configured {
		return 0, false, false
	}
	if channelID, ok := routes[modelName]; ok {
		return channelID, true, true
	}
	normalizedModel := FormatMatchingModelName(modelName)
	if normalizedModel != "" && normalizedModel != modelName {
		if channelID, ok := routes[normalizedModel]; ok {
			return channelID, true, true
		}
	}
	return 0, true, false
}

// GroupCombinationHasOwnGroup identifies legacy overlays that explicitly keep
// the original group as a member. Pure virtual combinations cannot route there.
func GroupCombinationHasOwnGroup(group string, members []GroupCombinationMember) bool {
	for _, member := range members {
		if member.Group == group {
			return true
		}
	}
	return false
}

// GroupCombinationMembersForModel preserves routing order. An overlay can use
// its original group only when no explicit route matches the model.
func GroupCombinationMembersForModel(group, modelName string, members []GroupCombinationMember) []GroupCombinationMember {
	candidates := make([]GroupCombinationMember, 0, len(members))
	for _, member := range members {
		if GroupCombinationMemberSupportsModel(member, modelName) {
			candidates = append(candidates, member)
		}
	}
	if len(candidates) == 0 && GroupCombinationHasOwnGroup(group, members) {
		candidates = append(candidates, GroupCombinationMember{Group: group, Models: []string{modelName}})
	}
	return candidates
}

func GroupCombinationMemberSupportsModel(member GroupCombinationMember, modelName string) bool {
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return false
	}
	normalizedModel := FormatMatchingModelName(modelName)
	for _, selectedModel := range member.Models {
		if selectedModel == modelName || (normalizedModel != modelName && selectedModel == normalizedModel) {
			return true
		}
	}
	return false
}

func validateGroupCombinationMembers(combinations map[string][]GroupCombinationMember, legacyRoutes map[string]map[string]int) error {
	for group, members := range combinations {
		if strings.TrimSpace(group) == "" || strings.TrimSpace(group) != group {
			return errors.New("combination group name cannot be empty or contain surrounding whitespace")
		}
		if group == "auto" || constant.IsRuleAutoGroup(group) {
			return errors.New("automatic groups cannot be configured as combination groups")
		}
		if len(members) < 2 {
			return errors.New("combination group must contain at least two member groups: " + group)
		}
		seenMemberGroups := make(map[string]struct{}, len(members))
		for _, member := range members {
			memberGroup := member.Group
			if strings.TrimSpace(memberGroup) == "" || strings.TrimSpace(memberGroup) != memberGroup {
				return errors.New("combination member group cannot be empty or contain surrounding whitespace: " + group)
			}
			if memberGroup == "auto" || constant.IsRuleAutoGroup(memberGroup) {
				return fmt.Errorf("automatic groups cannot be combination members: %s/%s", group, memberGroup)
			}
			_, isMemberCombination := combinations[memberGroup]
			_, isLegacyCombination := legacyRoutes[memberGroup]
			if memberGroup != group && (isMemberCombination || isLegacyCombination) {
				return fmt.Errorf("combination groups cannot be nested: %s/%s", group, memberGroup)
			}
			if _, exists := seenMemberGroups[memberGroup]; exists {
				return fmt.Errorf("combination group cannot contain duplicate members: %s/%s", group, memberGroup)
			}
			seenMemberGroups[memberGroup] = struct{}{}
			if len(member.Models) == 0 {
				return fmt.Errorf("combination member group must select at least one model: %s/%s", group, memberGroup)
			}
			seenModels := make(map[string]struct{}, len(member.Models))
			for _, modelName := range member.Models {
				if strings.TrimSpace(modelName) == "" || strings.TrimSpace(modelName) != modelName {
					return fmt.Errorf("combination member model cannot be empty or contain surrounding whitespace: %s/%s", group, memberGroup)
				}
				if _, exists := seenModels[modelName]; exists {
					return fmt.Errorf("combination member group cannot contain duplicate models: %s/%s/%s", group, memberGroup, modelName)
				}
				seenModels[modelName] = struct{}{}
			}
		}
	}
	return nil
}

func validateLegacyGroupCombinationRoutes(combinations map[string]map[string]int) error {
	for group, routes := range combinations {
		if strings.TrimSpace(group) == "" || strings.TrimSpace(group) != group {
			return errors.New("combination group name cannot be empty or contain surrounding whitespace")
		}
		if group == "auto" {
			return errors.New("auto cannot be configured as a combination group")
		}
		if len(routes) == 0 {
			return errors.New("combination group must contain at least one model route: " + group)
		}
		for modelName, channelID := range routes {
			if strings.TrimSpace(modelName) == "" || strings.TrimSpace(modelName) != modelName {
				return errors.New("combination model name cannot be empty or contain surrounding whitespace: " + group)
			}
			if channelID <= 0 {
				return fmt.Errorf("combination channel id must be greater than 0: %s/%s", group, modelName)
			}
		}
	}
	return nil
}

func CheckGroupCombinations(jsonStr string) error {
	_, _, err := parseGroupCombinations(jsonStr)
	return err
}

func UpdateGroupCombinationsByJSONString(jsonStr string) error {
	members, legacyRoutes, err := parseGroupCombinations(jsonStr)
	if err != nil {
		return err
	}
	if groupRatioSetting.GroupCombinations == nil {
		groupRatioSetting.GroupCombinations = groupCombinations
	}
	groupRatioSetting.GroupCombinations.replace(members, legacyRoutes)
	return nil
}

func GetGroupRatioCopy() map[string]float64 {
	return groupRatioMap.ReadAll()
}

func ContainsGroupRatio(name string) bool {
	_, ok := groupRatioMap.Get(name)
	return ok
}

func GroupRatio2JSONString() string {
	return groupRatioMap.MarshalJSONString()
}

func UpdateGroupRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonString(groupRatioMap, jsonStr)
}

func GetGroupRatio(name string) float64 {
	ratio, ok := groupRatioMap.Get(name)
	if !ok {
		common.SysLog("group ratio not found: " + name)
		return 1
	}
	return ratio
}

func GetGroupGroupRatio(userGroup, usingGroup string) (float64, bool) {
	gp, ok := groupGroupRatioMap.Get(userGroup)
	if !ok {
		return -1, false
	}
	ratio, ok := gp[usingGroup]
	if !ok {
		return -1, false
	}
	return ratio, true
}

func GroupGroupRatio2JSONString() string {
	return groupGroupRatioMap.MarshalJSONString()
}

func UpdateGroupGroupRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonString(groupGroupRatioMap, jsonStr)
}

func GetUpstreamGroupRatioBindingsCopy() map[string]UpstreamGroupRatioBinding {
	return upstreamGroupRatioBindingMap.ReadAll()
}

func UpstreamGroupRatioBindings2JSONString() string {
	return upstreamGroupRatioBindingMap.MarshalJSONString()
}

func UpdateUpstreamGroupRatioBindingsByJSONString(jsonStr string) error {
	return types.LoadFromJsonString(upstreamGroupRatioBindingMap, jsonStr)
}

func CheckUpstreamGroupRatioOffsetExpression(expression string) error {
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return nil
	}
	_, err := expr.Compile(
		expression,
		expr.Env(map[string]interface{}{"x": float64(0)}),
		expr.AsFloat64(),
	)
	if err != nil {
		return fmt.Errorf("invalid offset expression: %w", err)
	}
	return nil
}

func CalculateUpstreamGroupBoundRatio(upstreamRatio float64, binding UpstreamGroupRatioBinding) (float64, error) {
	if math.IsNaN(upstreamRatio) || math.IsInf(upstreamRatio, 0) {
		return 0, errors.New("upstream ratio must be finite")
	}

	var result float64
	if expression := strings.TrimSpace(binding.OffsetExpression); expression != "" {
		prog, err := expr.Compile(
			expression,
			expr.Env(map[string]interface{}{"x": float64(0)}),
			expr.AsFloat64(),
		)
		if err != nil {
			return 0, fmt.Errorf("offset expression compile error: %w", err)
		}
		output, err := expr.Run(prog, map[string]interface{}{"x": upstreamRatio})
		if err != nil {
			return 0, fmt.Errorf("offset expression run error: %w", err)
		}
		value, ok := output.(float64)
		if !ok {
			return 0, fmt.Errorf("offset expression result is %T, want float64", output)
		}
		result = value
	} else {
		if math.IsNaN(binding.Offset) || math.IsInf(binding.Offset, 0) {
			return 0, errors.New("offset must be finite")
		}
		result = upstreamRatio + binding.Offset
	}

	if math.IsNaN(result) || math.IsInf(result, 0) {
		return 0, errors.New("bound ratio must be finite")
	}
	if result < 0 {
		result = 0
	}
	return result, nil
}

func CheckGroupRatio(jsonStr string) error {
	checkGroupRatio := make(map[string]float64)
	err := common.Unmarshal([]byte(jsonStr), &checkGroupRatio)
	if err != nil {
		return err
	}
	for name, ratio := range checkGroupRatio {
		if ratio < 0 {
			return errors.New("group ratio must be not less than 0: " + name)
		}
	}
	return nil
}

func CheckUpstreamGroupRatioBindings(jsonStr string) error {
	bindings := make(map[string]UpstreamGroupRatioBinding)
	if err := common.Unmarshal([]byte(jsonStr), &bindings); err != nil {
		return err
	}
	for group, binding := range bindings {
		if strings.TrimSpace(group) == "" {
			return errors.New("bound group name cannot be empty")
		}
		switch binding.SourceType {
		case UpstreamGroupRatioBindingSourceChannel, UpstreamGroupRatioBindingSourceProvider:
		default:
			return errors.New("invalid upstream group ratio binding source type: " + group)
		}
		if binding.SourceID <= 0 {
			return errors.New("upstream group ratio binding source id must be greater than 0: " + group)
		}
		if strings.TrimSpace(binding.UpstreamGroup) == "" {
			return errors.New("upstream group ratio binding upstream group cannot be empty: " + group)
		}
		if math.IsNaN(binding.Offset) || math.IsInf(binding.Offset, 0) {
			return errors.New("upstream group ratio binding offset must be finite: " + group)
		}
		if err := CheckUpstreamGroupRatioOffsetExpression(binding.OffsetExpression); err != nil {
			return fmt.Errorf("upstream group ratio binding offset expression invalid: %s: %w", group, err)
		}
	}
	return nil
}

func ApplyGroupRatioBindingLocksToJSONString(jsonStr string) (string, error) {
	nextGroupRatio := make(map[string]float64)
	if err := common.Unmarshal([]byte(jsonStr), &nextGroupRatio); err != nil {
		return "", err
	}

	currentGroupRatio := GetGroupRatioCopy()
	for group := range GetUpstreamGroupRatioBindingsCopy() {
		if ratio, ok := currentGroupRatio[group]; ok {
			nextGroupRatio[group] = ratio
		}
	}

	bytes, err := common.Marshal(nextGroupRatio)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}
