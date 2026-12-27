package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/updatemaint"
)

const (
	githubAPIBaseURL        = "https://api.github.com"
	maxReleaseResponseBytes = 4 << 20
	maxChecksumsBytes       = 1 << 20
	maxUpdateBinaryBytes    = 512 << 20
	systemUpdateAssetName   = "nachoai"
	systemdServiceName      = "nachoai.service"
	systemdRestartUnit      = "nachoai-update-restart"
	systemdRestartDelay     = 1500 * time.Millisecond
)

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubRelease struct {
	TagName     string               `json:"tag_name"`
	Name        string               `json:"name"`
	Body        string               `json:"body"`
	HTMLURL     string               `json:"html_url"`
	PublishedAt string               `json:"published_at"`
	Prerelease  bool                 `json:"prerelease"`
	Draft       bool                 `json:"draft"`
	Assets      []githubReleaseAsset `json:"assets"`
}

type SystemUpdateInfo struct {
	Repository          string `json:"repository"`
	CurrentVersion      string `json:"current_version"`
	LatestVersion       string `json:"latest_version"`
	UpdateAvailable     bool   `json:"update_available"`
	CanUpdate           bool   `json:"can_update"`
	AssetName           string `json:"asset_name,omitempty"`
	AssetSize           int64  `json:"asset_size,omitempty"`
	Platform            string `json:"platform"`
	ReleaseURL          string `json:"release_url,omitempty"`
	ReleaseNotes        string `json:"release_notes,omitempty"`
	PublishedAt         string `json:"published_at,omitempty"`
	Prerelease          bool   `json:"prerelease"`
	EstimatedCompletion int64  `json:"estimated_completion,omitempty"`
}

var systemUpdateMutex sync.Mutex

func NormalizeGitHubRepository(value string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(value), "/")
	if trimmed == "" {
		return "", errors.New("GitHub repository is required")
	}

	repositoryPath := trimmed
	if strings.HasPrefix(strings.ToLower(trimmed), "http://") || strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		parsed, err := url.Parse(trimmed)
		if err != nil || !strings.EqualFold(parsed.Hostname(), "github.com") {
			return "", errors.New("GitHub repository URL must use github.com")
		}
		repositoryPath = strings.Trim(parsed.Path, "/")
	}

	parts := strings.Split(repositoryPath, "/")
	if len(parts) != 2 {
		return "", errors.New("GitHub repository must use owner/repository format")
	}

	owner := parts[0]
	repository := strings.TrimSuffix(parts[1], ".git")
	if !validGitHubRepositoryPart(owner) || !validGitHubRepositoryPart(repository) {
		return "", errors.New("GitHub repository contains invalid characters")
	}

	return owner + "/" + repository, nil
}

func validGitHubRepositoryPart(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '-' || character == '_' || character == '.' {
			continue
		}
		return false
	}
	return true
}

func systemUpdateHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyFromEnvironment
	transport.ForceAttemptHTTP2 = true

	return &http.Client{
		Transport: transport,
		Timeout:   2 * time.Minute,
		CheckRedirect: func(request *http.Request, previous []*http.Request) error {
			if len(previous) >= 10 {
				return errors.New("too many redirects while downloading update")
			}
			return validateGitHubDownloadURL(request.URL)
		},
	}
}

func validateGitHubDownloadURL(downloadURL *url.URL) error {
	if downloadURL == nil || downloadURL.Scheme != "https" {
		return errors.New("update download URL must use HTTPS")
	}

	host := strings.ToLower(downloadURL.Hostname())
	if host == "github.com" || host == "api.github.com" || strings.HasSuffix(host, ".githubusercontent.com") {
		return nil
	}
	return fmt.Errorf("update download host is not allowed: %s", host)
}

func newGitHubRequest(ctx context.Context, requestURL string) (*http.Request, error) {
	parsed, err := url.Parse(requestURL)
	if err != nil {
		return nil, err
	}
	if err := validateGitHubDownloadURL(parsed); err != nil {
		return nil, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "new-api-system-updater")
	return request, nil
}

