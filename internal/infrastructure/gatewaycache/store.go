package gatewaycache

import (
	"context"
	"log/slog"
	"time"

	"golang.org/x/sync/singleflight"

	gw "github.com/zentrola/zentrola/internal/application/gateway"
	"github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/catalog"
)

type StoreCache interface {
	IdentityKey([]byte) string
	RouteKey(appsec.PrincipalIdentity, string, string) string
	ModelsKey(appsec.PrincipalIdentity) string
	GetIdentity(context.Context, string) (appsec.PrincipalIdentity, string, bool)
	SetIdentity(context.Context, string, string, appsec.PrincipalIdentity) bool
	GetRoutes(context.Context, string) ([]gw.Route, string, bool)
	SetRoutes(context.Context, string, string, []gw.Route) bool
	GetModels(context.Context, string) ([]gw.Model, string, bool)
	SetModels(context.Context, string, string, []gw.Model) bool
	Clear(context.Context, string) bool
}

const coalescedLoadTimeout = 10 * time.Second

func coalescedLoad(ctx context.Context, group *singleflight.Group, key string, load func(context.Context) (any, error)) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := group.DoChan(key, func() (any, error) {
		// 共享加载不绑定首个请求的取消信号，否则一个客户端断开会使同批请求全部失败。
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), coalescedLoadTimeout)
		defer cancel()
		return load(loadCtx)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case completed := <-result:
		return completed.Val, completed.Err
	}
}

// KeyStore 为 Access Key 查询增加缓存，并在创建或撤销成功后失效 Gateway 缓存。
type KeyStore struct {
	next   appsec.KeyStore
	cache  StoreCache
	logger *slog.Logger
	loads  singleflight.Group
}

func NewKeyStore(next appsec.KeyStore, cache StoreCache, loggers ...*slog.Logger) *KeyStore {
	return &KeyStore{next: next, cache: cache, logger: selectLogger(loggers)}
}

func (s *KeyStore) Create(ctx context.Context, actor admin.Identity, key appsec.KeyRecord, meta appsec.RequestMeta) error {
	if err := s.next.Create(ctx, actor, key, meta); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "gateway data updated; invalidating cache",
		"change_type", "access_key_created", "access_key_id", key.ID, "principal_id", key.PrincipalID)
	s.cache.Clear(ctx, "access_key_created")
	return nil
}

func (s *KeyStore) Revoke(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) error {
	if err := s.next.Revoke(ctx, actor, id, meta); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "gateway data updated; invalidating cache",
		"change_type", "access_key_revoked", "access_key_id", id)
	s.cache.Clear(ctx, "access_key_revoked")
	return nil
}

func (s *KeyStore) SetManagementPermission(ctx context.Context, actor admin.Identity, id int64, allowed bool, meta appsec.RequestMeta) (bool, error) {
	changed, err := s.next.SetManagementPermission(ctx, actor, id, allowed, meta)
	if err != nil || !changed {
		return changed, err
	}
	s.cache.Clear(ctx, "access_key_management_updated")
	return true, nil
}

func (s *KeyStore) Authenticate(ctx context.Context, hash []byte, now time.Time) (appsec.PrincipalIdentity, error) {
	key := s.cache.IdentityKey(hash)
	identity, generation, ok := s.cache.GetIdentity(ctx, key)
	if ok {
		s.logger.InfoContext(ctx, "gateway identity obtained from cache",
			"cache_type", "identity", "cache_result", "hit",
			"principal_id", identity.ID, "access_key_id", identity.AccessKeyID)
		return identity, nil
	}
	s.logger.InfoContext(ctx, "gateway identity cache missed; loading from database",
		"cache_type", "identity", "cache_result", "miss")
	load := func(loadCtx context.Context) (any, error) {
		// 等待同 Key 的并发加载期间，首个请求可能已经填充缓存。
		cached, generation, hit := s.cache.GetIdentity(loadCtx, key)
		if hit {
			s.logger.InfoContext(loadCtx, "gateway identity obtained from cache after concurrent load",
				"cache_type", "identity", "cache_result", "hit",
				"principal_id", cached.ID, "access_key_id", cached.AccessKeyID)
			return cached, nil
		}
		value, loadErr := s.next.Authenticate(loadCtx, hash, now)
		if loadErr != nil {
			return appsec.PrincipalIdentity{}, loadErr
		}
		if s.cache.SetIdentity(loadCtx, key, generation, value) {
			s.logger.InfoContext(loadCtx, "gateway identity cached after database load",
				"cache_type", "identity", "cache_result", "populated",
				"principal_id", value.ID, "access_key_id", value.AccessKeyID)
		} else {
			s.logger.InfoContext(loadCtx, "gateway identity cache population skipped",
				"cache_type", "identity", "cache_result", "skipped",
				"principal_id", value.ID, "access_key_id", value.AccessKeyID)
		}
		return value, nil
	}
	if generation == "" {
		loaded, err := load(ctx)
		if err != nil {
			return appsec.PrincipalIdentity{}, err
		}
		return loaded.(appsec.PrincipalIdentity), nil
	}
	loaded, err := coalescedLoad(ctx, &s.loads, key+":"+generation, load)
	if err != nil {
		return appsec.PrincipalIdentity{}, err
	}
	return loaded.(appsec.PrincipalIdentity), nil
}

