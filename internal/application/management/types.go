// Package management 编排 P0-MVP 的管理用例，数据库记录和密文不直接作为响应。
package management

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/catalog"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

var (
	ErrConflict                     = errors.New("conflict")
	ErrMemberAccessKeyRequired      = errors.New("member access key required")
	ErrApplicationKeyRequired       = errors.New("application app key required")
	ErrSubscriptionAccountExists    = errors.New("subscription account already exists")
	ErrCredential                   = errors.New("credential unrecoverable")
	ErrProvider                     = errors.New("provider unavailable")
	ErrProviderCredentialRequired   = errors.New("provider credential required")
	ErrProviderConnectionTestFailed = errors.New("provider connection test failed")
	ErrProviderModelMappingRequired = errors.New("provider model mapping required")
	ErrModelSyncCredentialRequired  = errors.New("model sync credential required")
	ErrCredentialExportUnsupported  = errors.New("credential export unsupported")
	ErrResetCreditUnsupported       = errors.New("rate-limit reset credit unsupported")
	ErrQuotaRefreshUnsupported      = errors.New("quota refresh unsupported")
	// 向量模型生成的向量要长期入库，换服务商会混入不一致的向量，因此只允许一个服务商映射、不做故障转移。
	ErrEmbeddingModelSingleProvider = errors.New("embedding model allows only one provider mapping")
	// 知识库的向量要与生成它们的模型保持一致，因此被知识库引用的向量模型不能停用、删除，
	// 不能修改编码、类型与向量规格，也不能修改或移除服务商映射；要换模型请在知识库里切换。
	ErrEmbeddingModelInUse = errors.New("embedding model is used by knowledge bases")
	ErrRerankModelInUse    = errors.New("rerank model is used by knowledge bases")
	// ErrVisionModelInUse 表示对话模型被知识库用作视觉模型，不能删除、停用、改编码或类型、去掉图片输入。
	ErrVisionModelInUse = errors.New("vision model is used by knowledge bases")
)

var publicErrors = []error{
	ErrConflict,
	ErrMemberAccessKeyRequired,
	ErrApplicationKeyRequired,
	ErrSubscriptionAccountExists,
	ErrCredential,
	ErrProvider,
	ErrProviderCredentialRequired,
	ErrProviderConnectionTestFailed,
	ErrProviderModelMappingRequired,
	ErrModelSyncCredentialRequired,
	ErrCredentialExportUnsupported,
	ErrResetCreditUnsupported,
	ErrQuotaRefreshUnsupported,
	ErrEmbeddingModelSingleProvider,
	ErrEmbeddingModelInUse,
	ErrRerankModelInUse,
	ErrVisionModelInUse,
}

// PublicErrors 返回允许跨 adapter/transport 边界传播的稳定业务错误。
func PublicErrors() []error { return append([]error(nil), publicErrors...) }

// PublicError 将包装错误归一化为稳定业务错误，避免各 adapter 维护易漂移的白名单。
func PublicError(err error) (error, bool) {
	for _, public := range publicErrors {
		if errors.Is(err, public) {
			return public, true
		}
	}
	return nil, false
}

const (
	AuthTypeAPIKey         = "API_KEY"
	AuthTypeSubscription   = "SUBSCRIPTION"
	AuthAdapterAPIKey      = "API_KEY"
	AuthAdapterOpenAICodex = "OPENAI_CODEX"
	AuthAdapterClaudeCode  = "ANTHROPIC_CLAUDE_CODE"
	SubscriptionPersonal   = "PERSONAL"
	QuotaAvailable         = "AVAILABLE"
	QuotaNearLimit         = "NEAR_LIMIT"
	QuotaExhausted         = "EXHAUSTED"
	QuotaUnknown           = "UNKNOWN"
)

type Page struct {
	After     int64
	Limit     int32
	ProbeNext bool
}
type PageData[T any] struct {
	Items []T
	Total int64
}
type Member struct {
	ID                int64     `json:"id,string"`
	Name              string    `json:"name"`
	MonthlyTokenLimit *int64    `json:"monthlyTokenLimit,string"`
	Remark            *string   `json:"remark"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"createdAt"`
}
type Application Member
type Group struct {
	ID                int64     `json:"id,string"`
	Code              string    `json:"code"`
	Name              string    `json:"name"`
	MonthlyTokenLimit *int64    `json:"monthlyTokenLimit,string"`
	Remark            *string   `json:"remark"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"createdAt"`
}

