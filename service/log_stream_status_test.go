package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestStreamStatusLogsStopReasonAndDelivery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logged := func(prepare func(c *gin.Context, status *relaycommon.StreamStatus)) string {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		status := relaycommon.NewStreamStatus()
		status.SetEndReason(relaycommon.StreamEndReasonEOF, nil)
		prepare(c, status)
		other := model.NewLogOther()
		appendStreamStatus(c, &relaycommon.RelayInfo{IsStream: true, StreamStatus: status}, other)
		return other.JSONString()
	}

	assert.JSONEq(t, `{"stream_status":{"status":"ok","end_reason":"eof"}}`,
		logged(func(*gin.Context, *relaycommon.StreamStatus) {}))
	assert.JSONEq(t, `{"stream_status":{"status":"ok","end_reason":"eof","response_status":"completed","stop_reason":"end_turn","delivered":true,"client_stalled":true}}`,
		logged(func(c *gin.Context, status *relaycommon.StreamStatus) {
			status.SetStopReason("end_turn")
			status.MarkCompleted()
			status.MarkClientStalled()
			common.SetContextKey(c, constant.ContextKeyStreamDelivered, true)
		}))
	assert.Contains(t, logged(func(_ *gin.Context, status *relaycommon.StreamStatus) { status.MarkIncomplete("max_output_tokens") }),
		`"stop_reason":"max_output_tokens"`)
}
