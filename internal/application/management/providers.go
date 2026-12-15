package management

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/catalog"
	"github.com/zentrola/zentrola/internal/domain/operation"
	"github.com/zentrola/zentrola/internal/domain/shared"
)

// ProviderService 聚合服务商配置、初始化和模型发现用例。
type ProviderService struct {
	store           ProviderStore
	ids             shared.IDGenerator
	cipher          Cipher
	connectionProbe resourceConnectionProbe
	now             func() time.Time
	discoverer      ModelDiscoverer
	subscriptions   []SubscriptionAdapter
}

type ProviderReadSession interface {
	ProviderReader
	ResourceReader
	ModelReader
}

type resourceConnectionProbe interface {
	TestResource(context.Context, admin.Identity, int64, appsec.RequestMeta) (ConnectionResult, error)
	TestResourceSelection(context.Context, admin.Identity, int64, string, int64, appsec.RequestMeta) (ConnectionResult, error)
}

type ProviderSession interface {
	ProviderReadSession
	KnowledgeModelReader
	ProviderWriter
	ModelWriter
	AuditWriter
}

type ProviderStore interface {
	ReadProvider(context.Context, admin.Identity, func(ProviderReadSession) error) error
	WriteProvider(context.Context, admin.Identity, func(ProviderSession) error) error
}

type providerStoreAdapter struct{ Store }

func (s providerStoreAdapter) ReadProvider(ctx context.Context, actor admin.Identity, fn func(ProviderReadSession) error) error {
	if dependencyMissing(s.Store) {
		return appsec.ErrUnavailable
	}
	return s.Read(ctx, actor, func(reader Reader) error { return fn(reader) })
}

func (s providerStoreAdapter) WriteProvider(ctx context.Context, actor admin.Identity, fn func(ProviderSession) error) error {
	if dependencyMissing(s.Store) {
		return appsec.ErrUnavailable
	}
	return s.Write(ctx, actor, func(writer Writer) error { return fn(writer) })
}

func (s *ProviderService) next(ctx context.Context) (int64, error) {
	return nextID(ctx, s.ids)
}

func (s *ProviderService) withProviderCapabilities(provider Provider) Provider {
	return addProviderCapabilities(provider, s.discoverer, s.subscriptions)
}

func addProviderCapabilities(provider Provider, discoverer ModelDiscoverer, subscriptions []SubscriptionAdapter) Provider {
	provider.ModelSyncSupported = discoverer != nil && discoverer.Supports(modelDiscoverySource(provider, "", ""))
	provider.AuthAdapters = []string{AuthAdapterAPIKey}
	for _, adapter := range subscriptions {
		if adapter.SupportsProvider(provider) {
			provider.AuthAdapters = append(provider.AuthAdapters, adapter.Code())
		}
	}
	return provider
}

func (s *ProviderService) decryptedProviderProxy(provider Provider) (*catalog.OutboundProxy, error) {
	return decryptProviderProxy(s.cipher, provider)
}

var errInvalidProviderProxy = errors.New("invalid provider proxy")

const defaultProviderMappingPriority int32 = 100

var providerProtocols = [...]string{"OPENAI", "ANTHROPIC"}

type providerAuditSnapshot struct {
	Provider
	Mappings []ProviderMapping `json:"mappings"`
}

func providerSnapshot(provider Provider, mappings []ProviderMapping) providerAuditSnapshot {
	return providerAuditSnapshot{Provider: provider, Mappings: mappings}
}

func (input *ProviderInput) Normalize() {
	input.Name = strings.TrimSpace(input.Name)
	input.Website = strings.TrimSpace(input.Website)
	input.ProxyURL = strings.TrimSpace(input.ProxyURL)
	for index := range input.Endpoints {
		input.Endpoints[index].ProtocolType = strings.TrimSpace(input.Endpoints[index].ProtocolType)
		input.Endpoints[index].BaseURL = strings.TrimSpace(input.Endpoints[index].BaseURL)
	}
	for index := range input.ProxyHeaders {
		input.ProxyHeaders[index].Key = strings.TrimSpace(input.ProxyHeaders[index].Key)
		input.ProxyHeaders[index].Value = strings.TrimSpace(input.ProxyHeaders[index].Value)
	}
	for index := range input.Mappings {
		input.Mappings[index].UpstreamModelCode = strings.TrimSpace(input.Mappings[index].UpstreamModelCode)
	}
}

