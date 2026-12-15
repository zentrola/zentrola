package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	gw "github.com/zentrola/zentrola/internal/application/gateway"
	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/catalog"
	domainquota "github.com/zentrola/zentrola/internal/domain/quota"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// internalCaller 是知识库向量化、重排序与视觉转写等内部调用传给候选查询的主体 ID：
// 这些调用走内置 SYSTEM 主体、不属于任何分组，分组服务商授权对它们不生效。
const internalCaller int64 = 0

type GatewayStore struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

type subscriptionRefreshConnectionKey struct{}

func NewGatewayStore(pool *pgxpool.Pool, loggers ...*slog.Logger) *GatewayStore {
	return &GatewayStore{pool: pool, logger: optionalLogger(loggers)}
}

func (s *GatewayStore) gatewayError(ctx context.Context, operation string, err error) error {
	return diagnosePostgresError(ctx, s.logger, "gateway", operation, err, gw.ErrUnavailable)
}

func (s *GatewayStore) gatewayQueries(ctx context.Context) *dbgen.Queries {
	if conn, ok := ctx.Value(subscriptionRefreshConnectionKey{}).(*pgxpool.Conn); ok {
		return dbgen.New(conn)
	}
	return dbgen.New(s.pool)
}
func (s *GatewayStore) Resolve(ctx context.Context, identity appsec.PrincipalIdentity, model string, protocols ...string) (gw.Route, error) {
	routes, err := s.ResolveCandidates(ctx, identity, model, protocols...)
	if err != nil {
		return gw.Route{}, err
	}
	return routes[0], nil
}

func (s *GatewayStore) ResolveCandidates(ctx context.Context, identity appsec.PrincipalIdentity, model string, protocols ...string) ([]gw.Route, error) {
	protocol := gw.AnthropicProtocol
	if len(protocols) > 0 {
		protocol = protocols[0]
	}
	if protocol != gw.AnthropicProtocol && !gw.IsOpenAIProtocol(protocol) {
		return nil, gw.ErrInvalid
	}
	preferredProtocol := gatewayEndpointProtocols(protocol)[0]
	// 缓存未命中时使用一致性快照加载身份、授权与路由，不在网络转发期间占用连接。
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, s.gatewayError(ctx, "begin_resolve_candidates", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	q := dbgen.New(tx)
	active, err := q.GatewayIdentityActive(ctx, dbgen.GatewayIdentityActiveParams{AccessKeyID: identity.AccessKeyID, PrincipalID: identity.ID})
	if err != nil {
		return nil, s.gatewayError(ctx, "check_gateway_identity", err)
	}
	if !active {
		return nil, gw.ErrAuthentication
	}
	m, err := q.GatewayModel(ctx, model)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, gw.ErrModelUnknown
	}
	if err != nil {
		return nil, s.gatewayError(ctx, "get_gateway_model", err)
	}
	if m.Status != "ACTIVE" {
		return nil, gw.ErrModelDisabled
	}
	allowed, err := q.HasGroupModelPermission(ctx, dbgen.HasGroupModelPermissionParams{PrincipalID: identity.ID, ModelID: m.ID})
	if err != nil {
		return nil, s.gatewayError(ctx, "check_group_model_permission", err)
	}
	if !allowed {
		return nil, gw.ErrPermission
	}
	// 授权检查之后再判断类型，避免未授权的 Key 探测模型类型。
	if m.ModelType != gw.RequiredModelType(protocol) {
		return nil, gw.ErrModelType
	}
	quotaConfiguration, err := q.GatewayTokenQuotaConfiguration(ctx, dbgen.GatewayTokenQuotaConfigurationParams{
		PrincipalID: identity.ID, ModelID: m.ID,
	})
	if err != nil {
		return nil, s.gatewayError(ctx, "get_gateway_token_quota", err)
	}
	quotaScopes, groupIDs, err := tokenQuotaScopes(identity.ID, quotaConfiguration.MonthlyTokenLimit, quotaConfiguration.GroupQuotas)
	if err != nil {
		return nil, s.gatewayError(ctx, "decode_gateway_token_quota", err)
	}
	rows, err := q.GatewayCandidates(ctx, dbgen.GatewayCandidatesParams{
		ModelID: m.ID, PrincipalID: identity.ID, PreferredProtocol: preferredProtocol,
	})
	if err != nil {
		return nil, s.gatewayError(ctx, "query_gateway_candidates", err)
	}
	if len(rows) == 0 {
		routeExists, availabilityErr := q.GatewayRouteExists(ctx, dbgen.GatewayRouteExistsParams{ModelID: m.ID, PrincipalID: identity.ID})
		if availabilityErr != nil {
			return nil, s.gatewayError(ctx, "check_gateway_route", availabilityErr)
		}
		if routeExists {
			quotaExhausted, quotaErr := q.GatewayProviderQuotaExhausted(ctx, m.ID)
			if quotaErr != nil {
				return nil, s.gatewayError(ctx, "check_gateway_provider_quota", quotaErr)
			}
			if quotaExhausted != nil && *quotaExhausted {
				return nil, gw.ErrProviderQuota
			}
			return nil, gw.ErrResource
		}
		return nil, gw.ErrRoute
	}
	routes := gatewayRoutes(rows, m, model, protocol, quotaScopes, groupIDs)
	if err := tx.Commit(ctx); err != nil {
		return nil, s.gatewayError(ctx, "commit_resolve_candidates", err)
	}
	if len(routes) == 0 {
		return nil, gw.ErrRoute
	}
	if protocol == gw.OpenAIProtocol {
		routes = preferExistingChatRoutes(routes)
	}
	if protocol == gw.OpenAIEmbeddingsProtocol {
		routes = singleProviderMappingRoutes(routes)
	}
	return routes, nil
}