// KnowledgeBaseSummary 是分组授权时展示的知识库摘要，不含向量模型与切块配置。
type KnowledgeBaseSummary struct {
	ID          int64  `json:"id,string"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status" enums:"READY,REINDEXING,DISABLED"`
}

// ProviderSummary 是分组授权时展示的服务商摘要，不含端点、代理与凭据配置。
type ProviderSummary struct {
	ID     int64  `json:"id,string"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status" enums:"ACTIVE,DISABLED"`
}

type Model struct {
	ID              int64    `json:"id,string"`
	Code            string   `json:"code"`
	Name            string   `json:"name"`
	Status          string   `json:"status"`
	Type            string   `json:"modelType"`
	InputModalities []string `json:"inputModalities"`
	// 向量规格仅向量模型有值；单次输入上限对其他类型可选。
	EmbeddingDimensions      *int32    `json:"embeddingDimensions"`
	SupportsCustomDimensions bool      `json:"supportsCustomDimensions"`
	MaxInputTokens           *int32    `json:"maxInputTokens"`
	Remark                   string    `json:"remark"`
	PublisherProviderID      *int64    `json:"publisherProviderId,string"`
	PublisherProviderName    *string   `json:"publisherProviderName"`
	CreatedAt                time.Time `json:"createdAt"`
	UpdatedAt                time.Time `json:"updatedAt"`
}

