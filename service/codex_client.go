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

const codexDefaultSystem = "(Windows 10.0.26100; x86_64) Windows Terminal"

type codexSystemKey struct{}

// Only use an allowlisted platform. Never copy the client's UA, version,
// terminal name or other untrusted header text into a managed request.
func codexSystem(h http.Header) string {
	platform := strings.ToLower(strings.Trim(h.Get("Sec-CH-UA-Platform"), " \""))
	if platform == "" {
		platform = strings.ToLower(h.Get("User-Agent"))
	}
	switch {
	case strings.Contains(platform, "windows"), strings.Contains(platform, "android"), strings.Contains(platform, "iphone"), strings.Contains(platform, "ipad"):
		return codexDefaultSystem
	case strings.Contains(platform, "ubuntu"), strings.Contains(platform, "linux"):
		return "(Ubuntu 22.4.0; x86_64) xterm-256color"
	case strings.Contains(platform, "macos"), strings.Contains(platform, "mac os"), strings.Contains(platform, "macintosh"), strings.Contains(platform, "darwin"):
		return "(Mac OS 15.6.0; arm64) xterm-256color"
	}
	return codexDefaultSystem
}

// CodexRequestContext retains only the platform for interactive account calls.
func CodexRequestContext(r *http.Request) context.Context {
	return context.WithValue(r.Context(), codexSystemKey{}, codexSystem(r.Header))
}

func codexContextSystem(ctx context.Context) string {
	if system, ok := ctx.Value(codexSystemKey{}).(string); ok {
		return system
	}
	return codexDefaultSystem
}

func setCodexAuthHeaders(h http.Header, version, system string) {
	h.Set("Originator", codexOriginator)
	h.Set("User-Agent", codexOriginator+"/"+version+" "+system)
}

func setCodexClientHeaders(h http.Header, version, system string) {
	setCodexAuthHeaders(h, version, system)
	h.Set("Version", version)
}

// ApplyCodexClientHeaders finalizes the managed account identity after overrides.
func ApplyCodexClientHeaders(h, inbound http.Header) {
	setCodexClientHeaders(h, codexClientVersion(), codexSystem(inbound))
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
