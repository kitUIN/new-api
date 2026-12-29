package service

import (
	"encoding/base64"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/tidwall/gjson"
)

func TestRelayImageCacheDoesNotRetainRequestThroughMIME(t *testing.T) {
	c, err := NewRelayImageCache(t.TempDir(), 1<<20, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	dataURL := "data:image/png;base64," + strings.Repeat("A", 1<<20)
	mime := dataURL[len("data:"):len("data:image/png")]
	_, release, ok := c.Put(7, mime, ".png", []byte("asset"), "https://origin.test")
	if !ok {
		t.Fatal("put failed")
	}
	release()

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) != 1 {
		t.Fatalf("expected one cached asset, got %d", len(c.entries))
	}
	for _, entry := range c.entries {
		if entry.mime != mime {
			t.Fatalf("cached MIME = %q, want %q", entry.mime, mime)
		}
		if unsafe.StringData(entry.mime) == unsafe.StringData(mime) {
			t.Fatal("cached MIME still references the request buffer")
		}
	}
}

func TestRelayImageCacheURLAndRewrite(t *testing.T) {
	dir := t.TempDir()
	c, err := NewRelayImageCache(dir, 2<<20, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	data := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64<<10)...)
	encoded := base64.StdEncoding.EncodeToString(data)
	body := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,` + encoded + `"}}]}]}`)
	rewritten, release, count := RewriteRelayAssetURLs(body, c, RelayAssetRewriteOptions{Protocol: "chat", UserID: 7, BaseURL: "http://example.test"})
	defer release()
	if count != 1 || strings.Contains(string(rewritten), "data:image") || !strings.Contains(string(rewritten), "http://example.test/relay-images/") {
		t.Fatalf("unexpected rewrite: count=%d body prefix=%s", count, string(rewritten[:min(len(rewritten), 120)]))
	}
	u := string(rewritten)
	assetURL := gjson.Get(u, "messages.0.content.0.image_url.url").String()
	req := httptest.NewRequest("GET", assetURL, nil)
	req.URL.Scheme = "http"
	req.URL.Host = "example.test"
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, req)
	if rr.Code != 200 || rr.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("serve status=%d type=%q", rr.Code, rr.Header().Get("Content-Type"))
	}
	if _, err := os.Stat(dir + "/assets.bin"); err != nil {
		t.Fatal(err)
	}
}

func TestRelayWebSocketImageLeaseOnUnchangedURL(t *testing.T) {
	t.Setenv("RELAY_IMAGE_CDN_URL", "https://cdn.test")
	c, err := NewRelayImageCache(t.TempDir(), 256<<10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	const base = "https://origin.test"
	image := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64<<10)...)
	data := base64.StdEncoding.EncodeToString(image)
	file := base64.StdEncoding.EncodeToString(append([]byte("%PDF-"), make([]byte, 64<<10)...))
	body := []byte(`{"input":[{"type":"function_call_output","output":[{"type":"input_image","image_url":"data:image/png;base64,` + data + `"},{"type":"input_file","file_data":"data:application/pdf;base64,` + file + `"}]}]}`)
	opt := RelayAssetRewriteOptions{Protocol: "responses", UserID: 7, BaseURL: base, ImagesOnly: true}
	first, done, n := RewriteRelayAssetURLs(body, c, opt)
	done()
	if n != 1 || !strings.HasPrefix(gjson.GetBytes(first, "input.0.output.0.image_url").Str, "https://cdn.test/relay-images/") ||
		gjson.GetBytes(first, "input.0.output.1.file_data").Str != "data:application/pdf;base64,"+file {
		t.Fatal("expected only the tool image to be rewritten")
	}
	next, release, n := RewriteRelayAssetURLs(first, c, opt)
	if n != 0 || string(next) != string(first) {
		t.Fatal("a valid signed URL should stay stable")
	}
	// Pressure from another user must not evict an unchanged but active URL.
	other := make([]byte, 256<<10)
	if _, _, ok := c.Put(8, "image/png", ".png", other, base); ok {
		t.Fatal("cache evicted a leased image")
	}
	release()
	_, releaseOther, ok := c.Put(8, "image/png", ".png", other, base)
	if !ok {
		t.Fatal("cache did not release the image after the turn")
	}
	releaseOther()
}