type ModelInput struct {
	Code                string
	Name                string
	PublisherProviderID *int64
	// Type 为空时按对话模型处理；InputModalities 为空时默认为 ["TEXT"]。
	Type                     string
	InputModalities          []string
	EmbeddingDimensions      *int32
	SupportsCustomDimensions bool
	MaxInputTokens           *int32
	Remark                   string
}
type Provider struct {
	ID                 int64                    `json:"id,string"`
	Code               string                   `json:"code"`
	Name               string                   `json:"name"`
	Type               string                   `json:"type"`
	ModelCount         int64                    `json:"modelCount"`
	Website            *string                  `json:"website"`
	Endpoints          []ProviderEndpoint       `json:"endpoints"`
	ModelSyncSupported bool                     `json:"modelSyncSupported"`
	AuthAdapters       []string                 `json:"authAdapters"`
	ProxyEnabled       bool                     `json:"proxyEnabled"`
	ProxyURL           *string                  `json:"proxyUrl"`
	ProxyHeaders       []ProviderProxyHeader    `json:"proxyHeaders"`
	Status             string                   `json:"status"`
	CreatedAt          time.Time                `json:"createdAt"`
	UpdatedAt          time.Time                `json:"updatedAt"`
	ProxyURLSealed     catalog.SealedCredential `json:"-"`
	ProxyHeadersSealed catalog.SealedCredential `json:"-"`
}
type ProviderEndpoint struct {
	ProtocolType string `json:"protocolType"`
	BaseURL      string `json:"baseUrl"`
	NetworkScope string `json:"networkScope" enums:"PUBLIC,PRIVATE"`
}
type ProviderProxyHeader struct {
	Key        string `json:"key"`
	Configured bool   `json:"configured"`
}
type ProviderProxyHeaderInput struct {
	Key   string
	Value string
}
type ProviderInput struct {
	Name         string
	Website      string
	Endpoints    []ProviderEndpoint
	ProxyEnabled bool
	ProxyURL     string
	// UpdateProxyCredentials 表示编辑服务商时使用 ProxyURL 中的新认证信息；
	// 否则保留已加密保存的用户名和密码，只更新代理地址的其他部分。
	UpdateProxyCredentials bool
	ProxyHeaders           []ProviderProxyHeaderInput
	Mappings               []ProviderMappingInput
}
type ProviderMappingInput struct {
	ModelID           int64
	UpstreamModelCode string
	Priority          int32
}
type ProviderMapping struct {
	ID                int64     `json:"id,string"`
	ProviderID        int64     `json:"providerId,string"`
	ModelID           int64     `json:"modelId,string"`
	UpstreamModelCode string    `json:"upstreamModelCode"`
	Priority          int32     `json:"priority"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}
type ModelProviderMapping struct {
	ID                 int64     `json:"id,string"`
	ProviderID         int64     `json:"providerId,string"`
	ProviderName       string    `json:"providerName"`
	ProviderStatus     string    `json:"providerStatus"`
	ModelID            int64     `json:"modelId,string"`
	Priority           int32     `json:"priority"`
	UpdatedAt          time.Time `json:"updatedAt"`
	EndpointConfigured bool      `json:"endpointConfigured"`
	ResourceAvailable  bool      `json:"resourceAvailable"`
}
type ModelProviderPriorityInput struct {
	ID        int64
	Priority  int32
	UpdatedAt time.Time
}
type ProviderDetail struct {
	Provider
	Mappings []ProviderMapping `json:"mappings"`
	Models   []Model           `json:"models"`
}
type ProviderInitializeInput struct {
	Locale        string
	ProviderCodes []string
}
type ProviderInitializeOption struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Website string `json:"website"`
}
type ProviderInitializeResult struct {
	Total    int `json:"total"`
	Created  int `json:"created"`
	Updated  int `json:"updated"`
	Existing int `json:"existing"`
}
type SubscriptionPriceSummary struct {
	Currency      string    `json:"currency"`
	PeriodAmount  string    `json:"periodAmount"`
	BillingPeriod string    `json:"billingPeriod"`
	EffectiveAt   time.Time `json:"effectiveAt"`
}
type Resource struct {
	ID                    int64                     `json:"id,string"`
	Version               int64                     `json:"version,string" example:"1"`
	ProviderID            int64                     `json:"providerId,string"`
	Name                  string                    `json:"name"`
	IsEnabled             bool                      `json:"isEnabled"`
	AuthType              string                    `json:"authType"`
	AuthAdapter           string                    `json:"authAdapter"`
	SubscriptionType      *string                   `json:"subscriptionType"`
	PlanCode              *string                   `json:"planCode"`
	ExternalAccountRef    *string                   `json:"externalAccountRef"`
	Priority              int32                     `json:"priority"`
	EffectiveAt           *time.Time                `json:"effectiveAt"`
	ExpiresAt             *time.Time                `json:"expiresAt"`
	QuotaStatus           string                    `json:"quotaStatus"`
	QuotaCheckedAt        *time.Time                `json:"quotaCheckedAt"`
	QuotaResetsAt         *time.Time                `json:"quotaResetsAt"`
	CredentialRefreshedAt *time.Time                `json:"-"`
	CredentialExpiresAt   *time.Time                `json:"-"`
	RuntimeStatus         string                    `json:"runtimeStatus"`
	BlockedReason         *string                   `json:"blockedReason"`
	BlockedAt             *time.Time                `json:"blockedAt"`
	LastErrorAt           *time.Time                `json:"lastErrorAt"`
	LastHTTPStatus        *int32                    `json:"lastHttpStatus"`
	LastErrorCode         *string                   `json:"lastErrorCode"`
	LastSuccessAt         *time.Time                `json:"lastSuccessAt"`
	CredentialConfigured  bool                      `json:"credentialConfigured"`
	SubscriptionPrice     *SubscriptionPriceSummary `json:"subscriptionPrice"`
	CreatedAt             time.Time                 `json:"createdAt"`
	UpdatedAt             time.Time                 `json:"updatedAt"`
}
type ResourceQuota struct {
	Code                  string     `json:"code"`
	Name                  *string    `json:"name"`
	Status                string     `json:"status"`
	Unit                  *string    `json:"unit"`
	LimitValue            *string    `json:"limitValue"`
	UsedValue             *string    `json:"usedValue"`
	RemainingValue        *string    `json:"remainingValue"`
	UsedPercent           *float64   `json:"usedPercent"`
	WindowDurationSeconds *int64     `json:"windowDurationSeconds"`
	ResetsAt              *time.Time `json:"resetsAt"`
	ReachedType           *string    `json:"reachedType"`
	ObservedAt            time.Time  `json:"observedAt"`
}
type ResourceRecord struct {
	Resource
	Sealed catalog.SealedCredential `json:"-"`
}

type CreateResourceInput struct {
	ProviderID                              int64
	Name, Credential, AuthType, AuthAdapter string
	Priority                                int32
	EffectiveAt, ExpiresAt                  *time.Time
}

type SubscriptionInspection struct {
	AccountRef            string
	PlanCode              string
	ExpiresAt             *time.Time
	CredentialRefreshedAt *time.Time
	CredentialExpiresAt   *time.Time
}

type SubscriptionProbe struct {
	Inspection   SubscriptionInspection
	Credential   []byte
	Quotas       []ResourceQuota
	ResetCredits *RateLimitResetCredits
}

type RateLimitResetCredit struct {
	ID          string     `json:"id"`
	ResetType   string     `json:"resetType"`
	Status      string     `json:"status"`
	GrantedAt   time.Time  `json:"grantedAt"`
	ExpiresAt   *time.Time `json:"expiresAt"`
	Title       *string    `json:"title"`
	Description *string    `json:"description"`
}

type RateLimitResetCredits struct {
	AvailableCount int                    `json:"availableCount"`
	Credits        []RateLimitResetCredit `json:"credits"`
}

type ResetCreditConsume struct {
	Outcome string
	Probe   SubscriptionProbe
}

type SubscriptionResetCreditConsumer interface {
	ConsumeResetCredit(context.Context, []byte, *catalog.OutboundProxy, string, string) (ResetCreditConsume, error)
}

// SubscriptionConnectionError 允许订阅适配器返回可安全展示的连接错误分类，
// 具体底层错误仍只保留在服务端。
type SubscriptionConnectionError interface {
	error
	ConnectionCode() string
}

type SubscriptionAdapter interface {
	Code() string
	Supports(string) bool
	SupportsProvider(Provider) bool
	Inspect([]byte) (SubscriptionInspection, error)
	Probe(context.Context, []byte, *catalog.OutboundProxy) (SubscriptionProbe, error)
}

// SubscriptionRotatedCredentialError 由订阅适配器在操作失败、但上游已轮换凭据时返回。
// refresh token 只能使用一次，轮换后旧凭据已失效，调用方必须保存 RotatedCredential 返回的新凭据并清除明文。
type SubscriptionRotatedCredentialError interface {
	error
	RotatedCredential() []byte
}
type SubscriptionCredentialExporter interface {
	ExportCredential([]byte) ([]byte, error)
}
type Key struct {
	ID        int64      `json:"id,string"`
	Name      string     `json:"name"`
	MaskedKey string     `json:"maskedKey"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expiresAt"`
	RevokedAt *time.Time `json:"revokedAt"`
	CreatedAt time.Time  `json:"createdAt"`
	CanManage bool       `json:"canManage"`
}
type Operation struct {
	ID           int64           `json:"id,string"`
	OperatorName string          `json:"operatorName"`
	Type         string          `json:"type"`
	TargetType   string          `json:"targetType"`
	TargetID     *int64          `json:"targetId,string"`
	TargetName   *string         `json:"targetName"`
	RequestID    *string         `json:"requestId"`
	Result       string          `json:"result"`
	ErrorCode    *string         `json:"errorCode"`
	Before       json.RawMessage `json:"before"`
	After        json.RawMessage `json:"after"`
	CreatedAt    time.Time       `json:"createdAt"`
}
type Audit struct {
	Event         operation.Type
	Target        string
	ID            int64
	Name          string
	Before, After any
	ErrorCode     string
}
type MemberReader interface {
	Members(context.Context, Page) ([]Member, error)
	CountMembers(context.Context) (int64, error)
	MemberSuggestions(context.Context, Page, string) ([]Member, error)
	CountMemberSuggestions(context.Context, string) (int64, error)
	Member(context.Context, int64) (Member, error)
	MemberGroups(context.Context, int64, Page) ([]Group, error)
	CountMemberGroups(context.Context, int64) (int64, error)
	Keys(context.Context, int64, Page, bool) ([]Key, error)
	CountKeys(context.Context, int64, bool) (int64, error)
}

