package helperrelease

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
)

// Resolve runs only before committing an enabled deployment. Never follow a
// moving "latest" tag during a download, redemption or node startup.
func (r *Release) Resolve(ctx context.Context) error {
	if !repoPattern.MatchString(r.Repo) {
		return h.ErrInput
	}
	endpoint := "latest"
	if r.Version != "" {
		if !versionPattern.MatchString(r.Version) || len(r.Version) > 64 {
			return h.ErrInput
		}
		endpoint = "tags/v" + r.Version
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+r.Repo+"/releases/"+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot query GitHub releases: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub release lookup returned %d", res.StatusCode)
	}
	var info struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	raw, err := readBounded(res.Body, 1<<20)
	if err != nil || common.Unmarshal(raw, &info) != nil || info.Draft || (r.Version == "" && info.Prerelease) {
		return errors.New("invalid ChatGPT helper GitHub release")
	}
	version, ok := strings.CutPrefix(info.Tag, "v")
	if !ok || !r.matchesVersion(version) {
		return errors.New("unexpected ChatGPT helper release tag")
	}
	for _, asset := range info.Assets {
		if asset.Name != "manifest.json" {
			continue
		}
		pin, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if asset.Digest == "" {
			// Older GitHub assets may have no digest. Pin the actual manifest
			// bytes from the same release before validating either template.
			fixed := *r
			fixed.Version = version
			b, err := fixed.download(ctx, "manifest.json", 16384)
			if err != nil {
				return err
			}
			pin = h.Digest(b)
			downloadLock.Lock()
			err = fixed.cache(pin, b)
			downloadLock.Unlock()
			if err != nil {
				return err
			}
		} else if !ok {
			return errors.New("unsupported ChatGPT helper manifest digest")
		}
		return r.UseResolved(version, pin)
	}
	return errors.New("ChatGPT helper release is missing manifest.json")
}

func (r Release) matchesVersion(version string) bool {
	return len(version) <= 64 && versionPattern.MatchString(version) && (r.Version == "" || version == r.Version)
}

func (r *Release) UseResolved(version, pin string) error {
	if !r.matchesVersion(version) || !validSHA(pin) {
		return errors.New("invalid saved ChatGPT helper release")
	}
	r.Version, r.Pin = version, strings.ToLower(pin)
	return nil
}
