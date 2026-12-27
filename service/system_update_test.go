package service

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type updateTransport func(*http.Request) (*http.Response, error)

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSystemUpdateChecksReleaseBeforeMaintenance(t *testing.T) {
	const binary = "#!/bin/sh\necho v1\n"
	checksum := fmt.Sprintf("%x  nachoai\n", sha256.Sum256([]byte(binary)))
	for _, tc := range []struct {
		name, sums, body, wantErr string
	}{
		{"invalid checksums", "invalid", binary, "checksum does not contain"},
		{"truncated binary", checksum, binary[:5], "binary size does not match"},
		{"wrong checksum", checksum, strings.Replace(binary, "v1", "v2", 1), "checksum verification failed"},
		{"wrong version", checksum, binary, "reported an unexpected version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "wrong version" && runtime.GOOS != "linux" {
				t.Skip("the staged test executable requires Linux")
			}
			dir := t.TempDir()
			target := filepath.Join(dir, systemUpdateAssetName)
			require.NoError(t, os.WriteFile(target, []byte("old"), 0755))
			client := &http.Client{Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
				body := tc.body
				if r.URL.Path == "/checksums.txt" {
					body = tc.sums
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			installer := systemUpdateInstaller{client: client, targetPath: target}
			info := &SystemUpdateInfo{LatestVersion: "v2"}
			// No public listener exists in this test. Entering maintenance too
			// early would mask the download or validation error.
			err := installer.apply(t.Context(), info,
				githubReleaseAsset{Name: "nachoai", Size: int64(len(binary)), BrowserDownloadURL: "https://github.com/nachoai"},
				githubReleaseAsset{BrowserDownloadURL: "https://github.com/checksums.txt"})
			require.ErrorContains(t, err, tc.wantErr)
			require.Zero(t, info.EstimatedCompletion)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Len(t, entries, 1)
			data, err := os.ReadFile(target)
			require.NoError(t, err)
			require.Equal(t, "old", string(data))
		})
	}
}

func TestSystemUpdateRestoresBinaryWhenTimerCannotStart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir) // No systemd-run executable.
	installer := systemUpdateInstaller{targetPath: filepath.Join(dir, systemUpdateAssetName)}
	staged := filepath.Join(dir, "staged")
	require.NoError(t, os.WriteFile(installer.targetPath, []byte("old"), 0755))
	require.NoError(t, os.WriteFile(staged, []byte("new"), 0755))
	require.ErrorContains(t, installer.installAndScheduleRestart(staged), "schedule restart")
	data, err := os.ReadFile(installer.targetPath)
	require.NoError(t, err)
	require.Equal(t, "old", string(data))
	require.NoFileExists(t, installer.targetPath+".old")
}

func TestNormalizeGitHubRepository(t *testing.T) {
	tests := []struct {
		input string
		want  string
		ok    bool
	}{
		{input: "owner/repository", want: "owner/repository", ok: true},
		{input: " https://github.com/owner/repository/ ", want: "owner/repository", ok: true},
		{input: "https://github.com/owner/repository.git", want: "owner/repository", ok: true},
		{input: "https://example.com/owner/repository", ok: false},
		{input: "owner/repository/releases", ok: false},
		{input: "owner/repo name", ok: false},
	}

	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			actual, err := NormalizeGitHubRepository(test.input)
			if test.ok {
				require.NoError(t, err)
				require.Equal(t, test.want, actual)
				return
			}
			require.Error(t, err)
		})
	}
}

func TestChecksumForAsset(t *testing.T) {
	checksum := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	content := []byte(checksum + "  nachoai\n")

	actual, err := checksumForAsset(content, "nachoai")
	require.NoError(t, err)
	require.Equal(t, checksum, actual)

	_, err = checksumForAsset(content, "other-binary")
	require.Error(t, err)
}