type GroupReader interface {
	Groups(context.Context, Page, string) ([]Group, error)
	CountGroups(context.Context, string) (int64, error)
	Group(context.Context, int64) (Group, error)
	GroupMembers(context.Context, int64, Page) ([]Member, error)
	CountGroupMembers(context.Context, int64) (int64, error)
	GroupModels(context.Context, int64, Page) ([]Model, error)
	CountGroupModels(context.Context, int64) (int64, error)
	GroupKnowledgeBases(context.Context, int64, Page) ([]KnowledgeBaseSummary, error)
	CountGroupKnowledgeBases(context.Context, int64) (int64, error)
	KnowledgeBaseSummary(context.Context, int64) (KnowledgeBaseSummary, error)
	GroupProviders(context.Context, int64, Page) ([]ProviderSummary, error)
	CountGroupProviders(context.Context, int64) (int64, error)
	ProviderSummary(context.Context, int64) (ProviderSummary, error)
}

type ModelReader interface {
	Models(context.Context, Page, string) ([]Model, error)
	CountModels(context.Context, string) (int64, error)
	Model(context.Context, int64) (Model, error)
	ModelProviderMappings(context.Context, int64) ([]ModelProviderMapping, error)
}

// KnowledgeModelReader 统计引用某个模型的未删除知识库，用于保护知识库正在使用的向量模型。
type KnowledgeModelReader interface {
	KnowledgeBasesUsingModel(context.Context, int64) (int64, error)
}

