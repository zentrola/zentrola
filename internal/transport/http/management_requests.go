package http

import (
	"strings"
	"time"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
)

// ModelRequest 是模型管理的 HTTP 契约；application.ModelInput 不携带协议、
// 校验框架或文档标签，避免 API 字段变化向应用层扩散。
type ModelRequest struct {
	Code                string `json:"code" binding:"required"`
	Name                string `json:"name" binding:"required"`
	PublisherProviderID *int64 `json:"publisherProviderId,string"`
	// ModelType 不传时按对话模型处理。
	ModelType string `json:"modelType" enums:"CHAT,EMBEDDING,RERANK"`
	// InputModalities 不传或为空数组时默认为 ["TEXT"]。
	InputModalities []string `json:"inputModalities" enums:"TEXT,IMAGE,AUDIO,VIDEO"`
	// 向量模型必须填写维度（1～2000）和单次输入上限；其他类型维度留空、不支持自定义维度。
	EmbeddingDimensions      *int32 `json:"embeddingDimensions" minimum:"1" maximum:"2000"`
	SupportsCustomDimensions bool   `json:"supportsCustomDimensions"`
	MaxInputTokens           *int32 `json:"maxInputTokens" minimum:"1"`
	Remark                   string `json:"remark"`
}

func (request ModelRequest) modelInput() mgmt.ModelInput {
	return mgmt.ModelInput{
		Code: request.Code, Name: request.Name, PublisherProviderID: request.PublisherProviderID,
		Type: request.ModelType, InputModalities: request.InputModalities,
		EmbeddingDimensions: request.EmbeddingDimensions, SupportsCustomDimensions: request.SupportsCustomDimensions,
		MaxInputTokens: request.MaxInputTokens, Remark: request.Remark,
	}
}

func NewModelRequest(input mgmt.ModelInput) ModelRequest {
	return ModelRequest{
		Code: input.Code, Name: input.Name, PublisherProviderID: input.PublisherProviderID,
		ModelType: input.Type, InputModalities: input.InputModalities,
		EmbeddingDimensions: input.EmbeddingDimensions, SupportsCustomDimensions: input.SupportsCustomDimensions,
		MaxInputTokens: input.MaxInputTokens, Remark: input.Remark,
	}
}

func (request *ModelRequest) Normalize() {
	input := request.modelInput()
	input.Normalize()
	*request = NewModelRequest(input)
}

func (request ModelRequest) Valid() bool { return request.modelInput().Valid() }

type ProviderEndpointRequest struct {
	ProtocolType string `json:"protocolType" binding:"required" enums:"OPENAI,ANTHROPIC"`
	BaseURL      string `json:"baseUrl" binding:"required"`
	NetworkScope string `json:"networkScope" enums:"PUBLIC,PRIVATE"`
}

type ProviderProxyHeaderRequest struct {
	Key   string `json:"key" binding:"required"`
	Value string `json:"value"`
}

type ProviderMappingRequest struct {
	ModelID           int64  `json:"modelId,string" binding:"required"`
	UpstreamModelCode string `json:"upstreamModelCode"`
	// Priority 仅兼容旧客户端请求，服务商写入时忽略；请使用模型优先级接口。
	Priority int32 `json:"priority,omitempty"`
}

type ModelProviderPriorityRequest struct {
	Mappings []ModelProviderPriorityItemRequest `json:"mappings"`
}

type ModelProviderPriorityItemRequest struct {
	ID        int64  `json:"id,string"`
	Priority  int32  `json:"priority"`
	UpdatedAt string `json:"updatedAt"`
}

func (*ModelProviderPriorityRequest) Normalize() {}

func (request ModelProviderPriorityRequest) Valid() bool {
	if request.Mappings == nil {
		return false
	}
	seen := make(map[int64]struct{}, len(request.Mappings))
	for _, mapping := range request.Mappings {
		if mapping.ID <= 0 || mapping.Priority < 1 || mapping.Priority > 100 || !strings.HasSuffix(mapping.UpdatedAt, "Z") {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, mapping.UpdatedAt); err != nil {
			return false
		}
		if _, exists := seen[mapping.ID]; exists {
			return false
		}
		seen[mapping.ID] = struct{}{}
	}
	return true
}

func (request ModelProviderPriorityRequest) inputs() []mgmt.ModelProviderPriorityInput {
	inputs := make([]mgmt.ModelProviderPriorityInput, len(request.Mappings))
	for index, mapping := range request.Mappings {
		updatedAt := time.Time{}
		if strings.HasSuffix(mapping.UpdatedAt, "Z") {
			updatedAt, _ = time.Parse(time.RFC3339Nano, mapping.UpdatedAt)
		}
		inputs[index] = mgmt.ModelProviderPriorityInput{ID: mapping.ID, Priority: mapping.Priority, UpdatedAt: updatedAt}
	}
	return inputs
}

type ProviderRequest struct {
	Name         string                       `json:"name" binding:"required"`
	Website      string                       `json:"website"`
	Endpoints    []ProviderEndpointRequest    `json:"endpoints" binding:"required"`
	ProxyEnabled bool                         `json:"proxyEnabled"`
	ProxyURL     string                       `json:"proxyUrl"`
	ProxyHeaders []ProviderProxyHeaderRequest `json:"proxyHeaders"`
	Mappings     []ProviderMappingRequest     `json:"mappings" binding:"required" allowempty:"true"`
}