// ManagementStore 在管理写事务成功提交后统一清空 Gateway 缓存。
type ManagementStore struct {
	next   management.Store
	cache  StoreCache
	logger *slog.Logger
}

func NewManagementStore(next management.Store, cache StoreCache, loggers ...*slog.Logger) *ManagementStore {
	return &ManagementStore{next: next, cache: cache, logger: selectLogger(loggers)}
}

func (s *ManagementStore) Read(ctx context.Context, actor admin.Identity, fn func(management.Reader) error) error {
	return s.next.Read(ctx, actor, fn)
}

func (s *ManagementStore) Write(ctx context.Context, actor admin.Identity, fn func(management.Writer) error) error {
	if err := s.next.Write(ctx, actor, fn); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "gateway configuration updated; invalidating cache",
		"change_type", "management_write", "operator_id", actor.ID)
	s.cache.Clear(ctx, "management_write")
	return nil
}

func (s *ManagementStore) ReadApplication(ctx context.Context, actor admin.Identity, fn func(management.ApplicationReader) error) error {
	next, ok := s.next.(management.ApplicationStore)
	if !ok {
		return appsec.ErrUnavailable
	}
	return next.ReadApplication(ctx, actor, fn)
}

func (s *ManagementStore) WriteApplication(ctx context.Context, actor admin.Identity, fn func(management.ApplicationSession) error) error {
	next, ok := s.next.(management.ApplicationStore)
	if !ok {
		return appsec.ErrUnavailable
	}
	if err := next.WriteApplication(ctx, actor, fn); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "application configuration updated; invalidating gateway cache",
		"change_type", "application_write", "operator_id", actor.ID)
	s.cache.Clear(ctx, "application_write")
	return nil
}

// GatewayStore 缓存鉴权后的候选路由与模型列表；运行时状态变化后立即失效。
type GatewayStore struct {
	next       gw.Store
	cache      StoreCache
	logger     *slog.Logger
	routeLoads singleflight.Group
	modelLoads singleflight.Group
}

// 网关按类型断言使用这些可选能力，缓存层漏实现时会静默返回不可用，这里在编译期确认都已转发。
var (
	_ gw.EmbeddingStore      = (*GatewayStore)(nil)
	_ gw.RerankStore         = (*GatewayStore)(nil)
	_ gw.VisionStore         = (*GatewayStore)(nil)
	_ gw.KnowledgeQuotaStore = (*GatewayStore)(nil)
)

func NewGatewayStore(next gw.Store, cache StoreCache, loggers ...*slog.Logger) *GatewayStore {
	return &GatewayStore{next: next, cache: cache, logger: selectLogger(loggers)}
}

func (s *GatewayStore) Resolve(ctx context.Context, identity appsec.PrincipalIdentity, model string, protocols ...string) (gw.Route, error) {
	routes, err := s.ResolveCandidates(ctx, identity, model, protocols...)
	if err != nil {
		return gw.Route{}, err
	}
	if len(routes) == 0 {
		return gw.Route{}, gw.ErrRoute
	}
	return routes[0], nil
}