type ProviderReader interface {
	Providers(context.Context, Page, string) ([]Provider, error)
	CountProviders(context.Context, string) (int64, error)
	Provider(context.Context, int64) (Provider, error)
	ProviderMappings(context.Context, int64) ([]ProviderMapping, error)
	ProviderCredentialConfigured(context.Context, int64) (bool, error)
	ProviderHasCredentials(context.Context, int64) (bool, error)
	ProviderActivationResourceIDs(context.Context, int64, time.Time) ([]int64, error)
}

type ResourceReader interface {
	Resources(context.Context, Page) ([]Resource, error)
	CountResources(context.Context) (int64, error)
	Resource(context.Context, int64) (ResourceRecord, error)
	ResourceQuotas(context.Context, int64) ([]ResourceQuota, error)
}

type OperationReader interface {
	Operations(context.Context, Page, OperationFilter) ([]Operation, error)
	CountOperations(context.Context, OperationFilter) (int64, error)
}

// Reader 组合管理用例所需的窄读端口。具体用例应优先依赖上面的最小接口，
// 完整 Reader 仅用于共享事务会话和兼容现有 facade。
type Reader interface {
	MemberReader
	GroupReader
	ModelReader
	KnowledgeModelReader
	ProviderReader
	ResourceReader
	OperationReader
}

type MemberWriter interface {
	CreateMember(context.Context, Member) error
	UpdateMember(context.Context, Member) error
	SetMemberStatus(context.Context, int64, string) error
	DeleteMember(context.Context, int64) error
	AddPrincipalTokenQuota(context.Context, int64, int64) (int64, error)
	ClearPrincipalTokenQuota(context.Context, int64) error
}

type GroupWriter interface {
	CreateGroup(context.Context, Group) error
	UpdateGroup(context.Context, Group) error
	SetGroupStatus(context.Context, int64, string) error
	DeleteGroup(context.Context, int64) error
	AddGroupTokenQuota(context.Context, int64, int64) (int64, error)
	ClearGroupTokenQuota(context.Context, int64) error
	SetGroupMember(context.Context, int64, int64, bool) (bool, error)
	SetGroupModel(context.Context, int64, int64, bool) (bool, error)
	SetGroupKnowledgeBase(context.Context, int64, int64, bool) (bool, error)
	SetGroupProvider(context.Context, int64, int64, bool) (bool, error)
}

type ModelWriter interface {
	SetModelStatus(context.Context, int64, string) error
	CreateModel(context.Context, Model) error
	UpdateModel(context.Context, Model) error
	UpdateModelMappingPriority(context.Context, int64, int32, time.Time) error
	DeleteModel(context.Context, int64, time.Time) error
}

type ProviderWriter interface {
	CreateProvider(context.Context, Provider) error
	UpdateProvider(context.Context, Provider) error
	DeleteProvider(context.Context, int64, time.Time) error
	SetProviderStatus(context.Context, int64, string) error
	CreateProviderMapping(context.Context, ProviderMapping) error
	UpdateProviderMapping(context.Context, ProviderMapping) error
	DeleteProviderMapping(context.Context, int64, int64, time.Time) error
}

