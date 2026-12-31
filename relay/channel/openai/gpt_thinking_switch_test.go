package openai

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesRequestDropsEnableThinkingForGPTOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name  string
		model string
		value string
		chat  bool
		kept  bool
	}{
		{"chat off", "gpt-6.3-astra", "false", true, false},
		{"chat on", "gpt-6.3-astra", "true", true, false},
		{"chat with an effort suffix", "gpt-6.2-sol-high", "false", true, false},
		{"native responses", "gpt-6.3-astra", "false", false, false},
		{"glm chat", "glm-5.3", "false", true, true},
		{"glm native responses", "glm-5.3", "true", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/", nil)
			info := &relaycommon.RelayInfo{
				OriginModelName: tt.model,
				RelayFormat:     types.RelayFormatOpenAIResponses,
				ChannelMeta:     &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, UpstreamModelName: tt.model},
			}

			var request dto.OpenAIResponsesRequest
			if tt.chat {
				info.RelayFormat = types.RelayFormatOpenAI
				var chat dto.GeneralOpenAIRequest
				require.NoError(t, common.UnmarshalJsonStr(`{"model":"`+tt.model+`","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"low","enable_thinking":`+tt.value+`}`, &chat))
				result, err := service.ConvertRequest(c, info, types.RelayFormatOpenAIResponses, &chat)
				require.NoError(t, err)
				request = *result.Value.(*dto.OpenAIResponsesRequest)
			} else {
				require.NoError(t, common.UnmarshalJsonStr(`{"model":"`+tt.model+`","input":"hi","reasoning":{"effort":"low"},"enable_thinking":`+tt.value+`}`, &request))
			}

			converted, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(c, info, request)
			require.NoError(t, err)
			encoded, err := common.Marshal(converted)
			require.NoError(t, err)
			var sent map[string]any
			require.NoError(t, common.Unmarshal(encoded, &sent))

			if tt.kept {
				assert.Equal(t, tt.value == "true", sent["enable_thinking"])
			} else {
				assert.NotContains(t, sent, "enable_thinking")
			}
			assert.NotEmpty(t, sent["reasoning"], "the effort the client asked for is kept")
		})
	}
}
