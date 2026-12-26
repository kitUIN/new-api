package service

import (
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/tidwall/gjson"
)

func TestRelayImageCDN(t *testing.T) {
	const origin = "https://api.example.test"
	const cdn = "https://img.example.test"
	const header = "Cloudflare-CDN-Cache-Control"
	t.Setenv("RELAY_IMAGE_CDN_URL", cdn+"/")
	c, err := NewRelayImageCache(t.TempDir(), 1<<20, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	put := func(user int, mime, ext string) string {
		t.Helper()
		u, release, ok := c.Put(user, mime, ext, []byte("asset"), origin)
		if !ok {
			t.Fatal("put failed")
		}
		release()
		return u
	}
	image := put(7, "image/png", ".png")
	file := put(7, "application/pdf", ".pdf")
	if !strings.HasPrefix(image, cdn+"/relay-images/") || !strings.HasPrefix(file, origin+"/relay-files/") {
		t.Fatal("unexpected image or file origin")
	}
	if put(8, "image/png", ".png") == image {
		t.Fatal("different users shared an image URL")
	}
	get := func(u string, status int, cacheable bool) {
		t.Helper()
		req := httptest.NewRequest("GET", u, nil)
		w := httptest.NewRecorder()
		c.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("status=%d downstream cache control=%q", w.Code, w.Header().Get("Cache-Control"))
		}
		value := w.Header().Get(header)
		if !cacheable {
			if value != "" {
				t.Fatalf("unexpected CDN header: %s", value)
			}
			return
		}
		var age int64
		expiry, _ := strconv.ParseInt(req.URL.Query().Get("expires"), 10, 64)
		if _, err := fmt.Sscanf(value, "public, max-age=%d, must-revalidate, stale-if-error=0", &age); err != nil ||
			age <= 0 || age+time.Now().Unix() >= expiry {
			t.Fatalf("invalid CDN lifetime: %q", value)
		}
	}
	get(image, 200, true)
	get(strings.Replace(image, cdn, origin, 1), 200, false)
	get(file, 200, false)
	get(strings.Replace(file, origin, cdn, 1), 200, false)
	get(strings.Split(image, "?")[0], 404, false)
	get(image+"0", 404, false)

	// Simulate a previous issuance without depending on wall-clock sleeps.
	path := strings.TrimPrefix(strings.Split(image, "?")[0], cdn)
	entry := c.entries[strings.TrimPrefix(path, "/relay-images/")]
	signed := func(d time.Duration) string {
		c.mu.Lock()
		defer c.mu.Unlock()
		entry.signedUntil = time.Now().Add(d)
		exp := strconv.FormatInt(entry.signedUntil.Unix(), 10)
		return cdn + path + "?expires=" + exp + "&signature=" + c.sign(path, exp)
	}
	previous := signed(30 * time.Minute)
	if previous != put(7, "image/png", ".png") {
		t.Fatal("fresh signed URL changed")
	}
	get(previous, 200, true)
	short := signed(4 * time.Second)
	get(short, 200, false)
	if short == put(7, "image/png", ".png") {
		t.Fatal("nearly expired link was reused")
	}
	get(signed(-time.Second), 404, false)
}

func TestRelayImageCDNRequiresHTTPSOrigin(t *testing.T) {
	for _, raw := range []string{"http://img.test", "https://user@img.test", "https://img.test/path", "https://img.test?x=1", "https://img.test#fragment"} {
		t.Setenv("RELAY_IMAGE_CDN_URL", raw)
		if c, err := NewRelayImageCache(t.TempDir(), 1<<20, time.Minute); err == nil {
			c.Close()
			t.Fatalf("accepted invalid CDN origin %q", raw)
		}
	}
}

