package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strconv"

	"github.com/zentrola/zentrola/internal/application/gateway"
	knowledgeapp "github.com/zentrola/zentrola/internal/application/knowledge"
)

// 知识库每批向量化的切块数不能超过网关内部向量化的上限。
var _ [gateway.MaxEmbedInputs - knowledgeapp.MaxEmbedBatch]struct{}

// 知识库送去重排的候选数不能超过网关内部重排序的上限。
var _ [gateway.MaxRerankDocuments - knowledgeapp.MaxRerankCandidates]struct{}

// knowledgeEmbedder 把知识库的向量化请求转交网关内部接口：沿用凭证、代理与熔断，用量记在知识库名下。
type knowledgeEmbedder struct{ gateway *gateway.Service }

type knowledgeReranker struct{ gateway *gateway.Service }

func (r knowledgeReranker) Rerank(ctx context.Context, modelID, knowledgeBaseID int64, query string, documents []string) ([]knowledgeapp.RerankResult, error) {
	items, err := r.gateway.Rerank(ctx, gateway.RerankRequest{
		ModelID: modelID, KnowledgeBaseID: knowledgeBaseID, Query: query, Documents: documents,
	})
	if err != nil {
		return nil, err
	}
	result := make([]knowledgeapp.RerankResult, len(items))
	for index, item := range items {
		result[index] = knowledgeapp.RerankResult{Index: item.Index, Score: item.Score}
	}
	return result, nil
}

func (e knowledgeEmbedder) Embed(ctx context.Context, input knowledgeapp.EmbedInput) ([][]float32, error) {
	result, err := e.gateway.Embed(ctx, gateway.EmbedRequest{
		ModelID: input.ModelID, Inputs: input.Inputs, Dimensions: input.Dimensions, KnowledgeBaseID: input.KnowledgeBaseID,
	})
	if err != nil {
		if errors.Is(err, gateway.ErrEmbedRejected) {
			return nil, &knowledgeapp.EmbedError{Message: "向量化失败：" + gateway.ErrEmbedRejected.Code, Err: knowledgeapp.ErrEmbedInputRejected}
		}
		var failure *gateway.Failure
		if errors.As(err, &failure) {
			return nil, &knowledgeapp.EmbedError{Message: "向量化失败：" + failure.Code, Err: err}
		}
		return nil, err
	}
	return result.Vectors, nil
}

// knowledgeWorkerOwner 生成写入 locked_by 的实例标识：主机名、进程号与随机后缀，多实例与重启后都不重复。
func knowledgeWorkerOwner() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "zentrola"
	}
	if len(host) > 64 {
		host = host[:64]
	}
	var random [4]byte
	_, _ = rand.Read(random[:])
	return host + ":" + strconv.Itoa(os.Getpid()) + ":" + hex.EncodeToString(random[:])
}
