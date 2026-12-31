package helper

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestOnlyTheClosingEventOfAStreamMarksItDelivered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, tc := range map[string]struct {
		write     func(c *gin.Context)
		delivered bool
	}{
		"chat chunk":         {func(c *gin.Context) { _ = StringData(c, "{}") }, false},
		"chat done":          {func(c *gin.Context) { Done(c) }, true},
		"claude delta":       {func(c *gin.Context) { ClaudeChunkData(c, dto.ClaudeResponse{Type: "message_delta"}, "{}") }, false},
		"claude stop":        {func(c *gin.Context) { ClaudeChunkData(c, dto.ClaudeResponse{Type: "message_stop"}, "{}") }, true},
		"claude stop, built": {func(c *gin.Context) { _ = ClaudeData(c, dto.ClaudeResponse{Type: "message_stop"}) }, true},
		"responses delta": {func(c *gin.Context) {
			_ = ResponseChunkData(c, dto.ResponsesStreamResponse{Type: "response.output_text.delta"}, "{}")
		}, false},
		"responses completed": {func(c *gin.Context) {
			_ = ResponseChunkData(c, dto.ResponsesStreamResponse{Type: "response.completed"}, "{}")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			tc.write(c)
			assert.Equal(t, tc.delivered, common.GetContextKeyBool(c, constant.ContextKeyStreamDelivered))
		})
	}
}