func (s *GatewayStore) ResolveCandidates(ctx context.Context, identity appsec.PrincipalIdentity, model string, protocols ...string) ([]gw.Route, error) {
	protocol := gw.AnthropicProtocol
	if len(protocols) > 0 {
		protocol = protocols[0]
	}
	key := s.cache.RouteKey(identity, model, protocol)
	routes, generation, ok := s.cache.GetRoutes(ctx, key)
	if ok {
		s.logger.InfoContext(ctx, "gateway routes obtained from cache",
			"cache_type", "routes", "cache_result", "hit",
			"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
			"model", model, "protocol", protocol, "candidate_count", len(routes))
		return routes, nil
	}
	s.logger.InfoContext(ctx, "gateway route cache missed; loading from database",
		"cache_type", "routes", "cache_result", "miss",
		"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
		"model", model, "protocol", protocol)
	load := func(loadCtx context.Context) (any, error) {
		cached, generation, hit := s.cache.GetRoutes(loadCtx, key)
		if hit {
			s.logger.InfoContext(loadCtx, "gateway routes obtained from cache after concurrent load",
				"cache_type", "routes", "cache_result", "hit",
				"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
				"model", model, "protocol", protocol, "candidate_count", len(cached))
			return cached, nil
		}
		next, candidateStore := s.next.(gw.CandidateStore)
		if !candidateStore {
			route, loadErr := s.next.Resolve(loadCtx, identity, model, protocol)
			if loadErr != nil {
				return nil, loadErr
			}
			value := []gw.Route{route}
			s.logRoutePopulation(loadCtx, key, generation, value, identity, model, protocol)
			return value, nil
		}
		value, loadErr := next.ResolveCandidates(loadCtx, identity, model, protocol)
		if loadErr != nil {
			return nil, loadErr
		}
		s.logRoutePopulation(loadCtx, key, generation, value, identity, model, protocol)
		return value, nil
	}
	if generation == "" {
		loaded, err := load(ctx)
		if err != nil {
			return nil, err
		}
		return loaded.([]gw.Route), nil
	}
	loaded, err := coalescedLoad(ctx, &s.routeLoads, key+":"+generation, load)
	if err != nil {
		return nil, err
	}
	return loaded.([]gw.Route), nil
}

func (s *GatewayStore) Models(ctx context.Context, identity appsec.PrincipalIdentity) ([]gw.Model, error) {
	key := s.cache.ModelsKey(identity)
	models, generation, ok := s.cache.GetModels(ctx, key)
	if ok {
		s.logger.InfoContext(ctx, "gateway model list obtained from cache",
			"cache_type", "models", "cache_result", "hit",
			"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
			"model_count", len(models))
		return models, nil
	}
	s.logger.InfoContext(ctx, "gateway model list cache missed; loading from database",
		"cache_type", "models", "cache_result", "miss",
		"principal_id", identity.ID, "access_key_id", identity.AccessKeyID)
	load := func(loadCtx context.Context) (any, error) {
		cached, generation, hit := s.cache.GetModels(loadCtx, key)
		if hit {
			s.logger.InfoContext(loadCtx, "gateway model list obtained from cache after concurrent load",
				"cache_type", "models", "cache_result", "hit",
				"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
				"model_count", len(cached))
			return cached, nil
		}
		next, modelStore := s.next.(gw.ModelStore)
		if !modelStore {
			return nil, gw.ErrUnavailable
		}
		value, loadErr := next.Models(loadCtx, identity)
		if loadErr != nil {
			return nil, loadErr
		}
		if s.cache.SetModels(loadCtx, key, generation, value) {
			s.logger.InfoContext(loadCtx, "gateway model list cached after database load",
				"cache_type", "models", "cache_result", "populated",
				"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
				"model_count", len(value))
		} else {
			s.logger.InfoContext(loadCtx, "gateway model list cache population skipped",
				"cache_type", "models", "cache_result", "skipped",
				"principal_id", identity.ID, "access_key_id", identity.AccessKeyID)
		}
		return value, nil
	}
	if generation == "" {
		loaded, err := load(ctx)
		if err != nil {
			return nil, err
		}
		return loaded.([]gw.Model), nil
	}
	loaded, err := coalescedLoad(ctx, &s.modelLoads, key+":"+generation, load)
	if err != nil {
		return nil, err
	}
	return loaded.([]gw.Model), nil
}