func fetchGitHubReleases(ctx context.Context, repository string) ([]githubRelease, error) {
	parts := strings.Split(repository, "/")
	requestURL := fmt.Sprintf(
		"%s/repos/%s/%s/releases?per_page=20",
		githubAPIBaseURL,
		url.PathEscape(parts[0]),
		url.PathEscape(parts[1]),
	)
	request, err := newGitHubRequest(ctx, requestURL)
	if err != nil {
		return nil, err
	}

	response, err := systemUpdateHTTPClient().Do(request)
	if err != nil {
		return nil, fmt.Errorf("failed to contact GitHub releases API: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub releases API returned status %d", response.StatusCode)
	}

	var releases []githubRelease
	if err := common.DecodeJson(io.LimitReader(response.Body, maxReleaseResponseBytes), &releases); err != nil {
		return nil, fmt.Errorf("failed to decode GitHub release response: %w", err)
	}
	return releases, nil
}

func systemUpdatePlatformSupported() bool {
	return runtime.GOOS == "linux" && runtime.GOARCH == "amd64"
}

func selectSystemUpdateAssets(release githubRelease) (*githubReleaseAsset, *githubReleaseAsset) {
	var binaryAsset *githubReleaseAsset
	var checksumsAsset *githubReleaseAsset
	for index := range release.Assets {
		asset := &release.Assets[index]
		switch {
		case asset.Name == "checksums.txt":
			checksumsAsset = asset
		case systemUpdatePlatformSupported() && asset.Name == systemUpdateAssetName:
			binaryAsset = asset
		}
	}
	return binaryAsset, checksumsAsset
}

// Both legacy continuous-99-abcdef0 and padded continuous-r00000102-abcdef0 tags
// carry the workflow run number. Zero denotes a different release scheme.
var continuousTagPattern = regexp.MustCompile(`^continuous-r?([0-9]+)-[0-9a-f]{7}$`)

func continuousRunNumber(tag string) uint64 {
	match := continuousTagPattern.FindStringSubmatch(tag)
	if match == nil {
		return 0
	}
	run, err := strconv.ParseUint(match[1], 10, 64)
	if err != nil {
		return 0
	}
	return run
}

func selectSystemUpdateRelease(releases []githubRelease, currentVersion string) (*githubRelease, bool) {
	var latest *githubRelease
	var latestRun uint64
	for i := range releases {
		release := &releases[i]
		if release.Draft || release.TagName == "" {
			continue
		}
		run := continuousRunNumber(release.TagName)
		if latest == nil && run == 0 {
			// Preserve GitHub's first published release for other tag schemes.
			return release, release.TagName != currentVersion
		}
		if run > latestRun {
			latest, latestRun = release, run
		}
	}
	return latest, latestRun > continuousRunNumber(currentVersion)
}

func checkSystemUpdate(ctx context.Context, repository string) (*SystemUpdateInfo, *githubReleaseAsset, *githubReleaseAsset, error) {
	normalizedRepository, err := NormalizeGitHubRepository(repository)
	if err != nil {
		return nil, nil, nil, err
	}

	releases, err := fetchGitHubReleases(ctx, normalizedRepository)
	if err != nil {
		return nil, nil, nil, err
	}

	latest, updateAvailable := selectSystemUpdateRelease(releases, common.Version)
	if latest == nil {
		return nil, nil, nil, errors.New("no published releases found in the configured repository")
	}

	binaryAsset, checksumsAsset := selectSystemUpdateAssets(*latest)
	info := &SystemUpdateInfo{
		Repository:      normalizedRepository,
		CurrentVersion:  common.Version,
		LatestVersion:   latest.TagName,
		UpdateAvailable: updateAvailable,
		CanUpdate:       binaryAsset != nil && checksumsAsset != nil,
		Platform:        runtime.GOOS + "/" + runtime.GOARCH,
		ReleaseURL:      latest.HTMLURL,
		ReleaseNotes:    latest.Body,
		PublishedAt:     latest.PublishedAt,
		Prerelease:      latest.Prerelease,
	}
	if binaryAsset != nil {
		info.AssetName = binaryAsset.Name
		info.AssetSize = binaryAsset.Size
	}
	return info, binaryAsset, checksumsAsset, nil
}

func CheckSystemUpdate(ctx context.Context, repository string) (*SystemUpdateInfo, error) {
	info, _, _, err := checkSystemUpdate(ctx, repository)
	return info, err
}

