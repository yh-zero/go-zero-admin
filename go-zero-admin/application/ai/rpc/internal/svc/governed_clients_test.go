package svc

import (
	"testing"

	"go-zero-admin/application/ai/rpc/internal/config"
)

func TestProviderClientsRequireUsageHook(t *testing.T) {
	ai := config.ConfigAI{
		Enabled: true, Provider: "qwen", QwenKey: "test", Model: "chat-test",
		BaseURL: "http://127.0.0.1:1", TimeoutSeconds: 10,
		EmbeddingProvider: "qwen", EmbeddingModel: "embed-test", EmbeddingDimensions: 3,
		EmbeddingBaseURL: "http://127.0.0.1:1",
	}
	if newLLMClient(ai, nil) != nil || newEmbedder(ai, nil) != nil {
		t.Fatal("缺少用量治理时不得创建供应商客户端")
	}
	hook := NewUsageGovernor(nil, nil)
	if newLLMClient(ai, hook) == nil || newEmbedder(ai, hook) == nil {
		t.Fatal("有效配置和治理钩子应完成客户端装配")
	}
}