func TestSelectSystemUpdateRelease(t *testing.T) {
	// GitHub returned the two-digit runs before the three-digit runs.
	releases := []githubRelease{
		{TagName: "continuous-99-ee877e1"},
		{TagName: "continuous-98-10bb5a1"},
		{TagName: "continuous-102-1cc3581"},
		{TagName: "continuous-101-d666c40"},
		{TagName: "continuous-100-b69ee2a"},
		{TagName: "continuous-r00000104-ab12345", Draft: true},
	}
	latest, available := selectSystemUpdateRelease(releases, releases[0].TagName)
	require.Same(t, &releases[2], latest)
	require.True(t, available)

	_, available = selectSystemUpdateRelease(releases, releases[2].TagName)
	require.False(t, available)
	_, available = selectSystemUpdateRelease(releases[:2], releases[2].TagName)
	require.False(t, available, "a stale release list must not offer a downgrade")

	releases = append(releases, githubRelease{TagName: "continuous-r00000103-abcdef0"})
	latest, available = selectSystemUpdateRelease(releases, "continuous-102-1cc3581")
	require.Same(t, &releases[6], latest)
	require.True(t, available)
	_, available = selectSystemUpdateRelease(releases, "continuous-r00000104-ab12345")
	require.False(t, available)
}

func TestSelectSystemUpdateReleaseOtherTags(t *testing.T) {
	releases := []githubRelease{
		{TagName: "v2.1.0", Draft: true},
		{TagName: "v2.0.0"},
		{TagName: "continuous-102-1cc3581"},
	}
	latest, available := selectSystemUpdateRelease(releases, "v1.0.0")
	require.Same(t, &releases[1], latest)
	require.True(t, available)
	_, available = selectSystemUpdateRelease(releases, "v2.0.0")
	require.False(t, available)
	latest, available = selectSystemUpdateRelease(releases[:1], "v2.0.0")
	require.Nil(t, latest)
	require.False(t, available)
}

func TestSelectSystemUpdateAssets(t *testing.T) {
	release := githubRelease{Assets: []githubReleaseAsset{
		{Name: "other-binary", Size: 1234},
		{Name: systemUpdateAssetName, Size: 1234},
		{Name: "checksums.txt", Size: 456},
	}}

	binaryAsset, checksumsAsset := selectSystemUpdateAssets(release)
	if systemUpdatePlatformSupported() {
		require.NotNil(t, binaryAsset)
		require.Equal(t, systemUpdateAssetName, binaryAsset.Name)
	} else {
		require.Nil(t, binaryAsset)
	}
	require.NotNil(t, checksumsAsset)
	require.Equal(t, "checksums.txt", checksumsAsset.Name)
}

func TestValidateGitHubDownloadURL(t *testing.T) {
	allowed := []string{
		"https://github.com/owner/repository/releases/download/v1/nachoai",
		"https://release-assets.githubusercontent.com/example",
	}
	for _, value := range allowed {
		parsed, err := url.Parse(value)
		require.NoError(t, err)
		require.NoError(t, validateGitHubDownloadURL(parsed))
	}

	blocked := []string{
		"http://github.com/owner/repository/releases/download/v1/nachoai",
		"https://github.com.example.test/update",
		"https://example.com/update",
	}
	for _, value := range blocked {
		parsed, err := url.Parse(value)
		require.NoError(t, err)
		require.Error(t, validateGitHubDownloadURL(parsed))
	}
}

func TestInstallAndRollbackStagedBinary(t *testing.T) {
	directory := t.TempDir()
	targetPath := filepath.Join(directory, "new-api")
	stagedPath := filepath.Join(directory, "new-api-update")
	require.NoError(t, os.WriteFile(targetPath, []byte("old"), 0755))
	require.NoError(t, os.WriteFile(stagedPath, []byte("new"), 0755))

	backupPath, err := installStagedBinary(stagedPath, targetPath)
	require.NoError(t, err)
	targetData, err := os.ReadFile(targetPath)
	require.NoError(t, err)
	require.Equal(t, "new", string(targetData))
	backupData, err := os.ReadFile(backupPath)
	require.NoError(t, err)
	require.Equal(t, "old", string(backupData))

	require.NoError(t, rollbackInstalledBinary(targetPath, backupPath))
	targetData, err = os.ReadFile(targetPath)
	require.NoError(t, err)
	require.Equal(t, "old", string(targetData))
}