type systemUpdateInstaller struct {
	client        *http.Client
	targetPath    string
	systemctlPath string
}

func (u systemUpdateInstaller) downloadBytes(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, error) {
	request, err := newGitHubRequest(ctx, downloadURL)
	if err != nil {
		return nil, err
	}
	response, err := u.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update download returned status %d", response.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("update download exceeded the allowed size")
	}
	return data, nil
}

func checksumForAsset(checksums []byte, assetName string) (string, error) {
	for _, line := range strings.Split(string(checksums), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if filepath.Base(name) != assetName {
			continue
		}
		checksum := strings.ToLower(fields[0])
		decoded, err := hex.DecodeString(checksum)
		if err != nil || len(decoded) != sha256.Size {
			return "", errors.New("release checksum is invalid")
		}
		return checksum, nil
	}
	return "", fmt.Errorf("release checksum does not contain %s", assetName)
}

func currentExecutablePath() (string, error) {
	executablePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	resolvedPath, err := filepath.EvalSymlinks(executablePath)
	if err == nil {
		executablePath = resolvedPath
	}
	return filepath.Abs(executablePath)
}

func (u systemUpdateInstaller) downloadBinary(ctx context.Context, asset githubReleaseAsset, expectedChecksum string) (string, error) {
	if asset.Size < 0 || asset.Size > maxUpdateBinaryBytes {
		return "", errors.New("update binary size is invalid")
	}
	request, err := newGitHubRequest(ctx, asset.BrowserDownloadURL)
	if err != nil {
		return "", err
	}
	response, err := u.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("binary download returned status %d", response.StatusCode)
	}

	pattern := ".nachoai-update-*"
	stagedFile, err := os.CreateTemp(filepath.Dir(u.targetPath), pattern)
	if err != nil {
		return "", fmt.Errorf("cannot create update file beside the executable: %w", err)
	}
	stagedPath := stagedFile.Name()
	removeStaged := true
	defer func() {
		_ = stagedFile.Close()
		if removeStaged {
			_ = os.Remove(stagedPath)
		}
	}()

	hash := sha256.New()
	limit := int64(maxUpdateBinaryBytes)
	if asset.Size > 0 {
		limit = asset.Size
	}
	written, err := io.Copy(io.MultiWriter(stagedFile, hash), io.LimitReader(response.Body, limit+1))
	if err != nil {
		return "", err
	}
	if written > limit || (asset.Size > 0 && written != asset.Size) {
		return "", errors.New("downloaded binary size does not match the release asset")
	}
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(hash.Sum(nil))), []byte(expectedChecksum)) != 1 {
		return "", errors.New("downloaded binary checksum verification failed")
	}
	if err := stagedFile.Sync(); err != nil {
		return "", err
	}
	if err := stagedFile.Close(); err != nil {
		return "", err
	}

	targetInfo, err := os.Stat(u.targetPath)
	if err != nil {
		return "", err
	}
	mode := targetInfo.Mode().Perm()
	if mode&0111 == 0 {
		mode |= 0755
	}
	if err := os.Chmod(stagedPath, mode); err != nil {
		return "", err
	}

	removeStaged = false
	return stagedPath, nil
}

func binaryReportsVersion(ctx context.Context, binaryPath string, expectedVersion string) (supportsHandoff bool, err error) {
	commandContext, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// Older releases ignore the positional capability argument and print only their version.
	output, err := exec.CommandContext(commandContext, binaryPath, "--version", updatemaint.HandoffVersion).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("downloaded binary failed its version check: %w", err)
	}
	versionMatched := false
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		versionMatched = versionMatched || line == expectedVersion
		supportsHandoff = supportsHandoff || line == updatemaint.HandoffVersion
	}
	if !versionMatched {
		return false, fmt.Errorf("downloaded binary reported an unexpected version: %s", strings.TrimSpace(string(output)))
	}
	return supportsHandoff, nil
}

