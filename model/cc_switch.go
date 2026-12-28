package model

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
)

const (
	ccProfilesKey   = "CCSwitchProfiles"
	ccBindingsKey   = "CCSwitchBindings"
	emptyCCProfiles = `{"profiles":[],"default_id":""}`
)

// Only these Codex preferences are returned to the owner of a key.
type CCSwitchPreferences struct {
	Model                 string `json:"model"`
	ReasoningEffort       string `json:"reasoning_effort"`
	ContextWindow         *int64 `json:"context_window,omitempty"`
	AutoCompactTokenLimit *int64 `json:"auto_compact_token_limit,omitempty"`
	WebSocket             bool   `json:"websocket"`
}

type ccSwitchProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	CCSwitchPreferences
}

type ccSwitchProfiles struct {
	Profiles  []ccSwitchProfile `json:"profiles"`
	DefaultID string            `json:"default_id"`
}

type ccSwitchSettings struct {
	profiles ccSwitchProfiles
	bindings map[string]string
}

func validCCSwitchText(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && strings.IndexFunc(value, unicode.IsControl) < 0
}

func parseCCSwitchSettings(profiles, bindings string) (ccSwitchSettings, error) {
	var s ccSwitchSettings
	if err := common.UnmarshalJsonStr(profiles, &s.profiles); err != nil || s.profiles.Profiles == nil {
		return s, errors.New("invalid CC Switch profiles")
	}
	if err := common.UnmarshalJsonStr(bindings, &s.bindings); err != nil || s.bindings == nil {
		return s, errors.New("invalid CC Switch group bindings")
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, p := range s.profiles.Profiles {
		if !validCCSwitchText(p.ID) || !validCCSwitchText(p.Name) || ids[p.ID] || names[p.Name] {
			return s, errors.New("CC Switch profile IDs and names must be non-empty and unique")
		}
		ids[p.ID], names[p.Name] = true, true
		if !validCCSwitchText(p.Model) {
			return s, errors.New("invalid CC Switch model")
		}
		switch p.ReasoningEffort {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
		default:
			return s, errors.New("invalid CC Switch reasoning effort")
		}
		for _, n := range []*int64{p.ContextWindow, p.AutoCompactTokenLimit} {
			if n != nil && (*n <= 0 || *n > 1<<53-1) {
				return s, errors.New("CC Switch token counts must be positive safe integers")
			}
		}
		if p.ContextWindow != nil && p.AutoCompactTokenLimit != nil && *p.AutoCompactTokenLimit > *p.ContextWindow*9/10 {
			return s, errors.New("CC Switch compaction threshold exceeds 90% of the context window")
		}
	}
	if s.profiles.DefaultID != "" && !ids[s.profiles.DefaultID] {
		return s, errors.New("unknown default CC Switch profile")
	}
	for group, id := range s.bindings {
		if !validCCSwitchText(group) || !ids[id] {
			return s, fmt.Errorf("invalid CC Switch profile binding for group %q", group)
		}
	}
	return s, nil
}

// The two editors update separate options. Validate their combined state on
// save and publish both together on reload, regardless of database row order.
func applyCCSwitchOptions(rows []Option, persist bool) error {
	if len(rows) == 0 {
		return nil
	}
	common.OptionMapRWMutex.RLock()
	profiles, bindings := common.OptionMap[ccProfilesKey], common.OptionMap[ccBindingsKey]
	common.OptionMapRWMutex.RUnlock()
	if profiles == "" {
		profiles = emptyCCProfiles
	}
	if bindings == "" {
		bindings = "{}"
	}
	for _, row := range rows {
		if row.Key == ccProfilesKey {
			profiles = row.Value
		} else {
			bindings = row.Value
		}
	}
	if _, err := parseCCSwitchSettings(profiles, bindings); err != nil {
		return err
	}
	if persist {
		if err := saveOption(DB, rows[0].Key, rows[0].Value); err != nil {
			return err
		}
	}
	common.OptionMapRWMutex.Lock()
	common.OptionMap[ccProfilesKey], common.OptionMap[ccBindingsKey] = profiles, bindings
	common.OptionMapRWMutex.Unlock()
	return nil
}

func ResolveCCSwitchPreferences(group string) *CCSwitchPreferences {
	common.OptionMapRWMutex.RLock()
	profiles, bindings := common.OptionMap[ccProfilesKey], common.OptionMap[ccBindingsKey]
	common.OptionMapRWMutex.RUnlock()
	s, err := parseCCSwitchSettings(profiles, bindings)
	if err != nil {
		return nil
	}
	id := s.bindings[group]
	if id == "" {
		id = s.profiles.DefaultID
	}
	for _, profile := range s.profiles.Profiles {
		if profile.ID == id {
			return &profile.CCSwitchPreferences
		}
	}
	return nil
}