func (input ProviderInput) Valid() bool {
	provider, ok := providerFromInput(Provider{}, input)
	if !ok || !validProviderMappings(provider, input.Mappings) {
		return false
	}
	if !input.ProxyEnabled {
		return true
	}
	normalizedProxyURL, _, ok := normalizeProxyURL(input.ProxyURL)
	if !ok || len(input.ProxyHeaders) > 32 {
		return false
	}
	parsedProxyURL, _ := url.Parse(normalizedProxyURL)
	if catalog.SOCKSProxyScheme(parsedProxyURL.Scheme) && len(input.ProxyHeaders) > 0 {
		return false
	}
	seen := make(map[string]struct{}, len(input.ProxyHeaders))
	for _, header := range input.ProxyHeaders {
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

func optionalURL(raw string, website bool, networkScope ...string) (*string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	if !validText(raw, 2048) {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, false
	}
	if website {
		if u.Scheme != "https" && u.Scheme != "http" {
			return nil, false
		}
	} else {
		scope := catalog.NetworkScopePublic
		if len(networkScope) > 0 {
			scope = networkScope[0]
		}
		if !catalog.ValidNetworkScope(scope) || scope == catalog.NetworkScopePublic && u.Scheme != "https" ||
			scope == catalog.NetworkScopePrivate && u.Scheme != "https" && u.Scheme != "http" {
			return nil, false
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && !catalog.EndpointIPAllowed(ip, scope) {
			return nil, false
		}
	}
	normalized := strings.TrimSuffix(raw, "/")
	return &normalized, true
}

func providerFromInput(current Provider, input ProviderInput) (Provider, bool) {
	if !validText(input.Name, 128) {
		return Provider{}, false
	}
	website, websiteOK := optionalURL(input.Website, true)
	if !websiteOK || len(input.Endpoints) == 0 || len(input.Endpoints) > len(providerProtocols) {
		return Provider{}, false
	}
	seen := make(map[string]struct{}, len(input.Endpoints))
	endpoints := make([]ProviderEndpoint, 0, len(input.Endpoints))
	for _, endpoint := range input.Endpoints {
		networkScope := endpoint.NetworkScope
		if networkScope == "" {
			networkScope = catalog.NetworkScopePublic
		}
		baseURL, ok := optionalURL(endpoint.BaseURL, false, networkScope)
		if !ok || baseURL == nil || !validProviderProtocol(endpoint.ProtocolType) || !catalog.ValidNetworkScope(networkScope) {
			return Provider{}, false
		}
		if _, duplicate := seen[endpoint.ProtocolType]; duplicate {
			return Provider{}, false
		}
		seen[endpoint.ProtocolType] = struct{}{}
		endpoints = append(endpoints, ProviderEndpoint{ProtocolType: endpoint.ProtocolType, BaseURL: *baseURL, NetworkScope: networkScope})
	}
	sort.Slice(endpoints, func(i, j int) bool { return endpoints[i].ProtocolType < endpoints[j].ProtocolType })
	current.Name = input.Name
	current.Website = website
	current.Endpoints = endpoints
	return current, true
}

func validProviderProtocol(protocol string) bool {
	for _, candidate := range providerProtocols {
		if protocol == candidate {
			return true
		}
	}
	return false
}

func validHeaderName(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	const separators = "()<>@,;:\\\"/[]?={} \t"
	for _, ch := range name {
		if ch < 33 || ch > 126 || strings.ContainsRune(separators, ch) {
			return false
		}
	}
	switch strings.ToLower(name) {
	case "host", "connection", "content-length", "proxy-connection", "transfer-encoding", "upgrade":
		return false
	}
	return true
}

func validHeaderValue(value string) bool {
	return value != "" && len(value) <= 4096 && utf8.ValidString(value) &&
		!strings.ContainsAny(value, "\r\n\x00")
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
			displayURL.User = url.UserPassword("******", "******")
		} else {
			displayURL.User = url.User("******")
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
	if !ok || len(input.ProxyHeaders) > 32 {
		return Provider{}, errInvalidProviderProxy
	}
	preserveSealedURL := false
	if current.ProxyEnabled && current.ProxyURLSealed.KeyVersion > 0 && !input.UpdateProxyCredentials {
		if current.ProxyURL != nil && proxyURL == *current.ProxyURL {
			preserveSealedURL = true
		} else {
			plain, err := s.cipher.DecryptProviderProxy(current.ProxyURLSealed, proxyOwner(current.ID, "url"))
			if err != nil {
				return Provider{}, err
			}
			currentURL, currentErr := url.Parse(string(plain))
			clear(plain)
			updatedURL, updatedErr := url.Parse(normalized)
			if currentErr != nil || updatedErr != nil {
				return Provider{}, errInvalidProviderProxy
			}
			updatedURL.User = currentURL.User
			normalized = strings.TrimSuffix(updatedURL.String(), "/")
		}
	}
	normalized, display, ok := normalizeProxyURL(normalized)
	if !ok {
		return Provider{}, errInvalidProviderProxy
	}
	parsedProxyURL, _ := url.Parse(normalized)
	if catalog.SOCKSProxyScheme(parsedProxyURL.Scheme) && len(input.ProxyHeaders) > 0 {
		return Provider{}, errInvalidProviderProxy
	}
	if !preserveSealedURL {
		plain := []byte(normalized)
		sealed, err := s.cipher.EncryptProviderProxy(plain, proxyOwner(current.ID, "url"))
		clear(plain)
		if err != nil {
			return Provider{}, err
		}
		current.ProxyURL = &display
		current.ProxyURLSealed = sealed
	}

	existing := map[string]string{}
	if current.ProxyHeadersSealed.KeyVersion > 0 {
		plain, err := s.cipher.DecryptProviderProxy(current.ProxyHeadersSealed, proxyOwner(current.ID, "headers"))
		if err != nil {
			return Provider{}, err
		}
		err = json.Unmarshal(plain, &existing)
		clear(plain)
		if err != nil {
			return Provider{}, err
		}
	}
	headers := make(map[string]string, len(input.ProxyHeaders))
	for _, item := range input.ProxyHeaders {
		key := http.CanonicalHeaderKey(strings.TrimSpace(item.Key))
		if !validHeaderName(key) {
			return Provider{}, errInvalidProviderProxy
		}
		lowerKey := strings.ToLower(key)
		for existingKey := range headers {
			if strings.ToLower(existingKey) == lowerKey {
				return Provider{}, errInvalidProviderProxy
			}
		}
		value := item.Value
		if value == "" {
			var found bool
			for existingKey, existingValue := range existing {
				if strings.EqualFold(existingKey, key) {
					value, found = existingValue, true
					break
				}
			}
			if !found {
				return Provider{}, errInvalidProviderProxy
			}
		}
		if !validHeaderValue(value) {
			return Provider{}, errInvalidProviderProxy
		}
		headers[key] = value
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

func validProviderMappings(_ Provider, mappings []ProviderMappingInput) bool {
	seen := make(map[int64]struct{}, len(mappings))
	for _, mapping := range mappings {
		if mapping.ModelID <= 0 ||
			(mapping.UpstreamModelCode != "" && !validText(mapping.UpstreamModelCode, 128)) ||
			mapping.Priority < 0 || mapping.Priority > 10000 {
			return false
		}
		if _, duplicate := seen[mapping.ModelID]; duplicate {
			return false
		}
		seen[mapping.ModelID] = struct{}{}
	}
	return true
}

func (s *ProviderService) replaceProviderMappings(ctx context.Context, w ProviderSession, provider Provider, inputs []ProviderMappingInput) ([]ProviderMapping, error) {
	current, err := w.ProviderMappings(ctx, provider.ID)
	if err != nil {
		return nil, err
	}
	currentByModel := make(map[int64]ProviderMapping, len(current))
	for _, mapping := range current {
		currentByModel[mapping.ModelID] = mapping
	}

	now := businessTime(s.now)
	desired := make([]ProviderMapping, 0, len(inputs))
	retained := make(map[int64]struct{}, len(inputs))
	validatedModels := make(map[int64]struct{}, len(inputs))
	for _, input := range inputs {
		if _, validated := validatedModels[input.ModelID]; !validated {
			model, err := w.Model(ctx, input.ModelID)
			if err != nil {
				return nil, err
			}
			if model.Status != "ACTIVE" {
				return nil, appsec.ErrInvalidArgument
			}
			validatedModels[input.ModelID] = struct{}{}
			if _, exists := currentByModel[input.ModelID]; !exists {
				elsewhere, err := embeddingMappedElsewhere(ctx, w, model, provider.ID)
				if err != nil {
					return nil, err
				}
				if elsewhere {
					return nil, ErrEmbeddingModelSingleProvider
				}
			}
		}
		mapping, exists := currentByModel[input.ModelID]
		if !exists {
			id, err := s.next(ctx)
			if err != nil {
				return nil, err
			}
			mapping = ProviderMapping{ID: id, ProviderID: provider.ID, ModelID: input.ModelID, CreatedAt: now}
		}
		mapping.UpstreamModelCode = input.UpstreamModelCode
		if !exists {
			mapping.Priority = defaultProviderMappingPriority
		}
		mapping.UpdatedAt = now
		desired = append(desired, mapping)
		retained[mapping.ID] = struct{}{}
	}

	// 被知识库引用的向量模型不能移除映射或修改上游编码，否则会混入不一致的向量。
	for _, mapping := range current {
		next, keep := desiredByModel(desired, mapping.ModelID)
		if keep && next.UpstreamModelCode == mapping.UpstreamModelCode {
			continue
		}
		if err := ensureMappedModelUnused(ctx, w, mapping.ModelID); err != nil {
			return nil, err
		}
	}

	// 先停用并逻辑删除被移除的映射，避免后续创建映射时触发唯一键冲突。
	for _, mapping := range current {
		if _, keep := retained[mapping.ID]; !keep {
			if err := w.DeleteProviderMapping(ctx, provider.ID, mapping.ID, now); err != nil {
				return nil, err
			}
		}
	}
	for _, mapping := range desired {
		if _, exists := currentByModel[mapping.ModelID]; exists {
			if err := w.UpdateProviderMapping(ctx, mapping); err != nil {
				return nil, err
			}
		} else if err := w.CreateProviderMapping(ctx, mapping); err != nil {
			return nil, err
		}
	}
	sort.Slice(desired, func(i, j int) bool { return desired[i].ID < desired[j].ID })
	return desired, nil
}

func desiredByModel(desired []ProviderMapping, modelID int64) (ProviderMapping, bool) {
	for _, mapping := range desired {
		if mapping.ModelID == modelID {
			return mapping, true
		}
	}
	return ProviderMapping{}, false
}

type mappedModelSession interface {
	ModelLookup
	KnowledgeModelReader
}

// ensureMappedModelUnused 读取映射对应的模型，被知识库引用的向量模型返回 ErrEmbeddingModelInUse。
func ensureMappedModelUnused(ctx context.Context, w mappedModelSession, modelID int64) error {
	model, err := w.Model(ctx, modelID)
	if errors.Is(err, appsec.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return ensureEmbeddingModelUnused(ctx, w, model)
}

func (s *ProviderService) CreateProvider(ctx context.Context, actor admin.Identity, input ProviderInput, meta appsec.RequestMeta) (Provider, error) {
	input.Normalize()
	if !input.Valid() {
		return Provider{}, appsec.ErrInvalidArgument
	}
	for _, header := range input.ProxyHeaders {
		if input.ProxyEnabled && header.Value == "" {
			return Provider{}, appsec.ErrInvalidArgument
		}
	}
	id, err := s.next(ctx)
	if err != nil {
		return Provider{}, err
	}
	now := businessTime(s.now)
	provider, ok := providerFromInput(Provider{ID: id, Code: "provider-" + strconv.FormatInt(id, 10), Type: "CUSTOM", Status: "DISABLED", CreatedAt: now, UpdatedAt: now}, input)
	if !ok || !validProviderMappings(provider, input.Mappings) {
		return Provider{}, appsec.ErrInvalidArgument
	}
	provider, err = s.applyProviderProxy(provider, input)
	if errors.Is(err, errInvalidProviderProxy) {
		return Provider{}, appsec.ErrInvalidArgument
	}
	if err != nil {
		return Provider{}, appsec.ErrUnavailable
	}
	err = s.store.WriteProvider(ctx, actor, func(w ProviderSession) error {
		if err := w.CreateProvider(ctx, provider); err != nil {
			return err
		}
		mappings, err := s.replaceProviderMappings(ctx, w, provider, input.Mappings)
		if err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ProviderCreate, Target: "PROVIDER", ID: id, Name: provider.Name, After: providerSnapshot(provider, mappings)}, meta)
	})
	return s.withProviderCapabilities(provider), err
}

func (s *ProviderService) UpdateProvider(ctx context.Context, actor admin.Identity, id int64, input ProviderInput, meta appsec.RequestMeta) (Provider, error) {
	input.Normalize()
	if id <= 0 || !input.Valid() {
		return Provider{}, appsec.ErrInvalidArgument
	}
	var updated Provider
	err := s.store.WriteProvider(ctx, actor, func(w ProviderSession) error {
		current, err := w.Provider(ctx, id)
		if err != nil {
			return err
		}
		var ok bool
		updated, ok = providerFromInput(current, input)
		if !ok || !validProviderMappings(updated, input.Mappings) {
			return appsec.ErrInvalidArgument
		}
		updated, err = s.applyProviderProxy(updated, input)
		if errors.Is(err, errInvalidProviderProxy) {
			return appsec.ErrInvalidArgument
		}
		if err != nil {
			return appsec.ErrUnavailable
		}
		beforeMappings, err := w.ProviderMappings(ctx, id)
		if err != nil {
			return err
		}
		updated.UpdatedAt = businessTime(s.now)
		if err := w.UpdateProvider(ctx, updated); err != nil {
			return err
		}
		mappings, err := s.replaceProviderMappings(ctx, w, updated, input.Mappings)
		if err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ProviderUpdate, Target: "PROVIDER", ID: id, Name: updated.Name, Before: providerSnapshot(current, beforeMappings), After: providerSnapshot(updated, mappings)}, meta)
	})
	return s.withProviderCapabilities(updated), err
}

type ProviderActivationSelection struct {
	ResourceID             int64
	Protocol               string
	ProviderModelMappingID int64
}

type providerActivationVerification struct {
	providerUpdatedAt time.Time
	resourceID        int64
	resourceVersion   int64
	mappingID         int64
	modelID           int64
	testedModelCode   string
}

// ActivateProvider 使用管理员选定的凭证、协议和模型测试连接，通过后启用服务商。
func (s *ProviderService) ActivateProvider(ctx context.Context, actor admin.Identity, id int64, selection ProviderActivationSelection, meta appsec.RequestMeta) (ConnectionResult, error) {
	if id <= 0 || selection.ResourceID <= 0 || selection.ProviderModelMappingID < 0 ||
		(selection.Protocol != "" && !validProviderProtocol(selection.Protocol)) {
		return ConnectionResult{}, appsec.ErrInvalidArgument
	}
	if s.connectionProbe == nil {
		return ConnectionResult{}, appsec.ErrUnavailable
	}
	var provider Provider
	var resource ResourceRecord
	err := s.store.ReadProvider(ctx, actor, func(r ProviderReadSession) error {
		var err error
		provider, err = r.Provider(ctx, id)
		if err != nil {
			return err
		}
		if provider.Status == "ACTIVE" {
			return ErrConflict
		}
		if err := providerActivationPrerequisites(ctx, r, id); err != nil {
			return err
		}
		resource, err = r.Resource(ctx, selection.ResourceID)
		if err != nil {
			return err
		}
		if resource.ProviderID != id || !resource.IsEnabled || !resource.CredentialConfigured {
			return appsec.ErrInvalidArgument
		}
		now := businessTime(s.now)
		if (resource.EffectiveAt != nil && resource.EffectiveAt.After(now)) ||
			(resource.ExpiresAt != nil && !resource.ExpiresAt.After(now)) {
			return ErrConflict
		}
		if resource.AuthType == AuthTypeAPIKey {
			if selection.Protocol == "" || selection.ProviderModelMappingID <= 0 {
				return appsec.ErrInvalidArgument
			}
		} else if resource.AuthAdapter == AuthAdapterClaudeCode {
			if selection.Protocol != "" || selection.ProviderModelMappingID <= 0 {
				return appsec.ErrInvalidArgument
			}
		} else if selection.Protocol != "" || selection.ProviderModelMappingID != 0 {
			return appsec.ErrInvalidArgument
		}
		return nil
	})
	if err != nil {
		return ConnectionResult{}, err
	}
	result, err := s.connectionProbe.TestResourceSelection(ctx, actor, selection.ResourceID, selection.Protocol, selection.ProviderModelMappingID, meta)
	if err != nil || !result.OK {
		return result, err
	}
	if result.verifiedResourceVersion <= 0 ||
		(usesInferenceProbe(resource.Resource) &&
			(result.ProviderModelMappingID != selection.ProviderModelMappingID || result.TestedModelID <= 0 || result.TestedModelCode == "")) {
		return result, ErrConflict
	}
	verified := &providerActivationVerification{
		providerUpdatedAt: provider.UpdatedAt, resourceID: selection.ResourceID,
		resourceVersion: result.verifiedResourceVersion, mappingID: result.ProviderModelMappingID,
		modelID: result.TestedModelID, testedModelCode: result.TestedModelCode,
	}
	return result, s.setProviderStatusVerified(ctx, actor, id, "ACTIVE", verified, meta)
}

func (s *ProviderService) SetProviderStatus(ctx context.Context, actor admin.Identity, id int64, status string, meta appsec.RequestMeta) error {
	if id <= 0 || !validStatus(status) {
		return appsec.ErrInvalidArgument
	}
	var verified *providerActivationVerification
	if status == "ACTIVE" {
		var provider Provider
		var resourceIDs []int64
		err := s.store.ReadProvider(ctx, actor, func(r ProviderReadSession) error {
			var err error
			provider, err = r.Provider(ctx, id)
			if err != nil || provider.Status == "ACTIVE" {
				return err
			}
			if err := providerActivationPrerequisites(ctx, r, id); err != nil {
				return err
			}
			resourceIDs, err = r.ProviderActivationResourceIDs(ctx, id, businessTime(s.now))
			return err
		})
		if err != nil || provider.Status == "ACTIVE" {
			return err
		}
		if len(resourceIDs) == 0 {
			return ErrProviderConnectionTestFailed
		}
		if s.connectionProbe == nil {
			return appsec.ErrUnavailable
		}
		for _, resourceID := range resourceIDs {
			result, err := s.connectionProbe.TestResource(ctx, actor, resourceID, meta)
			if err != nil {
				return err
			}
			if result.OK && result.verifiedResourceVersion > 0 {
				verified = &providerActivationVerification{
					providerUpdatedAt: provider.UpdatedAt, resourceID: resourceID,
					resourceVersion: result.verifiedResourceVersion, mappingID: result.ProviderModelMappingID,
					modelID: result.TestedModelID, testedModelCode: result.TestedModelCode,
				}
				break
			}
		}
		if verified == nil {
			return ErrProviderConnectionTestFailed
		}
	}
	return s.setProviderStatusVerified(ctx, actor, id, status, verified, meta)
}

func (s *ProviderService) setProviderStatusVerified(ctx context.Context, actor admin.Identity, id int64, status string, verified *providerActivationVerification, meta appsec.RequestMeta) error {
	return s.store.WriteProvider(ctx, actor, func(w ProviderSession) error {
		provider, err := w.Provider(ctx, id)
		if err != nil {
			return err
		}
		if provider.Status == status {
			return nil
		}
		if status == "ACTIVE" {
			if verified == nil || !provider.UpdatedAt.Equal(verified.providerUpdatedAt) {
				return ErrConflict
			}
			if err := providerActivationPrerequisites(ctx, w, id); err != nil {
				return err
			}
			resource, err := w.Resource(ctx, verified.resourceID)
			if errors.Is(err, appsec.ErrNotFound) {
				return ErrConflict
			}
			if err != nil {
				return err
			}
			now := businessTime(s.now)
			if resource.ProviderID != id || !resource.IsEnabled || resource.Version != verified.resourceVersion ||
				(resource.EffectiveAt != nil && resource.EffectiveAt.After(now)) ||
				(resource.ExpiresAt != nil && !resource.ExpiresAt.After(now)) {
				return ErrConflict
			}
			if usesInferenceProbe(resource.Resource) {
				if verified.mappingID <= 0 || verified.modelID <= 0 {
					return ErrConflict
				}
				model, err := w.Model(ctx, verified.modelID)
				if errors.Is(err, appsec.ErrNotFound) {
					return ErrConflict
				}
				if err != nil {
					return err
				}
				if model.Status != "ACTIVE" {
					return ErrConflict
				}
				mappings, err := w.ProviderMappings(ctx, id)
				if err != nil {
					return err
				}
				matched := false
				for _, mapping := range mappings {
					if mapping.ID == verified.mappingID && mapping.ModelID == verified.modelID &&
						(verified.testedModelCode == "" || testedMappingCode(mapping, model) == verified.testedModelCode) {
						matched = true
						break
					}
				}
				if !matched {
					return ErrConflict
				}
			}
		}
		if err := w.SetProviderStatus(ctx, id, status); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ProviderStatusChange, Target: "PROVIDER", ID: id, Name: provider.Name, Before: map[string]string{"status": provider.Status}, After: map[string]string{"status": status}}, meta)
	})
}