func (request ProviderRequest) providerInput() mgmt.ProviderInput {
	input := mgmt.ProviderInput{
		Name: request.Name, Website: request.Website, ProxyEnabled: request.ProxyEnabled,
		ProxyURL: request.ProxyURL,
	}
	if request.Endpoints != nil {
		input.Endpoints = make([]mgmt.ProviderEndpoint, len(request.Endpoints))
	}
	if request.ProxyHeaders != nil {
		input.ProxyHeaders = make([]mgmt.ProviderProxyHeaderInput, len(request.ProxyHeaders))
	}
	if request.Mappings != nil {
		input.Mappings = make([]mgmt.ProviderMappingInput, len(request.Mappings))
	}
	for index, endpoint := range request.Endpoints {
		input.Endpoints[index] = mgmt.ProviderEndpoint{ProtocolType: endpoint.ProtocolType, BaseURL: endpoint.BaseURL, NetworkScope: endpoint.NetworkScope}
	}
	for index, header := range request.ProxyHeaders {
		input.ProxyHeaders[index] = mgmt.ProviderProxyHeaderInput{Key: header.Key, Value: header.Value}
	}
	for index, mapping := range request.Mappings {
		input.Mappings[index] = mgmt.ProviderMappingInput{ModelID: mapping.ModelID, UpstreamModelCode: mapping.UpstreamModelCode, Priority: mapping.Priority}
	}
	return input
}

func NewProviderRequest(input mgmt.ProviderInput) ProviderRequest {
	request := ProviderRequest{
		Name: input.Name, Website: input.Website, ProxyEnabled: input.ProxyEnabled,
		ProxyURL: input.ProxyURL,
	}
	if input.Endpoints != nil {
		request.Endpoints = make([]ProviderEndpointRequest, len(input.Endpoints))
	}
	if input.ProxyHeaders != nil {
		request.ProxyHeaders = make([]ProviderProxyHeaderRequest, len(input.ProxyHeaders))
	}
	if input.Mappings != nil {
		request.Mappings = make([]ProviderMappingRequest, len(input.Mappings))
	}
	for index, endpoint := range input.Endpoints {
		request.Endpoints[index] = ProviderEndpointRequest{ProtocolType: endpoint.ProtocolType, BaseURL: endpoint.BaseURL, NetworkScope: endpoint.NetworkScope}
	}
	for index, header := range input.ProxyHeaders {
		request.ProxyHeaders[index] = ProviderProxyHeaderRequest{Key: header.Key, Value: header.Value}
	}
	for index, mapping := range input.Mappings {
		request.Mappings[index] = ProviderMappingRequest{ModelID: mapping.ModelID, UpstreamModelCode: mapping.UpstreamModelCode, Priority: mapping.Priority}
	}
	return request
}

func (request *ProviderRequest) Normalize() {
	input := request.providerInput()
	input.Normalize()
	*request = NewProviderRequest(input)
}

func (request ProviderRequest) Valid() bool { return request.providerInput().Valid() }

// ProviderProxyTestRequest 是代理测试的请求体；字段规则与保存服务商一致。
type ProviderProxyTestRequest struct {
	// ProviderID 编辑已有服务商时填写，用于沿用已保存的代理凭据；新增时留空。
	ProviderID   string                       `json:"providerId"`
	TargetURL    string                       `json:"targetUrl" binding:"required"`
	NetworkScope string                       `json:"networkScope" enums:"PUBLIC,PRIVATE"`
	ProxyURL     string                       `json:"proxyUrl" binding:"required"`
	ProxyHeaders []ProviderProxyHeaderRequest `json:"proxyHeaders"`
}

func (request ProviderProxyTestRequest) input() (mgmt.ProviderProxyTestInput, bool) {
	input := mgmt.ProviderProxyTestInput{
		TargetURL: request.TargetURL, NetworkScope: request.NetworkScope, ProxyURL: request.ProxyURL,
		ProxyHeaders: make([]mgmt.ProviderProxyHeaderInput, len(request.ProxyHeaders)),
	}
	for index, header := range request.ProxyHeaders {
		input.ProxyHeaders[index] = mgmt.ProviderProxyHeaderInput{Key: header.Key, Value: header.Value}
	}
	if request.ProviderID != "" {
		id, err := positiveID(request.ProviderID)
		if err != nil {
			return mgmt.ProviderProxyTestInput{}, false
		}
		input.ProviderID = id
	}
	input.Normalize()
	return input, true
}

func (request *ProviderProxyTestRequest) Normalize() {
	request.ProviderID = strings.TrimSpace(request.ProviderID)
	request.TargetURL = strings.TrimSpace(request.TargetURL)
	request.ProxyURL = strings.TrimSpace(request.ProxyURL)
}

func (request ProviderProxyTestRequest) Valid() bool {
	input, ok := request.input()
	return ok && input.Valid()
}

type ProviderInitializeRequest struct {
	Locale        string   `json:"locale" binding:"required" enums:"zh-CN,en-US"`
	ProviderCodes []string `json:"providerCodes" binding:"required"`
}

func (request ProviderInitializeRequest) providerInitializeInput() mgmt.ProviderInitializeInput {
	return mgmt.ProviderInitializeInput{Locale: request.Locale, ProviderCodes: request.ProviderCodes}
}

func (request *ProviderInitializeRequest) Normalize() {
	input := request.providerInitializeInput()
	input.Normalize()
	request.Locale, request.ProviderCodes = input.Locale, input.ProviderCodes
}

func (request ProviderInitializeRequest) Valid() bool {
	return request.providerInitializeInput().Valid()
}