func (s *GatewayStore) AnthropicModels(ctx context.Context, identity appsec.PrincipalIdentity) ([]gw.DiscoverableModel, error) {
	next, ok := s.next.(gw.AnthropicModelStore)
	if !ok {
		return nil, gw.ErrUnavailable
	}
	return next.AnthropicModels(ctx, identity)
}

// ResolveEmbeddingRoutes 直接读取数据库：知识库后台调用频率低，且需要最新的模型与路由状态，不走网关缓存。
func (s *GatewayStore) ResolveEmbeddingRoutes(ctx context.Context, modelID int64) (gw.EmbeddingTarget, error) {
	next, ok := s.next.(gw.EmbeddingStore)
	if !ok {
		return gw.EmbeddingTarget{}, gw.ErrUnavailable
	}
	return next.ResolveEmbeddingRoutes(ctx, modelID)
}

// ResolveRerankRoutes 与向量化相同，直接读取数据库，不走网关缓存。
func (s *GatewayStore) ResolveRerankRoutes(ctx context.Context, modelID int64) (gw.RerankTarget, error) {
	next, ok := s.next.(gw.RerankStore)
	if !ok {
		return gw.RerankTarget{}, gw.ErrUnavailable
	}
	return next.ResolveRerankRoutes(ctx, modelID)
}

// ResolveVisionRoutes 与向量化相同，直接读取数据库，不走网关缓存。
func (s *GatewayStore) ResolveVisionRoutes(ctx context.Context, modelID int64) (gw.VisionTarget, error) {
	next, ok := s.next.(gw.VisionStore)
	if !ok {
		return gw.VisionTarget{}, gw.ErrUnavailable
	}
	return next.ResolveVisionRoutes(ctx, modelID)
}

// ResolveKnowledgeQuota 直接读取数据库：知识库检索的额度范围随分组授权变化，需要最新状态。
func (s *GatewayStore) ResolveKnowledgeQuota(ctx context.Context, principalID, knowledgeBaseID int64) (gw.KnowledgeQuota, error) {
	next, ok := s.next.(gw.KnowledgeQuotaStore)
	if !ok {
		return gw.KnowledgeQuota{}, gw.ErrUnavailable
	}
	return next.ResolveKnowledgeQuota(ctx, principalID, knowledgeBaseID)
}

// 网关服务按类型断言取用这些可选能力；缓存层漏实现时断言失败，功能会静默不可用，因此在编译期检查。
var (
	_ gw.EmbeddingStore      = (*GatewayStore)(nil)
	_ gw.RerankStore         = (*GatewayStore)(nil)
	_ gw.KnowledgeQuotaStore = (*GatewayStore)(nil)
)

func (s *GatewayStore) BlockResource(ctx context.Context, identity appsec.PrincipalIdentity, resourceID int64, block gw.ResourceBlock) error {
	next, ok := s.next.(gw.ResourceBlocker)
	if !ok {
		return gw.ErrUnavailable
	}
	if err := next.BlockResource(ctx, identity, resourceID, block); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "gateway resource state updated; invalidating cache",
		"change_type", "resource_blocked", "resource_id", resourceID,
		"principal_id", identity.ID, "access_key_id", identity.AccessKeyID)
	s.cache.Clear(ctx, "resource_blocked")
	return nil
}

func (s *GatewayStore) BlockResourceSystem(ctx context.Context, resourceID int64, block gw.ResourceBlock) error {
	next, ok := s.next.(gw.SystemResourceBlocker)
	if !ok {
		return gw.ErrUnavailable
	}
	if err := next.BlockResourceSystem(ctx, resourceID, block); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "gateway resource state updated; invalidating cache",
		"change_type", "resource_blocked", "resource_id", resourceID)
	s.cache.Clear(ctx, "resource_blocked")
	return nil
}

func (s *GatewayStore) UpdateResourceCredential(ctx context.Context, route gw.Route, sealed catalog.SealedCredential) error {
	next, ok := s.next.(gw.CredentialUpdater)
	if !ok {
		return gw.ErrUnavailable
	}
	if err := next.UpdateResourceCredential(ctx, route, sealed); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "gateway resource credential updated; invalidating cache",
		"change_type", "resource_credential_updated", "resource_id", route.ResourceID,
		"provider_id", route.ProviderID)
	s.cache.Clear(ctx, "resource_credential_updated")
	return nil
}

