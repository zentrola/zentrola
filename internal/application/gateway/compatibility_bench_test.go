package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// 跨协议请求转换在每个协议不匹配的推理请求上都要跑一遍，是网关里少数纯 CPU 的热点。
// 这些基准用于回答“改了转换逻辑后单请求开销和分配变了多少”，不代表端到端吞吐。

// benchAnthropicRequest 构造一条带系统提示、多轮对话与工具定义的 Anthropic 请求，
// 规模接近真实 Claude Code 会话（约 16 KB）。
func benchAnthropicRequest(turns int) []byte {
	messages := make([]any, 0, turns*2)
	for i := range turns {
		messages = append(messages, map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "text", "text": strings.Repeat("请解释这段代码的作用。", 20)},
			},
		})
		messages = append(messages, map[string]any{
			"role": "assistant",
			"content": []any{
				map[string]any{"type": "text", "text": fmt.Sprintf("第 %d 轮回答：%s", i, strings.Repeat("这是一段示例说明。", 20))},
			},
		})
	}
	messages = append(messages, map[string]any{"role": "user", "content": "继续"})
	request := map[string]any{
		"model":      "claude-sonnet-4-5",
		"max_tokens": 4096,
		"system": []any{
			map[string]any{"type": "text", "text": strings.Repeat("你是一个严谨的工程助手。", 30)},
		},
		"messages": messages,
		"tools": []any{
			map[string]any{
				"name":        "read_file",
				"description": "读取仓库中的文件内容",
				"input_schema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"path": map[string]any{"type": "string"}},
					"required":   []any{"path"},
				},
			},
			map[string]any{
				"name":        "run_command",
				"description": "在工作目录执行一条命令",
				"input_schema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"command": map[string]any{"type": "string"}},
					"required":   []any{"command"},
				},
			},
		},
		"tool_choice": map[string]any{"type": "auto"},
		"temperature": 0.7,
	}
	body, err := json.Marshal(request)
	if err != nil {
		panic(err)
	}
	return body
}

// benchOpenAIChatRequest 构造等价规模的 OpenAI Chat 请求。
func benchOpenAIChatRequest(turns int) []byte {
	messages := make([]any, 0, turns*2+1)
	messages = append(messages, map[string]any{"role": "system", "content": strings.Repeat("你是一个严谨的工程助手。", 30)})
	for i := range turns {
		messages = append(messages, map[string]any{"role": "user", "content": strings.Repeat("请解释这段代码的作用。", 20)})
		messages = append(messages, map[string]any{"role": "assistant", "content": fmt.Sprintf("第 %d 轮回答：%s", i, strings.Repeat("这是一段示例说明。", 20))})
	}
	request := map[string]any{
		"model":       "gpt-4o",
		"max_tokens":  4096,
		"messages":    messages,
		"temperature": 0.7,
		"tools": []any{
			map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        "read_file",
					"description": "读取仓库中的文件内容",
					"parameters": map[string]any{
						"type":       "object",
						"properties": map[string]any{"path": map[string]any{"type": "string"}},
					},
				},
			},
		},
		"tool_choice": "auto",
	}
	body, err := json.Marshal(request)
	if err != nil {
		panic(err)
	}
	return body
}

// benchOpenAIResponsesRequest 构造 OpenAI Responses 协议的请求。
func benchOpenAIResponsesRequest(turns int) []byte {
	input := make([]any, 0, turns*2+1)
	for i := range turns {
		input = append(input, map[string]any{
			"role":    "user",
			"content": []any{map[string]any{"type": "input_text", "text": strings.Repeat("请解释这段代码的作用。", 20)}},
		})
		input = append(input, map[string]any{
			"role":    "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": fmt.Sprintf("第 %d 轮回答：%s", i, strings.Repeat("这是一段示例说明。", 20))}},
		})
	}
	input = append(input, map[string]any{"role": "user", "content": "继续"})
	request := map[string]any{
		"model":             "gpt-4o",
		"instructions":      strings.Repeat("你是一个严谨的工程助手。", 30),
		"input":             input,
		"max_output_tokens": 4096,
	}
	body, err := json.Marshal(request)
	if err != nil {
		panic(err)
	}
	return body
}

func BenchmarkAnthropicRequestToOpenAIChat(b *testing.B) {
	for _, turns := range []int{1, 8, 32} {
		body := benchAnthropicRequest(turns)
		b.Run(fmt.Sprintf("turns=%d/size=%dKB", turns, len(body)/1024), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if _, err := anthropicRequestToOpenAIChat(body); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkOpenAIChatRequestToAnthropic(b *testing.B) {
	for _, turns := range []int{1, 8, 32} {
		body := benchOpenAIChatRequest(turns)
		b.Run(fmt.Sprintf("turns=%d/size=%dKB", turns, len(body)/1024), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if _, err := openAIChatRequestToAnthropic(body); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkOpenAIResponsesRequestToAnthropic(b *testing.B) {
	for _, turns := range []int{1, 8, 32} {
		body := benchOpenAIResponsesRequest(turns)
		b.Run(fmt.Sprintf("turns=%d/size=%dKB", turns, len(body)/1024), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if _, err := openAIResponsesRequestToAnthropic(body); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkConvertGatewayRequest 覆盖转换入口，包含 Request 结构体复制与字段改写。
func BenchmarkConvertGatewayRequest(b *testing.B) {
	anthropicBody := benchAnthropicRequest(8)
	openAIBody := benchOpenAIChatRequest(8)
	for _, tc := range []struct {
		name     string
		request  Request
		endpoint string
	}{
		{"anthropic_to_openai", Request{Protocol: AnthropicProtocol, Path: "/v1/messages", Body: anthropicBody}, OpenAIEndpoint},
		{"openai_to_anthropic", Request{Protocol: OpenAIProtocol, Path: "/v1/chat/completions", Body: openAIBody}, AnthropicEndpoint},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.request.Body)))
			for b.Loop() {
				if _, err := convertGatewayRequest(tc.request, tc.endpoint); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkDecodeEncodeJSONObject 分离出 JSON 编解码本身的开销，用来判断转换耗时里
// 有多少来自 encoding/json、多少来自字段改写逻辑。
func BenchmarkDecodeEncodeJSONObject(b *testing.B) {
	body := benchAnthropicRequest(8)
	b.Run("decode", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if _, err := decodeJSONObject(body); err != nil {
				b.Fatal(err)
			}
		}
	})
	object, err := decodeJSONObject(body)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := encodeJSONObject(object); err != nil {
				b.Fatal(err)
			}
		}
	})
}