func TestRelayImageCDNConversationRenewal(t *testing.T) {
	const cdn = "https://img.example.test"
	const base = "https://api.example.test"
	t.Setenv("RELAY_IMAGE_CDN_URL", cdn)
	t.Setenv("RELAY_IMAGE_CDN_TTL_SECONDS", "86400")
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		c, err := NewRelayImageCache(dir, 1<<20, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		put := func(mime, ext string) string {
			t.Helper()
			u, done, ok := c.Put(7, mime, ext, []byte("asset"), base)
			if !ok {
				t.Fatal("put failed")
			}
			done()
			return u
		}
		check := func(u string, status int, ttl time.Duration) {
			t.Helper()
			r := httptest.NewRequest("GET", u, nil)
			w := httptest.NewRecorder()
			c.ServeHTTP(w, r)
			if w.Code != status {
				t.Fatalf("got %d, want %d", w.Code, status)
			}
			if status == 200 {
				exp, _ := strconv.ParseInt(r.URL.Query().Get("expires"), 10, 64)
				if got := exp - time.Now().Unix(); got != int64(ttl.Seconds()) {
					t.Fatalf("remaining seconds=%d, want %v", got, ttl)
				}
			}
			want := ""
			if status == 200 && strings.HasPrefix(u, cdn) {
				want = fmt.Sprintf("public, max-age=%d, must-revalidate, stale-if-error=0", int64(ttl.Seconds())-5)
			}
			if got := w.Header().Get("Cloudflare-CDN-Cache-Control"); got != want {
				t.Fatalf("CDN header=%q want=%q", got, want)
			}
		}
		image := put("image/png", ".png")
		file := put("application/pdf", ".pdf")
		check(image, 200, 24*time.Hour)
		check(file, 200, time.Hour)
		time.Sleep(23 * time.Hour)
		check(file, 404, 0)
		check(image, 200, time.Hour)

		type format struct {
			protocol, body, field string
			channel               int
		}
		formats := []format{
			{"chat", `{"messages":[{"content":[{"type":"image_url","image_url":{"url":"%s"}}]}]}`, "messages.0.content.0.image_url.url", 0},
			{"responses", `{"input":[{"type":"message","content":[{"type":"input_image","image_url":"%s"}]}]}`, "input.0.content.0.image_url", 0},
			{"claude", `{"messages":[{"content":[{"type":"image","source":{"type":"url","url":"%s"}}]}]}`, "messages.0.content.0.source.url", constant.ChannelTypeAnthropic},
			{"gemini", `{"contents":[{"parts":[{"fileData":{"mimeType":"image/png","fileUri":"%s"}}]}]}`, "contents.0.parts.0.fileData.fileUri", constant.ChannelTypeGemini},
		}
		turn := func(f format, user int, raw string, changes int) string {
			t.Helper()
			body := []byte(fmt.Sprintf(f.body, raw))
			b, done, n := RewriteRelayAssetURLs(body, c, RelayAssetRewriteOptions{
				Protocol: f.protocol, ChannelType: f.channel, UserID: user, BaseURL: base,
			})
			defer done()
			if n != changes || changes == 0 && string(b) != string(body) {
				t.Fatalf("%s: got %d edits, want %d", f.protocol, n, changes)
			}
			return gjson.GetBytes(b, f.field).String()
		}
		turn(formats[0], 7, image, 0)
		time.Sleep(time.Hour + time.Minute)
		c.cleanup()
		check(image, 404, 0)
		turn(formats[0], 8, image, 0)
		turn(formats[0], 7, image+"0", 0)
		turn(formats[0], 7, strings.Replace(image, cdn, "https://elsewhere.test", 1), 0)
		turn(formats[0], 7, file, 0)
		newURL := turn(formats[0], 7, image, 1)
		for _, f := range formats[1:] {
			if turn(f, 7, image, 1) != newURL {
				t.Fatal("renewed URLs should be reused")
			}
		}
		check(image, 404, 0)
		check(newURL, 200, 24*time.Hour)
		time.Sleep(24*time.Hour + time.Minute)
		c.cleanup()
		turn(formats[0], 7, newURL, 0)
		check(put("image/png", ".png"), 200, 24*time.Hour)
	})
}

func TestRelayImageCDNTTLValidation(t *testing.T) {
	t.Setenv("RELAY_IMAGE_CDN_URL", "https://img.example.test")
	for _, raw := range []string{"0", "59", "86401", "24h"} {
		t.Setenv("RELAY_IMAGE_CDN_TTL_SECONDS", raw)
		if c, err := NewRelayImageCache(t.TempDir(), 1<<20, time.Hour); err == nil {
			c.Close()
			t.Fatalf("invalid CDN TTL accepted: %q", raw)
		}
	}
}
