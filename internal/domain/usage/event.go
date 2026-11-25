package usage

import "time"

// 使用场景。知识库后台调用记在 SYSTEM 主体名下，并带上知识库 ID。
const (
	SceneModelGateway  = "MODEL_GATEWAY"
	SceneKnowledgeBase = "KNOWLEDGE_BASE"
)

// Event 不持有 Prompt、响应文本、Credential 或数据库连接。
type Event struct {
	RequestID       string
	TraceID, SpanID string
	ClientProtocol  string
	// Scene 为空时按模型网关调用记录；KnowledgeBaseID 仅知识库场景有值。
	Scene                  string
	KnowledgeBaseID        int64
	PrincipalID            int64
	AccessKeyID            int64
	ModelID                int64
	RequestAt, CompletedAt time.Time
	Status                 Status
	ErrorType              string
	QuotaGroupIDs          []int64
	Attempt                *Attempt
	Attempts               []Attempt
}

type Attempt struct {
	ID                                               int64
	AttemptNo                                        int32
	ProviderID, ProviderModelID, ResourceID, ModelID int64
	StartedAt, CompletedAt                           time.Time
	Status                                           Status
	ErrorType                                        string
	InputTokens, OutputTokens, CachedInputTokens     *int64
	// CacheCreationInputTokens 为缓存写入 Token 数，包含在 InputTokens 中；
	// nil 表示上游未返回或协议不区分缓存写入。
	CacheCreationInputTokens *int64
}
