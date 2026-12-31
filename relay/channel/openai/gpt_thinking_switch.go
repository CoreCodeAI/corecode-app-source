package openai

import (
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// dropGPTThinkingSwitch removes enable_thinking from a Responses request for a
// GPT model. It is Qwen's and GLM's switch, which clients also send to GPT:
// Chat upstreams ignore it there, and Responses answers 400, `Unsupported
// parameter: enable_thinking`.
func dropGPTThinkingSwitch(request *dto.OpenAIResponsesRequest) {
	if strings.HasPrefix(strings.ToLower(request.Model), "gpt-") {
		request.EnableThinking = nil
	}
}