func installStagedBinary(stagedPath string, targetPath string) (string, error) {
	backupPath := targetPath + ".old"
	if err := os.Remove(backupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("cannot remove the previous update backup: %w", err)
	}
	if err := os.Rename(targetPath, backupPath); err != nil {
		return "", fmt.Errorf("cannot back up the current executable: %w", err)
	}
	if err := os.Rename(stagedPath, targetPath); err != nil {
		rollbackErr := os.Rename(backupPath, targetPath)
		if rollbackErr != nil {
			return "", fmt.Errorf("cannot install update: %v; rollback also failed: %w", err, rollbackErr)
		}
		return "", fmt.Errorf("cannot install update: %w", err)
	}
	return backupPath, nil
}

func rollbackInstalledBinary(targetPath string, backupPath string) error {
	failedPath := targetPath + ".failed-update"
	_ = os.Remove(failedPath)
	if err := os.Rename(targetPath, failedPath); err != nil {
		return err
	}
	if err := os.Rename(backupPath, targetPath); err != nil {
		_ = os.Rename(failedPath, targetPath)
		return err
	}
	_ = os.Remove(failedPath)
	return nil
}

func systemctlForUpdate(ctx context.Context) (string, error) {
	if !systemUpdatePlatformSupported() {
		return "", fmt.Errorf("binary self-update requires linux/amd64 with %s", systemdServiceName)
	}
	systemctlPath, err := exec.LookPath("systemctl")
	if err != nil {
		return "", errors.New("systemctl was not found")
	}

	commandContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(
		commandContext,
		systemctlPath,
		"show",
		"--property=LoadState",
		"--value",
		systemdServiceName,
	).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("cannot inspect %s: %w", systemdServiceName, err)
	}
	if strings.TrimSpace(string(output)) != "loaded" {
		return "", fmt.Errorf("systemd service %s is not loaded", systemdServiceName)
	}
	return systemctlPath, nil
}

func scheduleSystemdRestart(systemctlPath string) error {
	// A systemctl child of the gateway can be killed by its own restart under
	// KillMode=control-group. Wait only for systemd to arm a separate timer.
	// The delay lets the update response flush before that unit stops us.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "systemd-run", "--quiet", "--collect",
		"--unit="+systemdRestartUnit, "--uid="+strconv.Itoa(os.Geteuid()),
		fmt.Sprintf("--on-active=%dms", systemdRestartDelay.Milliseconds()),
		"--timer-property=AccuracySec=100ms",
		"--", systemctlPath, "restart", systemdServiceName,
	).CombinedOutput()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == -1 && !restartFailureConfirmed(systemctlPath) {
			// The timer may already be armed. Let the old process check the
			// actual unit state if it survives, never roll back on a signal.
			common.SysError("restart timer acknowledgement interrupted: " + err.Error())
			return nil
		}
		return fmt.Errorf("schedule restart of %s: %w: %s", systemdServiceName, err, strings.TrimSpace(string(output)))
	}
	return nil
}

// A timer can be accepted even when systemctl subsequently refuses the restart.
// Only the still-active original gateway may recover from that failure. A slow
// shutdown, a pending job or an unavailable manager is not evidence of failure.
func restartFailureConfirmed(systemctlPath string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, systemctlPath, "show", "--property=ActiveState", "--value",
		systemdRestartUnit+".timer", systemdRestartUnit+".service").Output()
	states := strings.Fields(string(out))
	if err != nil || len(states) != 2 {
		return false
	}
	for _, state := range states {
		if state != "inactive" && state != "failed" {
			return false
		}
	}
	out, err = exec.CommandContext(ctx, systemctlPath, "show", "--property=ActiveState",
		"--property=Job", "--property=MainPID", systemdServiceName).Output()
	fields := strings.Fields(string(out))
	return err == nil && slices.Contains(fields, "ActiveState=active") &&
		slices.Contains(fields, "Job=") && slices.Contains(fields, "MainPID="+strconv.Itoa(os.Getpid()))
}

func (u systemUpdateInstaller) installAndScheduleRestart(stagedPath string) error {
	backupPath, err := installStagedBinary(stagedPath, u.targetPath)
	if err != nil {
		return err
	}
	if err := scheduleSystemdRestart(u.systemctlPath); err != nil {
		if rollbackErr := rollbackInstalledBinary(u.targetPath, backupPath); rollbackErr != nil {
			return fmt.Errorf("%w; rollback also failed: %v", err, rollbackErr)
		}
		return err
	}
	go u.watchRestart(backupPath)
	return nil
}

