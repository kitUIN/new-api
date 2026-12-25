package service

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/model"
)

type UpstreamProxyInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

var invalidProxy = errors.New("请填写有效的 HTTP、HTTPS、SOCKS5 或 SOCKS5H 代理地址")

func parseProxyURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > 4096 || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(u.Host, ":") {
		return nil, invalidProxy
	}
	switch u.Scheme {
	case "http", "https":
	case "socks5", "socks5h":
		if u.Port() == "" {
			return nil, invalidProxy
		}
	default:
		return nil, invalidProxy
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, invalidProxy
		}
	}
	if u.User != nil && u.User.Username() == "" {
		return nil, invalidProxy
	}
	u.Path = ""
	return u, nil
}

func prepareProxy(id int, input UpstreamProxyInput) (model.UpstreamProxy, error) {
	p := model.UpstreamProxy{ID: id, Name: strings.TrimSpace(input.Name)}
	if utf8.RuneCountInString(p.Name) > 128 {
		return p, errors.New("代理名称过长")
	}
	if id > 0 && strings.TrimSpace(input.URL) == "" {
		if p.Name == "" {
			return p, errors.New("请填写代理名称")
		}
		return p, nil
	}
	u, err := parseProxyURL(input.URL)
	if err != nil {
		return p, err
	}
	p.Endpoint = u.Scheme + "://" + u.Host
	if len(p.Endpoint) > 512 {
		return p, invalidProxy
	}
	p.Authenticated = u.User != nil
	if p.Name == "" {
		p.Name = u.Host
	}
	if utf8.RuneCountInString(p.Name) > 128 {
		return p, errors.New("代理名称过长")
	}
	cipher, err := openAICipher()
	if err != nil {
		return p, err
	}
	sealed := cipher.Seal(nil, nil, []byte(u.String()), []byte("upstream-proxy:"+p.Endpoint))
	p.Secret = base64.StdEncoding.EncodeToString(sealed)
	return p, nil
}

func upstreamProxyURL(id int) (string, error) {
	p, err := model.GetUpstreamProxy(id)
	if err != nil {
		return "", errors.New("无法找到已选代理")
	}
	if !p.Enabled {
		return "", model.ErrUpstreamProxyDisabled
	}
	return decryptUpstreamProxy(p)
}

func decryptUpstreamProxy(p *model.UpstreamProxy) (string, error) {
	cipher, err := openAICipher()
	if err != nil {
		return "", err
	}
	sealed, err := base64.StdEncoding.DecodeString(p.Secret)
	if err != nil {
		return "", invalidProxy
	}
	raw, err := cipher.Open(nil, nil, sealed, []byte("upstream-proxy:"+p.Endpoint))
	if err != nil || len(raw) == 0 {
		return "", errors.New("无法解密代理地址，请检查 CRYPTO_SECRET")
	}
	return string(raw), nil
}

func AddUpstreamProxies(items []UpstreamProxyInput) error {
	if len(items) == 0 || len(items) > 200 {
		return errors.New("一次可添加 1 至 200 个代理")
	}
	proxies := make([]model.UpstreamProxy, 0, len(items))
	for i, item := range items {
		p, err := prepareProxy(0, item)
		if err != nil {
			return fmt.Errorf("第 %d 行：%w", i+1, err)
		}
		proxies = append(proxies, p)
	}
	return model.AddUpstreamProxies(proxies)
}

func UpdateUpstreamProxy(id int, input UpstreamProxyInput) error {
	p, err := prepareProxy(id, input)
	if err != nil {
		return err
	}
	if err = model.UpdateUpstreamProxy(p); err != nil {
		return err
	}
	if p.Secret != "" {
		ResetProxyClientCache()
	}
	return nil
}

// An omitted choice preserves an existing binding. Explicit zero with no URL
// clears it. The original per-account URL remains supported.
type OpenAIProxyChoice struct {
	ProxyID *int   `json:"proxy_id"`
	Proxy   string `json:"proxy"`
}

func (choice OpenAIProxyChoice) resolve(a *model.OpenAIAccount) (string, error) {
	raw := strings.TrimSpace(choice.Proxy)
	if choice.ProxyID == nil && raw == "" && a.HasProxy {
		key, err := openCredential(a)
		if err != nil {
			return "", err
		}
		return key.Proxy, nil
	}
	a.ProxyID = 0
	if choice.ProxyID != nil {
		a.ProxyID = *choice.ProxyID
		if a.ProxyID < 0 || (a.ProxyID != 0 && raw != "") {
			return "", invalidProxy
		}
	}
	if a.ProxyID > 0 {
		return upstreamProxyURL(a.ProxyID)
	}
	if raw == "" {
		return "", nil
	}
	u, err := parseProxyURL(raw)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func SetOpenAIAccountProxy(id int, choice OpenAIProxyChoice) error {
	if choice.ProxyID == nil && strings.TrimSpace(choice.Proxy) == "" {
		return invalidProxy
	}
	a, err := model.GetOpenAIAccount(id)
	if err != nil {
		return err
	}
	key, err := decryptOpenAICredential(a)
	if err != nil {
		return err
	}
	key.Proxy, err = choice.resolve(a)
	if err != nil {
		return err
	}
	a.HasProxy = key.Proxy != ""
	if err = sealOpenAICredential(a, key); err != nil {
		return err
	}
	return model.SetOpenAIAccountProxy(a)
}