type ResourceWriter interface {
	CreateResource(context.Context, ResourceRecord) error
	UpdateResource(context.Context, ResourceRecord) error
	SetResourceEnabled(context.Context, int64, int64, bool, time.Time) error
	BlockResourceRuntime(context.Context, int64, int64, string, string, *int32, time.Time) error
	RestoreResourceRuntime(context.Context, int64, int64, time.Time) error
	DeleteResource(context.Context, int64, time.Time) (bool, error)
	ReplaceResourceQuotas(context.Context, int64, []ResourceQuota) error
}

type AuditWriter interface {
	Audit(context.Context, Audit, appsec.RequestMeta) error
}

// Writer 保持事务适配器的完整能力，同时让各业务服务可以逐步收窄依赖。
type Writer interface {
	Reader
	MemberWriter
	GroupWriter
	ModelWriter
	ProviderWriter
	ResourceWriter
	AuditWriter
}
type Store interface {
	Read(context.Context, admin.Identity, func(Reader) error) error
	Write(context.Context, admin.Identity, func(Writer) error) error
}
type Cipher interface {
	Encrypt([]byte, catalog.CredentialOwner) (catalog.SealedCredential, error)
	Decrypt(catalog.SealedCredential, catalog.CredentialOwner) ([]byte, error)
	EncryptProviderProxy([]byte, catalog.ProviderProxyOwner) (catalog.SealedCredential, error)
	DecryptProviderProxy(catalog.SealedCredential, catalog.ProviderProxyOwner) ([]byte, error)
}
type ConnectionResult struct {
	verifiedResourceVersion int64
	OK                      bool                   `json:"ok"`
	Code                    string                 `json:"code"`
	HTTPStatus              int                    `json:"httpStatus,omitempty"`
	LatencyMS               int64                  `json:"latencyMs"`
	ProviderModelMappingID  int64                  `json:"providerModelMappingId,string,omitempty"`
	TestedModelID           int64                  `json:"testedModelId,string,omitempty"`
	TestedModelCode         string                 `json:"testedModelCode,omitempty"`
	ResetCredits            *RateLimitResetCredits `json:"resetCredits,omitempty"`
	// ObservedQuotas 是推理探测从响应中观测到的订阅额度，仅用于持久化，不对外返回。
	ObservedQuotas []ResourceQuota `json:"-"`
}

type ResetCreditConsumeResult struct {
	Outcome      string                 `json:"outcome"`
	ResetCredits *RateLimitResetCredits `json:"resetCredits,omitempty"`
}

type ConnectionTarget struct {
	ProviderCode      string
	Protocol          string
	BaseURL           string
	NetworkScope      string
	UpstreamModelCode string
	AuthType          string
	AuthAdapter       string
	// QuotaProbe 表示只为读取订阅额度发起最小推理：输出 1 个 Token，只读取响应头，
	// 不校验模型回复。目前仅 Claude 订阅支持。
	QuotaProbe bool
}

type ConnectionTester interface {
	Test(context.Context, ConnectionTarget, []byte, *catalog.OutboundProxy) ConnectionResult
}

type DiscoveredModel struct {
	Code            string
	Name            string
	InputModalities []string
}

type ModelDiscoverySource struct {
	ProviderCode string
	Endpoints    []ProviderEndpoint
	AuthType     string
	AuthAdapter  string
}

type ModelSyncResult struct {
	ConnectionResult
	Discovered int    `json:"discovered"`
	Created    int    `json:"created"`
	Updated    int    `json:"updated"`
	Mapped     int    `json:"mapped"`
	Source     string `json:"source"`
}

type ModelDiscoverer interface {
	// Supports 判断该服务商的模型目录能否读取：除内置适配器外，
	// 已配置标准协议地址的服务商也可按协议读取目录，因此判断依赖端点而不只是服务商编码。
	Supports(ModelDiscoverySource) bool
	// SupportsCredential 判断该服务商的模型目录能否使用来源中的凭据类型读取。
	SupportsCredential(ModelDiscoverySource) bool
	Discover(context.Context, ModelDiscoverySource, []byte, *catalog.OutboundProxy) ([]DiscoveredModel, ConnectionResult)
}
