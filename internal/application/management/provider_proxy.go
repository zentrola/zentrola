package management

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/catalog"
)

var errInvalidProviderProxy = errors.New("invalid provider proxy")

const (
	maxProxyHeaders = 32
	// proxyCredentialMask 是管理端展示代理用户名、密码时的占位值；原样提交表示沿用已保存的值。
	proxyCredentialMask = "******"
)

// ProviderProxyTestInput 描述一次尚未保存的代理配置测试。ProviderID 为 0 表示新增服务商，
// 此时没有可沿用的凭据。TargetURL 是经代理访问的网址，不要求是服务商的接口地址。
type ProviderProxyTestInput struct {
	ProviderID   int64
	TargetURL    string
	NetworkScope string
	ProxyURL     string
	ProxyHeaders []ProviderProxyHeaderInput
}

func (input *ProviderProxyTestInput) Normalize() {
	input.TargetURL = strings.TrimSpace(input.TargetURL)
	if input.NetworkScope == "" {
		input.NetworkScope = catalog.NetworkScopePublic
	}
	input.ProxyURL = normalizeProxyInput(input.ProxyURL, input.ProxyHeaders)
}

func (input ProviderProxyTestInput) Valid() bool {
	targetURL, ok := optionalURL(input.TargetURL, false, input.NetworkScope)
	return input.ProviderID >= 0 && ok && targetURL != nil && validProxyInput(input.ProxyURL, input.ProxyHeaders)
}

// ProxyTestTarget 是代理测试要访问的网址。
type ProxyTestTarget struct {
	ProviderID   int64
	TargetURL    string
	NetworkScope string
}

