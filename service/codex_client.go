package service

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
)

const (
	codexDefaultVersion = "0.177.3"
	codexOriginator     = "codex_cli_rs"
)

var codexVersionPattern = regexp.MustCompile(`^([0-9]{1,6})\.([0-9]{1,6})\.[0-9]{1,6}$`)

func validCodexVersion(version string) bool {
	parts := codexVersionPattern.FindStringSubmatch(version)
	if parts == nil {
		return false
	}
	major, _ := strconv.Atoi(parts[1])
	minor, _ := strconv.Atoi(parts[2])
	return major > 0 || minor >= 144
}

func pinnedCodexVersion() string {
	if v := strings.TrimSpace(os.Getenv("CODEX_CLIENT_VERSION")); validCodexVersion(v) {
		return v
	}
	return ""
}

// Reading the identity must never wait for the GitHub lookup or its cache lock.
func codexClientVersion() string {
	if v := pinnedCodexVersion(); v != "" {
		return v
	}
	if v := latestCodexClientVersion.version.Load(); v != nil {
		return *v
	}
	return codexDefaultVersion
}

func syncCodexClientVersion(ctx context.Context) {
	if pinnedCodexVersion() != "" {
		return
	}
	var ids []int
	if model.DB.WithContext(ctx).Model(&model.OpenAIAccount{}).Limit(1).Pluck("id", &ids).Error != nil || len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, defaultHTTPTimeout)
	defer cancel()
	// A failed lookup leaves the previous stable version (or built-in default) intact.
	_, _ = GetLatestCodexClientVersion(ctx, GetHttpClient())
}

func setCodexAuthHeaders(h http.Header, version string) {
	h.Set("Originator", codexOriginator)
	h.Set("User-Agent", codexOriginator+"/"+version+" (Ubuntu 22.4.0; x86_64) xterm-256color")
}

func setCodexClientHeaders(h http.Header, version string) {
	setCodexAuthHeaders(h, version)
	h.Set("Version", version)
}

// ApplyCodexClientHeaders finalizes the managed account identity after overrides.
func ApplyCodexClientHeaders(h http.Header) {
	setCodexClientHeaders(h, codexClientVersion())
}

func setCodexQuotaHeaders(h http.Header) {
	h.Set("Originator", "Codex Desktop")
	h.Set("OpenAI-Beta", "codex-1")
	h.Set("Oai-Language", "zh-CN")
	h.Set("Sec-Fetch-Site", "none")
	h.Set("Sec-Fetch-Mode", "no-cors")
	h.Set("Sec-Fetch-Dest", "empty")
	h.Set("Priority", "u=4, i")
}
