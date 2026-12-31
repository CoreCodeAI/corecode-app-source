package claudemessages

import (
	"slices"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/relaykit/dto"
	kitutil "github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
)

// An upstream names its block types. These bound what it can put into a log row.
const (
	maxOutputBlockTypes     = 16
	maxOutputBlockTypeBytes = 64
)

// ClaudeOutputCounts measures what a Claude response carried: the output tokens
// the upstream reported and how much content arrived. It holds counts and block
// types only, never any of the content. Billing does not read it.
//
// No content block, blocks that stayed empty, and blocks with content are three
// different answers: ContentBlocks is zero in the first, and every character
// count is zero in the second.
type ClaudeOutputCounts struct {
	// OpeningOutputTokens is the count in message_start, and FinalOutputTokens
	// the last one reported. Each is nil when the upstream sent no usage there.
	OpeningOutputTokens *int `json:"opening_output_tokens,omitempty"`
	FinalOutputTokens   *int `json:"final_output_tokens,omitempty"`

	ContentBlocks int      `json:"content_blocks"`
	BlockTypes    []string `json:"block_types,omitempty"`

	TextChars      int `json:"text_chars"`
	ThinkingChars  int `json:"thinking_chars"`
	ToolInputChars int `json:"tool_input_chars"`
	// SealedThinkingChars counts signatures and redacted thinking. Thinking the
	// model did but does not show arrives only as these.
	SealedThinkingChars int `json:"sealed_thinking_chars"`
}

// ObserveEvent counts one event of a stream.
func (o *ClaudeOutputCounts) ObserveEvent(event *dto.ClaudeResponse) {
	switch event.Type {
	case "message_start":
		if event.Message != nil && event.Message.Usage != nil {
			o.OpeningOutputTokens = kitutil.GetPointer(event.Message.Usage.OutputTokens)
		}
	case "content_block_start":
		o.addBlock(event.ContentBlock)
	case "content_block_delta":
		o.addContent(event.Delta)
	case "message_delta":
		if event.Usage != nil {
			o.FinalOutputTokens = kitutil.GetPointer(event.Usage.OutputTokens)
		}
	}
}

// ObserveMessage counts a whole response that was not streamed.
func (o *ClaudeOutputCounts) ObserveMessage(message *dto.ClaudeResponse) {
	if message.Usage != nil {
		o.FinalOutputTokens = kitutil.GetPointer(message.Usage.OutputTokens)
	}
	for i := range message.Content {
		o.addBlock(&message.Content[i])
	}
}

func (o *ClaudeOutputCounts) addBlock(block *dto.ClaudeMediaMessage) {
	o.ContentBlocks++
	if block == nil {
		return
	}
	blockType := block.Type[:min(len(block.Type), maxOutputBlockTypeBytes)]
	if blockType != "" && len(o.BlockTypes) < maxOutputBlockTypes && !slices.Contains(o.BlockTypes, blockType) {
		o.BlockTypes = append(o.BlockTypes, blockType)
	}
	o.addContent(block)
	// A streamed tool call opens with an empty input and sends it in deltas.
	if input, ok := block.Input.(map[string]any); block.Input != nil && (!ok || len(input) > 0) {
		if data, err := kitutil.Marshal(block.Input); err == nil {
			o.ToolInputChars += utf8.RuneCount(data)
		}
	}
}

func (o *ClaudeOutputCounts) addContent(part *dto.ClaudeMediaMessage) {
	if part == nil {
		return
	}
	if part.Text != nil {
		o.TextChars += utf8.RuneCountInString(*part.Text)
	}
	if part.Thinking != nil {
		o.ThinkingChars += utf8.RuneCountInString(*part.Thinking)
	}
	if part.PartialJson != nil {
		o.ToolInputChars += utf8.RuneCountInString(*part.PartialJson)
	}
	o.SealedThinkingChars += utf8.RuneCountInString(part.Signature) + utf8.RuneCountInString(part.Data)
}