// usesInferenceProbe 表示连接测试会调用具体模型，启用时必须复核被验证的模型映射仍然有效。
func usesInferenceProbe(resource Resource) bool {
	return resource.AuthType == AuthTypeAPIKey || resource.AuthAdapter == AuthAdapterClaudeCode
}

func testedMappingCode(mapping ProviderMapping, model Model) string {
	if code := strings.TrimSpace(mapping.UpstreamModelCode); code != "" {
		return code
	}
	return model.Code
}

func providerActivationPrerequisites(ctx context.Context, r ProviderReadSession, id int64) error {
	mappings, err := r.ProviderMappings(ctx, id)
	if err != nil {
		return err
	}
	models, err := readAllModels(ctx, r)
	if err != nil {
		return err
	}
	if activeProviderMappingCount(mappings, models) == 0 {
		return ErrProviderModelMappingRequired
	}
	configured, err := r.ProviderCredentialConfigured(ctx, id)
	if err != nil {
		return err
	}
	if !configured {
		return ErrProviderCredentialRequired
	}
	return nil
}

func (s *ProviderService) DeleteProvider(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) error {
	if id <= 0 {
		return appsec.ErrInvalidArgument
	}
	return s.store.WriteProvider(ctx, actor, func(w ProviderSession) error {
		provider, err := w.Provider(ctx, id)
		if err != nil {
			return err
		}
		mappings, err := w.ProviderMappings(ctx, id)
		if err != nil {
			return err
		}
		for _, mapping := range mappings {
			if err := ensureMappedModelUnused(ctx, w, mapping.ModelID); err != nil {
				return err
			}
		}
		before := providerSnapshot(provider, mappings)
		if err := w.DeleteProvider(ctx, id, businessTime(s.now)); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ProviderDelete, Target: "PROVIDER", ID: id, Name: provider.Name, Before: before, After: map[string]bool{"deleted": true}}, meta)
	})
}