// ProxyTestResult 描述代理测试结果。OK 只表示经代理收到了目标网站的响应，HTTPStatus 可能是
// 401、404 等；失败时 HTTPStatus 是代理拒绝建立隧道时返回的状态码（如有）。
type ProxyTestResult struct {
	OK         bool   `json:"ok"`
	Code       string `json:"code"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	LatencyMS  int64  `json:"latencyMs"`
}

// ProxyTester 经指定代理访问目标网址，不携带任何服务商凭据。
type ProxyTester interface {
	TestProxy(context.Context, ProxyTestTarget, *catalog.OutboundProxy) ProxyTestResult
}

// TestProviderProxy 使用表单中尚未保存的代理配置访问指定网址，不修改任何数据。
// 掩码与留空的 Header 按保存时的同一规则沿用原值。
func (s *ProviderService) TestProviderProxy(ctx context.Context, actor admin.Identity, input ProviderProxyTestInput) (ProxyTestResult, error) {
	input.Normalize()
	if !input.Valid() {
		return ProxyTestResult{}, appsec.ErrInvalidArgument
	}
	if dependencyMissing(s.proxyTester) {
		return ProxyTestResult{}, appsec.ErrUnavailable
	}
	var provider Provider
	// 新增服务商时也要进入读取会话，由存储层复核操作者身份。
	err := s.store.ReadProvider(ctx, actor, func(reader ProviderReadSession) error {
		if input.ProviderID == 0 {
			return nil
		}
		var err error
		provider, err = reader.Provider(ctx, input.ProviderID)
		return err
	})
	if err != nil {
		return ProxyTestResult{}, err
	}
	normalized, _, ok := normalizeProxyURL(input.ProxyURL)
	if !ok {
		return ProxyTestResult{}, appsec.ErrInvalidArgument
	}
	proxyURL, err := s.resolveProxyURL(provider, normalized)
	var headers map[string]string
	if err == nil {
		headers, err = s.resolveProxyHeaders(provider, input.ProxyHeaders)
	}
	if errors.Is(err, errInvalidProviderProxy) {
		return ProxyTestResult{}, appsec.ErrInvalidArgument
	}
	if err != nil {
		return ProxyTestResult{Code: "PROXY_CONFIGURATION_UNRECOVERABLE"}, nil
	}
	return s.proxyTester.TestProxy(ctx, ProxyTestTarget{
		ProviderID: input.ProviderID, TargetURL: strings.TrimSuffix(input.TargetURL, "/"), NetworkScope: input.NetworkScope,
	}, &catalog.OutboundProxy{URL: proxyURL, Headers: headers}), nil
}

// normalizeProxyInput 去除代理地址与 Header 的首尾空白；Header 就地修改。
func normalizeProxyInput(proxyURL string, headers []ProviderProxyHeaderInput) string {
	for index := range headers {
		headers[index].Key = strings.TrimSpace(headers[index].Key)
		headers[index].Value = strings.TrimSpace(headers[index].Value)
	}
	return strings.TrimSpace(proxyURL)
}

// validProxyInput 校验代理地址与 Header 的格式；掩码和空 Header 值能否沿用由用例结合当前数据判断。
func validProxyInput(proxyURL string, headers []ProviderProxyHeaderInput) bool {
	normalized, _, ok := normalizeProxyURL(proxyURL)
	if !ok || len(headers) > maxProxyHeaders {
		return false
	}
	parsed, _ := url.Parse(normalized)
	if catalog.SOCKSProxyScheme(parsed.Scheme) && len(headers) > 0 {
		return false
	}
	seen := make(map[string]struct{}, len(headers))
	for _, header := range headers {
		key := http.CanonicalHeaderKey(header.Key)
		if !validHeaderName(key) {
			return false
		}
		key = strings.ToLower(key)
		if _, duplicate := seen[key]; duplicate {
			return false
		}
		seen[key] = struct{}{}
		// 空值表示编辑时保留已有密文，是否存在由用例结合当前数据判断。
		if header.Value != "" && !validHeaderValue(header.Value) {
			return false
		}
	}
	return true
}

func normalizeProxyURL(raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if !validText(raw, 2048) {
		return "", "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || !catalog.ValidProxyScheme(u.Scheme) ||
		u.RawQuery != "" || u.Fragment != "" || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return "", "", false
	}
	normalized := strings.TrimSuffix(raw, "/")
	displayURL, err := url.Parse(normalized)
	if err != nil {
		return "", "", false
	}
	if displayURL.User != nil {
		if _, hasPassword := displayURL.User.Password(); hasPassword {
			displayURL.User = url.UserPassword(proxyCredentialMask, proxyCredentialMask)
		} else {
			displayURL.User = url.User(proxyCredentialMask)
		}
	}
	// net/url 会把 Userinfo 中的星号转义为 %2A；管理端展示需要保留直观掩码，
	// 同时确保后续原样回传时能与数据库中的展示值稳定匹配。
	display := strings.ReplaceAll(displayURL.String(), "%2A", "*")
	return normalized, display, true
}

func proxyOwner(providerID int64, field string) catalog.ProviderProxyOwner {
	return catalog.ProviderProxyOwner{ProviderID: providerID, Field: field}
}

func configuredProxyHeaders(headers map[string]string) []ProviderProxyHeader {
	names := make([]string, 0, len(headers))
	for key := range headers {
		names = append(names, key)
	}
	sort.Strings(names)
	result := make([]ProviderProxyHeader, 0, len(names))
	for _, key := range names {
		result = append(result, ProviderProxyHeader{Key: key, Configured: true})
	}
	return result
}

// resolveProxyURL 把地址中的掩码替换为已保存的用户名或密码，两者分别判断；没有掩码时原样返回，
// 因此删除凭据即改为无认证。没有可沿用的值时返回 errInvalidProviderProxy，避免把掩码当成真实凭据。
func (s *ProviderService) resolveProxyURL(current Provider, normalized string) (string, error) {
	parsed, err := url.Parse(normalized)
	if err != nil {
		return "", errInvalidProviderProxy
	}
	if parsed.User == nil {
		return normalized, nil
	}
	username := parsed.User.Username()
	password, hasPassword := parsed.User.Password()
	keepUsername := username == proxyCredentialMask
	keepPassword := hasPassword && password == proxyCredentialMask
	if !keepUsername && !keepPassword {
		return normalized, nil
	}
	if !current.ProxyEnabled || current.ProxyURLSealed.KeyVersion == 0 {
		return "", errInvalidProviderProxy
	}
	plain, err := s.cipher.DecryptProviderProxy(current.ProxyURLSealed, proxyOwner(current.ID, "url"))
	if err != nil {
		return "", err
	}
	stored, err := url.Parse(string(plain))
	clear(plain)
	if err != nil {
		return "", errors.New("stored provider proxy URL is malformed")
	}
	if stored.User == nil {
		return "", errInvalidProviderProxy
	}
	if keepUsername {
		username = stored.User.Username()
	}
	if keepPassword {
		storedPassword, ok := stored.User.Password()
		if !ok {
			return "", errInvalidProviderProxy
		}
		password = storedPassword
	}
	if hasPassword {
		parsed.User = url.UserPassword(username, password)
	} else {
		parsed.User = url.User(username)
	}
	return strings.TrimSuffix(parsed.String(), "/"), nil
}

// resolveProxyHeaders 返回完整的代理 Header；值为空时沿用同名的已保存值。
func (s *ProviderService) resolveProxyHeaders(current Provider, inputs []ProviderProxyHeaderInput) (map[string]string, error) {
	existing := map[string]string{}
	if current.ProxyHeadersSealed.KeyVersion > 0 {
		plain, err := s.cipher.DecryptProviderProxy(current.ProxyHeadersSealed, proxyOwner(current.ID, "headers"))
		if err != nil {
			return nil, err
		}
		err = json.Unmarshal(plain, &existing)
		clear(plain)
		if err != nil {
			return nil, err
		}
	}
	headers := make(map[string]string, len(inputs))
	for _, item := range inputs {
		key := http.CanonicalHeaderKey(strings.TrimSpace(item.Key))
		if !validHeaderName(key) {
			return nil, errInvalidProviderProxy
		}
		for existingKey := range headers {
			if strings.EqualFold(existingKey, key) {
				return nil, errInvalidProviderProxy
			}
		}
		value := item.Value
		if value == "" {
			for existingKey, existingValue := range existing {
				if strings.EqualFold(existingKey, key) {
					value = existingValue
					break
				}
			}
		}
		// 没有可沿用的值时 value 仍为空，同样在此拒绝。
		if !validHeaderValue(value) {
			return nil, errInvalidProviderProxy
		}
		headers[key] = value
	}
	return headers, nil
}

func (s *ProviderService) applyProviderProxy(current Provider, input ProviderInput) (Provider, error) {
	if !input.ProxyEnabled {
		current.ProxyEnabled = false
		current.ProxyURL = nil
		current.ProxyHeaders = []ProviderProxyHeader{}
		current.ProxyURLSealed = catalog.SealedCredential{}
		current.ProxyHeadersSealed = catalog.SealedCredential{}
		return current, nil
	}

	proxyURL := strings.TrimSpace(input.ProxyURL)
	normalized, _, ok := normalizeProxyURL(proxyURL)
	if !ok || len(input.ProxyHeaders) > maxProxyHeaders {
		return Provider{}, errInvalidProviderProxy
	}
	parsed, _ := url.Parse(normalized)
	if catalog.SOCKSProxyScheme(parsed.Scheme) && len(input.ProxyHeaders) > 0 {
		return Provider{}, errInvalidProviderProxy
	}
	// 地址与展示值完全一致说明没有改动，直接保留密文，不必解密。
	unchanged := current.ProxyEnabled && current.ProxyURLSealed.KeyVersion > 0 &&
		current.ProxyURL != nil && proxyURL == *current.ProxyURL
	if !unchanged {
		resolved, err := s.resolveProxyURL(current, normalized)
		if err != nil {
			return Provider{}, err
		}
		resolved, display, ok := normalizeProxyURL(resolved)
		if !ok {
			return Provider{}, errInvalidProviderProxy
		}
		plain := []byte(resolved)
		sealed, err := s.cipher.EncryptProviderProxy(plain, proxyOwner(current.ID, "url"))
		clear(plain)
		if err != nil {
			return Provider{}, err
		}
		current.ProxyURL = &display
		current.ProxyURLSealed = sealed
	}

	headers, err := s.resolveProxyHeaders(current, input.ProxyHeaders)
	if err != nil {
		return Provider{}, err
	}
	current.ProxyEnabled = true
	current.ProxyHeaders = configuredProxyHeaders(headers)
	current.ProxyHeadersSealed = catalog.SealedCredential{}
	if len(headers) > 0 {
		plain, err := json.Marshal(headers)
		if err != nil {
			return Provider{}, err
		}
		sealed, err := s.cipher.EncryptProviderProxy(plain, proxyOwner(current.ID, "headers"))
		clear(plain)
		if err != nil {
			return Provider{}, err
		}
		current.ProxyHeadersSealed = sealed
	}
	return current, nil
}