func (u systemUpdateInstaller) watchRestart(backupPath string) {
	// A successful restart ends this process. While it is still alive, retry
	// inconclusive checks so a temporary D-Bus error cannot strand maintenance.
	for {
		time.Sleep(10 * time.Second)
		if restartFailureConfirmed(u.systemctlPath) {
			break
		}
	}
	common.SysError("scheduled restart did not stop " + systemdServiceName + ", restoring previous binary")
	if err := rollbackInstalledBinary(u.targetPath, backupPath); err != nil {
		common.SysError("failed to roll back system update: " + err.Error())
	}
	updatemaint.Resume()
}

func ApplySystemUpdate(ctx context.Context, repository string, expectedVersion string) (*SystemUpdateInfo, error) {
	if !systemUpdateMutex.TryLock() {
		return nil, errors.New("a system update is already in progress")
	}
	defer systemUpdateMutex.Unlock()

	info, binaryAsset, checksumsAsset, err := checkSystemUpdate(ctx, repository)
	if err != nil {
		return nil, err
	}
	if expectedVersion == "" || info.LatestVersion != expectedVersion {
		return nil, errors.New("the selected release is no longer the latest version; check for updates again")
	}
	if !info.UpdateAvailable {
		return nil, errors.New("the current version is already up to date")
	}
	if binaryAsset == nil || checksumsAsset == nil {
		return nil, fmt.Errorf("release does not contain an update for %s", info.Platform)
	}
	targetPath, err := currentExecutablePath()
	if err != nil {
		return nil, fmt.Errorf("cannot locate the current executable: %w", err)
	}
	if filepath.Base(targetPath) != systemUpdateAssetName {
		return nil, fmt.Errorf("self-update requires the running executable to be named %s", systemUpdateAssetName)
	}
	systemctlPath, err := systemctlForUpdate(ctx)
	if err != nil {
		return nil, err
	}
	installer := systemUpdateInstaller{client: systemUpdateHTTPClient(), targetPath: targetPath, systemctlPath: systemctlPath}
	defer installer.client.CloseIdleConnections()
	if err := installer.apply(ctx, info, *binaryAsset, *checksumsAsset); err != nil {
		return nil, err
	}
	return info, nil
}

func (u systemUpdateInstaller) apply(ctx context.Context, info *SystemUpdateInfo, binaryAsset, checksumsAsset githubReleaseAsset) error {
	// Keep serving traffic until the entire release is ready to install.
	checksums, err := u.downloadBytes(ctx, checksumsAsset.BrowserDownloadURL, maxChecksumsBytes)
	if err != nil {
		return fmt.Errorf("failed to download release checksums: %w", err)
	}
	expectedChecksum, err := checksumForAsset(checksums, binaryAsset.Name)
	if err != nil {
		return err
	}

	stagedPath, err := u.downloadBinary(ctx, binaryAsset, expectedChecksum)
	if err != nil {
		return fmt.Errorf("failed to download update binary: %w", err)
	}
	defer os.Remove(stagedPath)

	supportsHandoff, err := binaryReportsVersion(ctx, stagedPath, info.LatestVersion)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	minutes := common.GetEnvOrDefault("SYSTEM_UPDATE_ESTIMATE_MINUTES", 3)
	if minutes <= 0 || minutes > int((1<<63-1)/time.Minute) {
		minutes = 3
	}
	deadline := time.Now().Add(time.Duration(minutes) * time.Minute)
	if err := updatemaint.Start(u.targetPath, deadline); err != nil {
		return err
	}
	restartScheduled := false
	defer func() {
		if !restartScheduled {
			updatemaint.Resume()
		}
	}()
	info.EstimatedCompletion = deadline.Unix()

	// Legacy releases bind the port themselves. The old gateway continues to return
	// the maintenance notice until systemd stops it.
	if !supportsHandoff {
		if err := updatemaint.StopHelper(); err != nil {
			return err
		}
	}
	if err := u.installAndScheduleRestart(stagedPath); err != nil {
		return err
	}
	restartScheduled = true
	return nil
}