func (s *GatewayStore) UpdateResourceCredentialRefreshMetadata(ctx context.Context, route gw.Route) error {
	next, ok := s.next.(gw.CredentialRefreshMetadataUpdater)
	if !ok {
		return gw.ErrUnavailable
	}
	if err := next.UpdateResourceCredentialRefreshMetadata(ctx, route); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "gateway resource credential refresh metadata updated; invalidating cache",
		"change_type", "resource_credential_refresh_metadata_updated", "resource_id", route.ResourceID,
		"provider_id", route.ProviderID)
	s.cache.Clear(ctx, "resource_credential_refresh_metadata_updated")
	return nil
}

type resourceQuotaRecorder interface {
	RecordResourceQuotas(context.Context, gw.Route, string, *time.Time, time.Time, []management.ResourceQuota) error
}

// RecordResourceQuotas 保存被动观测的订阅额度。只有可路由性变化时才失效缓存，
// 避免高频额度观测反复清空全部路由缓存。
func (s *GatewayStore) RecordResourceQuotas(ctx context.Context, route gw.Route, status string, resetsAt *time.Time, checkedAt time.Time, quotas []management.ResourceQuota) error {
	next, ok := s.next.(resourceQuotaRecorder)
	if !ok {
		return gw.ErrUnavailable
	}
	if err := next.RecordResourceQuotas(ctx, route, status, resetsAt, checkedAt, quotas); err != nil {
		return err
	}
	if quotaRoutable(route.QuotaStatus) != quotaRoutable(status) {
		s.logger.InfoContext(ctx, "gateway resource quota updated; invalidating cache",
			"change_type", "resource_quota_updated", "resource_id", route.ResourceID,
			"provider_id", route.ProviderID, "quota_status", status)
		s.cache.Clear(ctx, "resource_quota_updated")
	}
	return nil
}

func quotaRoutable(status string) bool {
	return status == management.QuotaAvailable || status == management.QuotaNearLimit
}

func (s *GatewayStore) LoadResourceCredential(ctx context.Context, route gw.Route) (catalog.SealedCredential, error) {
	next, ok := s.next.(gw.CredentialLoader)
	if !ok {
		return catalog.SealedCredential{}, gw.ErrUnavailable
	}
	return next.LoadResourceCredential(ctx, route)
}

func (s *GatewayStore) LockSubscriptionRefresh(ctx context.Context, resourceID int64) (context.Context, func(), error) {
	next, ok := s.next.(gw.SubscriptionRefreshLocker)
	if !ok {
		return ctx, nil, gw.ErrUnavailable
	}
	return next.LockSubscriptionRefresh(ctx, resourceID)
}

func (s *GatewayStore) ListSubscriptionCredentials(ctx context.Context, after int64, limit int32, refreshBefore time.Time) ([]gw.SubscriptionCredential, error) {
	next, ok := s.next.(gw.SubscriptionCredentialLister)
	if !ok {
		return nil, gw.ErrUnavailable
	}
	return next.ListSubscriptionCredentials(ctx, after, limit, refreshBefore)
}

func (s *GatewayStore) logRoutePopulation(ctx context.Context, key, generation string, value []gw.Route, identity appsec.PrincipalIdentity, model, protocol string) {
	if s.cache.SetRoutes(ctx, key, generation, value) {
		s.logger.InfoContext(ctx, "gateway routes cached after database load",
			"cache_type", "routes", "cache_result", "populated",
			"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
			"model", model, "protocol", protocol, "candidate_count", len(value))
		return
	}
	s.logger.InfoContext(ctx, "gateway route cache population skipped",
		"cache_type", "routes", "cache_result", "skipped",
		"principal_id", identity.ID, "access_key_id", identity.AccessKeyID,
		"model", model, "protocol", protocol)
}

func selectLogger(loggers []*slog.Logger) *slog.Logger {
	if len(loggers) > 0 && loggers[0] != nil {
		return loggers[0]
	}
	return slog.Default()
}
