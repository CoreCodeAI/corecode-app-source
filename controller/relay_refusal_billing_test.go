package controller

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	unbilledRefusalMessage = "The model declined this request before any output, so nothing was charged"
	// 1000 input tokens at ratio 5, then the same with 10 output tokens counted
	// five times.
	refusedInputQuota   = 5000
	refusedPartwayQuota = 5250
)

// Anthropic bills a refusal before any output only in some categories, and one
// partway through in every category. The customer pays by the same rule.
func TestRelayChargesARefusalTheWayAnthropicBillsIt(t *testing.T) {
	for _, test := range []struct {
		category string
		partway  bool
		quota    int
	}{
		{category: "cyber"},
		{category: "cryptanalysis"},
		{category: "general_harms"},
		{category: ""},
		{category: "bio", quota: refusedInputQuota},
		{category: "frontier_llm", quota: refusedInputQuota},
		{category: "reasoning_extraction", quota: refusedInputQuota},
		{category: "a_category_added_later", quota: refusedInputQuota},
		{category: "cyber", partway: true, quota: refusedPartwayQuota},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("category=%s/partway=%t/stream=%t", test.category, test.partway, stream), func(t *testing.T) {
				r := newRefusalRelay(t, 0)
				operation_setting.GetRefusalFallbackSetting().Enabled = false
				r.refuse[opus55], r.partway = test.category, test.partway
				response, calls := r.send("a request it declines", stream)

				assert.Equal(t, []string{"pool:" + opus55}, calls)
				assert.Contains(t, response.Body.String(), `"stop_reason":"refusal"`, "the customer receives the refusal")
				r.refundedTo(test.quota, "the reservation settles to the charge")
				log, other := r.consumeLog()
				assert.Equal(t, test.quota, log.Quota)
				assert.Equal(t, 1000, log.PromptTokens, "the log keeps the usage the upstream reported")
				assert.Equal(t, true, other["upstream_refusal"])
				if test.quota == 0 {
					assert.Contains(t, log.Content, unbilledRefusalMessage)
				} else {
					assert.NotContains(t, log.Content, unbilledRefusalMessage)
				}
			})
		}
	}
}

func TestRelayChargesEveryRefusalWhenNoCategoryIsUnbilled(t *testing.T) {
	setting := operation_setting.GetRefusalBillingSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.UnbilledCategories = ""

	r := newRefusalRelay(t, 0)
	r.refuse[opus55] = "general_harms"
	r.send("a request it declines", true)
	r.refundedTo(refusedInputQuota, "the input is charged")
}