// singleProviderMappingRoutes 只保留排序最前的服务商映射。向量模型不跨服务商故障转移，
// 避免同一知识库混入不同上游生成的向量；同一映射下的多个凭证仍可依次重试。
func singleProviderMappingRoutes(routes []gw.Route) []gw.Route {
	result := make([]gw.Route, 0, len(routes))
	for _, route := range routes {
		if route.ProviderModelID == routes[0].ProviderModelID {
			result = append(result, route)
		}
	}
	return result
}

// ResolveEmbeddingRoutes 为知识库内部向量化按模型 ID 解析路由，不校验 Access Key 与分组授权，
// 用量记在内置 SYSTEM 主体名下。只保留排序最前的服务商映射，不跨服务商故障转移。
func (s *GatewayStore) ResolveEmbeddingRoutes(ctx context.Context, modelID int64) (gw.EmbeddingTarget, error) {
	if modelID <= 0 {
		return gw.EmbeddingTarget{}, gw.ErrInvalid
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return gw.EmbeddingTarget{}, s.gatewayError(ctx, "begin_resolve_embedding", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	q := dbgen.New(tx)
	systemID, err := q.GatewaySystemPrincipal(ctx)
	if err != nil {
		// 迁移会内置 SYSTEM 主体；缺失说明数据库状态异常，按依赖不可用处理。
		return gw.EmbeddingTarget{}, s.gatewayError(ctx, "get_system_principal", err)
	}
	m, err := q.GatewayEmbeddingModel(ctx, modelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return gw.EmbeddingTarget{}, gw.ErrModelUnknown
	}
	if err != nil {
		return gw.EmbeddingTarget{}, s.gatewayError(ctx, "get_embedding_model", err)
	}
	if m.Status != "ACTIVE" {
		return gw.EmbeddingTarget{}, gw.ErrModelDisabled
	}
	if m.ModelType != catalog.ModelTypeEmbedding || m.EmbeddingDimensions == nil {
		return gw.EmbeddingTarget{}, gw.ErrModelType
	}
	rows, err := q.GatewayCandidates(ctx, dbgen.GatewayCandidatesParams{ModelID: m.ID, PrincipalID: internalCaller, PreferredProtocol: gw.OpenAIEndpoint})
	if err != nil {
		return gw.EmbeddingTarget{}, s.gatewayError(ctx, "query_embedding_candidates", err)
	}
	if len(rows) == 0 {
		routeExists, availabilityErr := q.GatewayRouteExists(ctx, dbgen.GatewayRouteExistsParams{ModelID: m.ID, PrincipalID: internalCaller})
		if availabilityErr != nil {
			return gw.EmbeddingTarget{}, s.gatewayError(ctx, "check_embedding_route", availabilityErr)
		}
		if routeExists {
			return gw.EmbeddingTarget{}, gw.ErrResource
		}
		return gw.EmbeddingTarget{}, gw.ErrRoute
	}
	model := dbgen.GatewayModelRow{ID: m.ID, ModelCode: m.ModelCode, DisplayName: m.DisplayName, Status: m.Status, ModelType: m.ModelType}
	routes := gatewayRoutes(rows, model, m.ModelCode, gw.OpenAIEmbeddingsProtocol, nil, nil)
	if err := tx.Commit(ctx); err != nil {
		return gw.EmbeddingTarget{}, s.gatewayError(ctx, "commit_resolve_embedding", err)
	}
	if len(routes) == 0 {
		return gw.EmbeddingTarget{}, gw.ErrRoute
	}
	return gw.EmbeddingTarget{
		SystemPrincipalID: systemID, ModelCode: m.ModelCode,
		EmbeddingDimensions: int(*m.EmbeddingDimensions), SupportsCustomDimensions: m.SupportsCustomDimensions,
		Routes: singleProviderMappingRoutes(routes),
	}, nil
}

// ResolveRerankRoutes 解析后台检索用的重排序路由，允许不同服务商故障转移。
func (s *GatewayStore) ResolveRerankRoutes(ctx context.Context, modelID int64) (gw.RerankTarget, error) {
	if modelID <= 0 {
		return gw.RerankTarget{}, gw.ErrInvalid
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return gw.RerankTarget{}, s.gatewayError(ctx, "begin_resolve_rerank", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	q := dbgen.New(tx)
	systemID, err := q.GatewaySystemPrincipal(ctx)
	if err != nil {
		return gw.RerankTarget{}, s.gatewayError(ctx, "get_system_principal", err)
	}
	m, err := q.GatewayRerankModel(ctx, modelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return gw.RerankTarget{}, gw.ErrModelUnknown
	}
	if err != nil {
		return gw.RerankTarget{}, s.gatewayError(ctx, "get_rerank_model", err)
	}
	if m.Status != "ACTIVE" {
		return gw.RerankTarget{}, gw.ErrModelDisabled
	}
	if m.ModelType != catalog.ModelTypeRerank {
		return gw.RerankTarget{}, gw.ErrModelType
	}
	rows, err := q.GatewayCandidates(ctx, dbgen.GatewayCandidatesParams{ModelID: m.ID, PrincipalID: internalCaller, PreferredProtocol: gw.OpenAIEndpoint})
	if err != nil {
		return gw.RerankTarget{}, s.gatewayError(ctx, "query_rerank_candidates", err)
	}
	model := dbgen.GatewayModelRow(m)
	routes := gatewayRoutes(rows, model, m.ModelCode, gw.OpenAIRerankProtocol, nil, nil)
	if err := tx.Commit(ctx); err != nil {
		return gw.RerankTarget{}, s.gatewayError(ctx, "commit_resolve_rerank", err)
	}
	if len(routes) == 0 {
		return gw.RerankTarget{}, gw.ErrRoute
	}
	return gw.RerankTarget{SystemPrincipalID: systemID, ModelCode: m.ModelCode, Routes: routes}, nil
}

// ResolveVisionRoutes 解析知识库转写 PDF 页面用的看图路由：模型必须是支持图片输入的对话模型。
// 按 OpenAI Chat 协议筛选候选，Anthropic 端点和 Codex 订阅由协议兼容层转换；允许不同服务商故障转移。
func (s *GatewayStore) ResolveVisionRoutes(ctx context.Context, modelID int64) (gw.VisionTarget, error) {
	if modelID <= 0 {
		return gw.VisionTarget{}, gw.ErrInvalid
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return gw.VisionTarget{}, s.gatewayError(ctx, "begin_resolve_vision", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	q := dbgen.New(tx)
	systemID, err := q.GatewaySystemPrincipal(ctx)
	if err != nil {
		return gw.VisionTarget{}, s.gatewayError(ctx, "get_system_principal", err)
	}
	m, err := q.GatewayVisionModel(ctx, modelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return gw.VisionTarget{}, gw.ErrModelUnknown
	}
	if err != nil {
		return gw.VisionTarget{}, s.gatewayError(ctx, "get_vision_model", err)
	}
	if m.Status != "ACTIVE" {
		return gw.VisionTarget{}, gw.ErrModelDisabled
	}
	if m.ModelType != catalog.ModelTypeChat || !m.SupportsImage {
		return gw.VisionTarget{}, gw.ErrModelType
	}
	rows, err := q.GatewayCandidates(ctx, dbgen.GatewayCandidatesParams{ModelID: m.ID, PrincipalID: internalCaller, PreferredProtocol: gw.OpenAIEndpoint})
	if err != nil {
		return gw.VisionTarget{}, s.gatewayError(ctx, "query_vision_candidates", err)
	}
	model := dbgen.GatewayModelRow{ID: m.ID, ModelCode: m.ModelCode, DisplayName: m.DisplayName, Status: m.Status, ModelType: m.ModelType}
	routes := preferExistingChatRoutes(gatewayRoutes(rows, model, m.ModelCode, gw.OpenAIProtocol, nil, nil))
	if err := tx.Commit(ctx); err != nil {
		return gw.VisionTarget{}, s.gatewayError(ctx, "commit_resolve_vision", err)
	}
	if len(routes) == 0 {
		return gw.VisionTarget{}, gw.ErrRoute
	}
	return gw.VisionTarget{SystemPrincipalID: systemID, ModelCode: m.ModelCode, Routes: routes}, nil
}

// gatewayRoutes 把候选行转换为路由：按协议过滤端点与订阅凭证，每个映射与凭证组合只保留排序靠前的首选协议。
func gatewayRoutes(rows []dbgen.GatewayCandidatesRow, m dbgen.GatewayModelRow, model, protocol string, quotaScopes []domainquota.Scope, groupIDs []int64) []gw.Route {
	// 一个服务商可以同时配置两类 Endpoint；每个映射只保留排序靠前的首选协议。
	type candidateKey struct{ providerModelID, resourceID int64 }
	seen := make(map[candidateKey]struct{}, len(rows))
	routes := make([]gw.Route, 0, len(rows))
	for _, row := range rows {
		if (protocol == gw.OpenAIImagesProtocol || protocol == gw.OpenAIEmbeddingsProtocol || protocol == gw.OpenAIRerankProtocol) && row.ProtocolType != gw.OpenAIEndpoint {
			continue
		}
		if row.AuthType == mgmt.AuthTypeSubscription && !subscriptionSupportsProtocol(row.AuthAdapter, protocol) {
			continue
		}
		key := candidateKey{providerModelID: row.ProviderModelID, resourceID: row.ResourceID}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		upstreamModel := row.UpstreamModelCode
		if upstreamModel == "" {
			upstreamModel = model
		}
		route := gw.Route{
			ModelID: m.ID, ProviderID: row.ProviderID, ProviderModelID: row.ProviderModelID, ResourceID: row.ResourceID,
			ModelCode: m.ModelCode, ModelName: m.DisplayName, ProviderName: row.ProviderName,
			UpstreamModel: upstreamModel, BaseURL: row.BaseUrl, EndpointProtocol: row.ProtocolType, NetworkScope: row.NetworkScope,
			AuthType: row.AuthType, AuthAdapter: row.AuthAdapter, ResourcePriority: row.ResourcePriority,
			QuotaStatus: row.QuotaStatus, ExpiresAt: timePointer(row.ExpiresAt),
			CredentialRefreshedAt: timePointer(row.CredentialRefreshedAt), CredentialExpiresAt: timePointer(row.CredentialExpiresAt),
			Credential:    catalog.SealedCredential{Ciphertext: row.CredentialCiphertext, Nonce: row.CredentialNonce, KeyVersion: row.KeyVersion},
			ProxyEnabled:  row.ProxyEnabled,
			QuotaScopes:   append([]domainquota.Scope(nil), quotaScopes...),
			QuotaGroupIDs: append([]int64(nil), groupIDs...),
		}
		if row.SubscriptionType != nil {
			route.SubscriptionType = *row.SubscriptionType
		}
		if row.ProxyUrlKeyVersion != nil {
			route.ProxyURL = catalog.SealedCredential{Ciphertext: row.ProxyUrlCiphertext, Nonce: row.ProxyUrlNonce, KeyVersion: *row.ProxyUrlKeyVersion}
		}
		if row.ProxyHeadersKeyVersion != nil {
			route.ProxyHeaders = catalog.SealedCredential{Ciphertext: row.ProxyHeadersCiphertext, Nonce: row.ProxyHeadersNonce, KeyVersion: *row.ProxyHeadersKeyVersion}
		}
		routes = append(routes, route)
	}
	return routes
}

// Existing Chat routes retain their order. A Codex subscription is a
// conversion fallback, so enabling it cannot silently move established Chat
// traffic from an API key or another provider to a personal subscription.
func preferExistingChatRoutes(routes []gw.Route) []gw.Route {
	existing := make([]gw.Route, 0, len(routes))
	converted := make([]gw.Route, 0)
	for _, route := range routes {
		if route.AuthType == mgmt.AuthTypeSubscription && route.AuthAdapter == mgmt.AuthAdapterOpenAICodex {
			converted = append(converted, route)
		} else {
			existing = append(existing, route)
		}
	}
	return append(existing, converted...)
}

func gatewayEndpointProtocols(protocol string) []string {
	if protocol == gw.AnthropicProtocol {
		return []string{gw.AnthropicEndpoint, gw.OpenAIEndpoint}
	}
	if protocol == gw.OpenAIImagesProtocol || protocol == gw.OpenAIEmbeddingsProtocol {
		return []string{gw.OpenAIEndpoint}
	}
	return []string{gw.OpenAIEndpoint, gw.AnthropicEndpoint}
}

func subscriptionSupportsProtocol(adapter, protocol string) bool {
	switch adapter {
	case mgmt.AuthAdapterOpenAICodex:
		return protocol == gw.OpenAIResponsesProtocol || protocol == gw.OpenAIProtocol
	case mgmt.AuthAdapterClaudeCode:
		return protocol == gw.AnthropicProtocol
	default:
		return false
	}
}

func (s *GatewayStore) BlockResource(ctx context.Context, identity appsec.PrincipalIdentity, resourceID int64, block gw.ResourceBlock) error {
	if identity.ID <= 0 || resourceID <= 0 || block.Reason == "" || block.ErrorCode == "" {
		return gw.ErrInvalid
	}
	return s.blockResource(ctx, resourceID, block)
}

func (s *GatewayStore) BlockResourceSystem(ctx context.Context, resourceID int64, block gw.ResourceBlock) error {
	if resourceID <= 0 || block.Reason == "" || block.ErrorCode == "" {
		return gw.ErrInvalid
	}
	return s.blockResource(ctx, resourceID, block)
}

func (s *GatewayStore) blockResource(ctx context.Context, resourceID int64, block gw.ResourceBlock) error {
	now := time.Now().UTC().Truncate(time.Microsecond)
	status := block.HTTPStatus
	var httpStatus *int32
	if status > 0 {
		httpStatus = &status
	}
	reason, code := block.Reason, block.ErrorCode
	_, err := dbgen.New(s.pool).BlockGatewayResource(ctx, dbgen.BlockGatewayResourceParams{
		ResourceID:    resourceID,
		BlockedReason: &reason, BlockedAt: pgtype.Timestamptz{Time: now, Valid: true},
		HttpStatus: httpStatus, ErrorCode: &code,
	})
	if err != nil {
		return s.gatewayError(ctx, "block_gateway_resource", err)
	}
	return nil
}

func (s *GatewayStore) UpdateResourceCredential(ctx context.Context, route gw.Route, sealed catalog.SealedCredential) error {
	if route.ResourceID <= 0 || route.ProviderID <= 0 || sealed.KeyVersion <= 0 || route.Credential.KeyVersion <= 0 || len(route.Credential.Ciphertext) == 0 || len(route.Credential.Nonce) == 0 {
		return gw.ErrInvalid
	}
	updated, err := s.gatewayQueries(ctx).UpdateGatewayResourceCredential(ctx, dbgen.UpdateGatewayResourceCredentialParams{
		ResourceID: route.ResourceID, ProviderID: route.ProviderID,
		CredentialCiphertext: sealed.Ciphertext, CredentialNonce: sealed.Nonce, KeyVersion: sealed.KeyVersion,
		ExpectedCredentialCiphertext: route.Credential.Ciphertext, ExpectedCredentialNonce: route.Credential.Nonce, ExpectedKeyVersion: route.Credential.KeyVersion,
		CredentialRefreshedAt: nullableTime(route.CredentialRefreshedAt), CredentialExpiresAt: nullableTime(route.CredentialExpiresAt),
		UpdatedAt: pgtype.Timestamptz{Time: time.Now().UTC().Truncate(time.Microsecond), Valid: true},
	})
	if err != nil || updated != 1 {
		if err == nil {
			err = errors.New("credential update affected an unexpected number of rows")
		}
		return s.gatewayError(ctx, "update_resource_credential", err)
	}
	return nil
}

func (s *GatewayStore) UpdateResourceCredentialRefreshMetadata(ctx context.Context, route gw.Route) error {
	if route.ResourceID <= 0 || route.ProviderID <= 0 || route.CredentialExpiresAt == nil || route.Credential.KeyVersion <= 0 || len(route.Credential.Ciphertext) == 0 || len(route.Credential.Nonce) == 0 {
		return gw.ErrInvalid
	}
	updated, err := s.gatewayQueries(ctx).UpdateGatewayResourceCredentialRefreshMetadata(ctx, dbgen.UpdateGatewayResourceCredentialRefreshMetadataParams{
		ResourceID: route.ResourceID, ProviderID: route.ProviderID,
		ExpectedCredentialCiphertext: route.Credential.Ciphertext, ExpectedCredentialNonce: route.Credential.Nonce, ExpectedKeyVersion: route.Credential.KeyVersion,
		CredentialRefreshedAt: nullableTime(route.CredentialRefreshedAt), CredentialExpiresAt: nullableTime(route.CredentialExpiresAt),
		UpdatedAt: pgtype.Timestamptz{Time: time.Now().UTC().Truncate(time.Microsecond), Valid: true},
	})
	if err != nil || updated != 1 {
		if err == nil {
			err = errors.New("credential metadata update affected an unexpected number of rows")
		}
		return s.gatewayError(ctx, "update_resource_credential_metadata", err)
	}
	return nil
}

// RecordResourceQuotas 保存网关从订阅响应中观测到的额度；资源已删除、认证方式变化或
// 已有更新的观测时静默忽略。
func (s *GatewayStore) RecordResourceQuotas(ctx context.Context, route gw.Route, status string, resetsAt *time.Time, checkedAt time.Time, quotas []mgmt.ResourceQuota) error {
	if route.ResourceID <= 0 || route.ProviderID <= 0 || route.AuthAdapter == "" || status == "" {
		return gw.ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return s.gatewayError(ctx, "begin_record_resource_quotas", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := dbgen.New(tx)
	updated, err := q.UpdateGatewayResourceQuota(ctx, dbgen.UpdateGatewayResourceQuotaParams{
		ResourceID: route.ResourceID, ProviderID: route.ProviderID, AuthAdapter: route.AuthAdapter,
		QuotaStatus: status, QuotaCheckedAt: pgTime(checkedAt), QuotaResetsAt: nullableTime(resetsAt),
	})
	if err != nil {
		return s.gatewayError(ctx, "update_resource_quota", err)
	}
	if updated != 1 {
		return nil
	}
	if err := replaceResourceQuotas(ctx, q, route.ResourceID, quotas); err != nil {
		return s.gatewayError(ctx, "replace_resource_quotas", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return s.gatewayError(ctx, "commit_record_resource_quotas", err)
	}
	return nil
}

func (s *GatewayStore) LoadResourceCredential(ctx context.Context, route gw.Route) (catalog.SealedCredential, error) {
	if route.ResourceID <= 0 || route.ProviderID <= 0 {
		return catalog.SealedCredential{}, gw.ErrInvalid
	}
	row, err := s.gatewayQueries(ctx).GatewayResourceCredential(ctx, dbgen.GatewayResourceCredentialParams{
		ResourceID: route.ResourceID,
		ProviderID: route.ProviderID,
	})
	if err != nil {
		return catalog.SealedCredential{}, s.gatewayError(ctx, "load_resource_credential", err)
	}
	return catalog.SealedCredential{
		Ciphertext: row.CredentialCiphertext,
		Nonce:      row.CredentialNonce,
		KeyVersion: row.KeyVersion,
	}, nil
}

func (s *GatewayStore) LockSubscriptionRefresh(ctx context.Context, resourceID int64) (context.Context, func(), error) {
	if resourceID <= 0 {
		return ctx, nil, gw.ErrInvalid
	}
	conn, release, err := acquireSubscriptionRefreshLock(ctx, s.pool, resourceID, s.gatewayError)
	if err != nil {
		return ctx, nil, err
	}
	return context.WithValue(ctx, subscriptionRefreshConnectionKey{}, conn), release, nil
}

func (s *GatewayStore) ListSubscriptionCredentials(ctx context.Context, after int64, limit int32, refreshBefore time.Time) ([]gw.SubscriptionCredential, error) {
	if after < 0 || limit <= 0 {
		return nil, gw.ErrInvalid
	}
	rows, err := dbgen.New(s.pool).ListGatewaySubscriptionCredentials(ctx, dbgen.ListGatewaySubscriptionCredentialsParams{
		AfterID: after, PageLimit: limit, RefreshBefore: pgTime(refreshBefore),
	})
	if err != nil {
		return nil, s.gatewayError(ctx, "list_subscription_credentials", err)
	}
	result := make([]gw.SubscriptionCredential, 0, len(rows))
	for _, row := range rows {
		result = append(result, gw.SubscriptionCredential{
			ProviderID: row.ProviderID, ResourceID: row.ResourceID, AuthAdapter: row.AuthAdapter,
			CredentialRefreshedAt: timePointer(row.CredentialRefreshedAt), CredentialExpiresAt: timePointer(row.CredentialExpiresAt),
			Credential: catalog.SealedCredential{
				Ciphertext: row.CredentialCiphertext, Nonce: row.CredentialNonce, KeyVersion: row.KeyVersion,
			},
			ProxyEnabled: row.ProxyEnabled,
		})
		if row.ProxyUrlKeyVersion != nil {
			result[len(result)-1].ProxyURL = catalog.SealedCredential{
				Ciphertext: row.ProxyUrlCiphertext, Nonce: row.ProxyUrlNonce, KeyVersion: *row.ProxyUrlKeyVersion,
			}
		}
		if row.ProxyHeadersKeyVersion != nil {
			result[len(result)-1].ProxyHeaders = catalog.SealedCredential{
				Ciphertext: row.ProxyHeadersCiphertext, Nonce: row.ProxyHeadersNonce, KeyVersion: *row.ProxyHeadersKeyVersion,
			}
		}
	}
	return result, nil
}

func (s *GatewayStore) Models(ctx context.Context, identity appsec.PrincipalIdentity) ([]gw.Model, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, s.gatewayError(ctx, "begin_list_models", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	q := dbgen.New(tx)
	active, err := q.GatewayIdentityActive(ctx, dbgen.GatewayIdentityActiveParams{AccessKeyID: identity.AccessKeyID, PrincipalID: identity.ID})
	if err != nil {
		return nil, s.gatewayError(ctx, "check_models_identity", err)
	}
	if !active {
		return nil, gw.ErrAuthentication
	}
	rows, err := q.OpenAIModels(ctx, identity.ID)
	if err != nil {
		return nil, s.gatewayError(ctx, "query_openai_models", err)
	}
	result := make([]gw.Model, 0, len(rows))
	for _, r := range rows {
		result = append(result, gw.Model{ID: r.ModelCode, Object: "model", Created: r.CreatedAt.Time.Unix(), OwnedBy: r.ProviderCode})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, s.gatewayError(ctx, "commit_list_models", err)
	}
	return result, nil
}

func (s *GatewayStore) AnthropicModels(ctx context.Context, identity appsec.PrincipalIdentity) ([]gw.DiscoverableModel, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, s.gatewayError(ctx, "begin_list_anthropic_models", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	q := dbgen.New(tx)
	active, err := q.GatewayIdentityActive(ctx, dbgen.GatewayIdentityActiveParams{AccessKeyID: identity.AccessKeyID, PrincipalID: identity.ID})
	if err != nil {
		return nil, s.gatewayError(ctx, "check_anthropic_models_identity", err)
	}
	if !active {
		return nil, gw.ErrAuthentication
	}
	rows, err := q.AnthropicModels(ctx, identity.ID)
	if err != nil {
		return nil, s.gatewayError(ctx, "query_anthropic_models", err)
	}
	result := make([]gw.DiscoverableModel, 0, len(rows))
	for _, row := range rows {
		result = append(result, gw.DiscoverableModel{
			Code: row.ModelCode, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt.Time.UTC(),
		})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, s.gatewayError(ctx, "commit_list_anthropic_models", err)
	}
	return result, nil
}

// 知识库的向量化与重排序经网关服务按类型断言取用这些能力，在编译期确认已实现。
var (
	_ gw.EmbeddingStore = (*GatewayStore)(nil)
	_ gw.RerankStore    = (*GatewayStore)(nil)
)
