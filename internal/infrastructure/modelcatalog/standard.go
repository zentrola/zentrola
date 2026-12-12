package modelcatalog

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	"github.com/zentrola/zentrola/internal/domain/catalog"
	"github.com/zentrola/zentrola/internal/infrastructure/provider"
)

var (
	errInvalidStandardCatalog     = errors.New("invalid model catalog response")
	errUnsupportedStandardCatalog = errors.New("provider has no usable model catalog endpoint")
)

// standardAdapter 为没有专有适配器的服务商按协议读取模型目录：
// 中转站与自建网关普遍实现 OpenAI 的 GET {base}/models 或 Anthropic 的 GET {base}/v1/models。
// 这些实现的响应字段比官方目录简略（常缺 object、owned_by、has_more），
// 因此只要求模型编码有效，无效条目跳过而不是整体拒绝，其余字段缺失时回退默认值。
// 仅支持 API Key；订阅凭据的目录地址与认证方式由各服务商专有适配器处理。
type standardAdapter struct{}

func (standardAdapter) Name() string { return "standard" }

func (standardAdapter) Request(source mgmt.ModelDiscoverySource, page int, afterID string) (catalogRequest, error) {
	if source.AuthType == mgmt.AuthTypeSubscription {
		return catalogRequest{}, errUnsupportedStandardCatalog
	}
	protocol, base, networkScope, ok := standardCatalogEndpoint(source)
	if !ok {
		return catalogRequest{}, errUnsupportedStandardCatalog
	}
	switch protocol {
	case catalog.OpenAI:
		// OpenAI 的模型目录不分页，收到翻页请求说明解码返回了游标，属于内部错误。
		if page != 1 || afterID != "" {
			return catalogRequest{}, errInvalidStandardCatalog
		}
		return catalogRequest{URL: base + "/models", Bearer: true, NetworkScope: networkScope}, nil
	case catalog.Anthropic:
		request, err := anthropicCatalogRequest(base+"/v1/models", page, afterID)
		if err != nil {
			return catalogRequest{}, err
		}
		request.APIKeyHeader = "x-api-key"
		request.NetworkScope = networkScope
		return request, nil
	default:
		return catalogRequest{}, errUnsupportedStandardCatalog
	}
}

func (standardAdapter) Decode(source mgmt.ModelDiscoverySource, data []byte, _ int) ([]mgmt.DiscoveredModel, string, error) {
	protocol, _, _, ok := standardCatalogEndpoint(source)
	if !ok {
		return nil, "", errUnsupportedStandardCatalog
	}
	switch protocol {
	case catalog.OpenAI:
		return decodeStandardOpenAICatalog(data)
	case catalog.Anthropic:
		return decodeStandardAnthropicCatalog(data)
	default:
		return nil, "", errUnsupportedStandardCatalog
	}
}

// standardCatalogEndpoint 选择读取目录使用的协议地址：OpenAI 协议的模型目录在第三方网关中最普及，
// 只配置了 Anthropic 协议时退回 Anthropic 的模型目录。地址在每次使用前按网络范围重新校验，
// 避免历史数据绕过出站地址限制。
func standardCatalogEndpoint(source mgmt.ModelDiscoverySource) (catalog.Protocol, string, string, bool) {
	for _, protocol := range [...]catalog.Protocol{catalog.OpenAI, catalog.Anthropic} {
		for _, endpoint := range source.Endpoints {
			if catalog.Protocol(strings.TrimSpace(endpoint.ProtocolType)) != protocol {
				continue
			}
			base, ok := provider.BaseURLForScope(endpoint.BaseURL, endpoint.NetworkScope)
			if !ok {
				continue
			}
			return protocol, base, endpoint.NetworkScope, true
		}
	}
	return "", "", "", false
}

func decodeStandardOpenAICatalog(data []byte) ([]mgmt.DiscoveredModel, string, error) {
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || payload.Data == nil {
		return nil, "", errInvalidStandardCatalog
	}

	models := make([]mgmt.DiscoveredModel, 0, len(payload.Data))
	seen := make(map[string]struct{}, len(payload.Data))
	for _, item := range payload.Data {
		if !validModelCode(item.ID) {
			continue
		}
		if _, duplicate := seen[item.ID]; duplicate {
			continue
		}
		seen[item.ID] = struct{}{}
		models = append(models, mgmt.DiscoveredModel{Code: item.ID, Name: openAIDisplayName(item.ID)})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Code < models[j].Code })
	return models, "", nil
}

func decodeStandardAnthropicCatalog(data []byte) ([]mgmt.DiscoveredModel, string, error) {
	var payload struct {
		Data []struct {
			ID           string  `json:"id"`
			DisplayName  string  `json:"display_name"`
			Lifecycle    string  `json:"lifecycle"`
			DeprecatedAt *string `json:"deprecated_at"`
			Capabilities struct {
				ImageInput struct {
					Supported bool `json:"supported"`
				} `json:"image_input"`
			} `json:"capabilities"`
		} `json:"data"`
		HasMore bool   `json:"has_more"`
		LastID  string `json:"last_id"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || payload.Data == nil {
		return nil, "", errInvalidStandardCatalog
	}

	models := make([]mgmt.DiscoveredModel, 0, len(payload.Data))
	seen := make(map[string]struct{}, len(payload.Data))
	for _, item := range payload.Data {
		if !validModelCode(item.ID) {
			continue
		}
		// 已宣布弃用的模型仍可调用到退役日，但不再作为新模型同步进目录。
		if item.DeprecatedAt != nil || item.Lifecycle == "deprecated" || item.Lifecycle == "retired" {
			continue
		}
		if _, duplicate := seen[item.ID]; duplicate {
			continue
		}
		seen[item.ID] = struct{}{}
		inputModalities := []string{"TEXT"}
		if item.Capabilities.ImageInput.Supported {
			inputModalities = append(inputModalities, "IMAGE")
		}
		models = append(models, mgmt.DiscoveredModel{
			Code:            item.ID,
			Name:            anthropicDisplayName(item.ID, item.DisplayName),
			InputModalities: inputModalities,
		})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Code < models[j].Code })
	// 兼容实现多数不返回 has_more；只有明确声明还有下一页且游标有效时才继续翻页。
	if !payload.HasMore || !validModelCode(payload.LastID) {
		return models, "", nil
	}
	return models, payload.LastID, nil
}