// The log of a refusal says how much output came before it, so a charge can be
// checked. Only administrators see that, none of the content is kept, and the
// charge does not depend on it.
func TestRelayLogsHowMuchOutputARefusalCarried(t *testing.T) {
	const (
		blockStop = `{"type":"content_block_stop","index":0}`
		prompt    = "PROMPT-SECRET"
	)
	delta := func(content string) string {
		return `{"type":"content_block_delta","index":0,"delta":{` + content + `}}`
	}
	start := func(block string) string {
		return `{"type":"content_block_start","index":0,"content_block":` + block + `}`
	}
	for _, test := range []struct {
		name   string
		reply  refusalReply
		stream bool
		quota  int
		want   string
	}{
		{
			name: "stream, no block", stream: true,
			want: `{"opening_output_tokens":1,"final_output_tokens":0,"content_blocks":0,"text_chars":0,"thinking_chars":0,"tool_input_chars":0,"sealed_thinking_chars":0}`,
		},
		{
			name: "stream, no block and the opening count again", stream: true, reply: refusalReply{output: 1},
			want: `{"opening_output_tokens":1,"final_output_tokens":1,"content_blocks":0,"text_chars":0,"thinking_chars":0,"tool_input_chars":0,"sealed_thinking_chars":0}`,
		},
		{
			name: "stream, empty block", stream: true, quota: 5025,
			reply: refusalReply{events: []string{start(`{"type":"thinking","thinking":"","signature":""}`), blockStop}},
			want:  `{"opening_output_tokens":1,"final_output_tokens":0,"content_blocks":1,"block_types":["thinking"],"text_chars":0,"thinking_chars":0,"tool_input_chars":0,"sealed_thinking_chars":0}`,
		},
		{
			name: "stream, thinking and text under a count of one", stream: true, quota: 5025,
			reply: refusalReply{output: 1, events: []string{
				start(`{"type":"thinking","thinking":""}`), delta(`"type":"thinking_delta","thinking":"THOUGHT-SECRET"`), delta(`"type":"signature_delta","signature":"SEAL-SECRET"`), blockStop,
				start(`{"type":"text","text":""}`), delta(`"type":"text_delta","text":"TEXT-SECRET"`), delta(`"type":"text_delta","text":"正文"`), blockStop,
			}},
			want: `{"opening_output_tokens":1,"final_output_tokens":1,"content_blocks":2,"block_types":["thinking","text"],"text_chars":13,"thinking_chars":14,"tool_input_chars":0,"sealed_thinking_chars":11}`,
		},
		{
			name: "stream, tool call", stream: true, quota: refusedPartwayQuota,
			reply: refusalReply{output: 10, events: []string{
				start(`{"type":"tool_use","id":"toolu","name":"TOOL-SECRET","input":{}}`), delta(`"type":"input_json_delta","partial_json":"{\"q\":\"INPUT-SECRET\"}"`), blockStop,
			}},
			want: `{"opening_output_tokens":1,"final_output_tokens":10,"content_blocks":1,"block_types":["tool_use"],"text_chars":0,"thinking_chars":0,"tool_input_chars":20,"sealed_thinking_chars":0}`,
		},
		{
			name: "whole, no block", reply: refusalReply{content: `[]`},
			want: `{"final_output_tokens":0,"content_blocks":0,"text_chars":0,"thinking_chars":0,"tool_input_chars":0,"sealed_thinking_chars":0}`,
		},
		{
			name: "whole, empty block under a count of one", quota: 5025,
			reply: refusalReply{content: `[{"type":"text","text":""}]`, output: 1},
			want:  `{"final_output_tokens":1,"content_blocks":1,"block_types":["text"],"text_chars":0,"thinking_chars":0,"tool_input_chars":0,"sealed_thinking_chars":0}`,
		},
		{
			name: "whole, every kind of content", quota: refusedPartwayQuota,
			reply: refusalReply{output: 10, content: `[{"type":"redacted_thinking","data":"SEAL-SECRET"},{"type":"thinking","thinking":"THOUGHT-SECRET","signature":""},` +
				`{"type":"text","text":"TEXT-SECRET"},{"type":"text","text":"TEXT-SECRET"},{"type":"tool_use","id":"toolu","name":"TOOL-SECRET","input":{"q":"INPUT-SECRET"}}]`},
			want: `{"final_output_tokens":10,"content_blocks":5,"block_types":["redacted_thinking","thinking","text","tool_use"],"text_chars":22,"thinking_chars":14,"tool_input_chars":20,"sealed_thinking_chars":11}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newRefusalRelay(t, 0)
			operation_setting.GetRefusalFallbackSetting().Enabled = false
			r.refuse[opus55], r.reply = "cyber", &test.reply
			response, _ := r.send(prompt, test.stream)
			assert.Contains(t, response.Body.String(), `"stop_reason":"refusal"`, "the customer receives the refusal")

			r.refundedTo(test.quota, "the charge is what it was before the counts")
			log, other := r.consumeLog()
			assert.Equal(t, test.quota, log.Quota)
			admin, ok := other["admin_info"].(map[string]any)
			require.True(t, ok)
			got, err := common.Marshal(admin["upstream_refusal_output"])
			require.NoError(t, err)
			assert.JSONEq(t, test.want, string(got))
			assert.NotContains(t, log.Other+log.Content, "SECRET", "no part of the prompt or the output is kept")
			assert.NotContains(t, log.Other+log.Content, "正文")

			own, err := model.GetLogByTokenId(log.TokenId)
			require.NoError(t, err)
			require.NotEmpty(t, own)
			assert.Contains(t, own[0].Other, `"upstream_refusal":true`)
			assert.NotContains(t, own[0].Other, "upstream_refusal_output", "customers do not see the counts")
		})
	}
}

func TestRelayLogsNoOutputCountsForAnAnswer(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			r := newRefusalRelay(t, 0)
			r.send("a request it answers", stream)
			r.refundedTo(refusedPartwayQuota, "an answer is charged as before")
			log, _ := r.consumeLog()
			assert.Equal(t, refusedPartwayQuota, log.Quota)
			assert.NotContains(t, log.Other, "upstream_refusal")
		})
	}
}
