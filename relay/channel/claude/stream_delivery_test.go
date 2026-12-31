package claude

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hangUpBefore cancels the request when text is about to be written, as a
// client that hangs up at that point does.
type hangUpBefore struct {
	gin.ResponseWriter
	text   string
	cancel context.CancelFunc
}

func (w *hangUpBefore) Write(p []byte) (int, error) {
	if w.text != "" && strings.Contains(string(p), w.text) {
		w.cancel()
	}
	return w.ResponseWriter.Write(p)
}

func (w *hangUpBefore) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

func TestClaudeStreamRecordsStopReasonAndDelivery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })

	const stopReason = `{"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":2}}`
	whole := []string{fallbackMessageStart, fallbackTextStart, fallbackTextDelta, stopReason, fallbackStop}
	for _, tc := range []struct {
		name      string
		format    types.RelayFormat
		events    []string
		hangUpAt  string
		reason    string
		delivered bool
	}{
		{"to the end", types.RelayFormatClaude, whole, "", "max_tokens", true},
		{"to the end, for a chat client", types.RelayFormatOpenAI, whole, "", "max_tokens", true},
		{"the upstream broke off", types.RelayFormatClaude, whole[:3], "", "", false},
		{"the client hung up before the last event", types.RelayFormatClaude, whole, "message_stop", "max_tokens", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)
			c.Writer = &hangUpBefore{ResponseWriter: c.Writer, text: tc.hangUpAt, cancel: cancel}
			info := &relaycommon.RelayInfo{
				OriginModelName: "claude-opus-5-5", RelayFormat: tc.format, IsStream: true, DisablePing: true,
				StartTime: time.Now(), ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-opus-5-5"},
			}
			body := "data: " + strings.Join(tc.events, "\n\ndata: ") + "\n\n"
			_, apiErr := ClaudeStreamHandler(c, &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, info)
			require.Nil(t, apiErr)
			assert.Equal(t, tc.reason, info.StreamStatus.StopReason())
			assert.Equal(t, tc.delivered, common.GetContextKeyBool(c, constant.ContextKeyStreamDelivered))
		})
	}
}
