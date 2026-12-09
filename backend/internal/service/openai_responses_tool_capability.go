package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
)

// OpenAIResponsesBodyHasTools reports whether a Responses API request body
// declares any client-executable tools either in the top-level tools array or
// via a Codex input additional_tools item.
func OpenAIResponsesBodyHasTools(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	if tools := gjson.GetBytes(body, "tools"); tools.IsArray() && len(tools.Array()) > 0 {
		return true
	}
	input := gjson.GetBytes(body, "input")
	if !input.IsArray() {
		return false
	}
	hasAdditionalTools := false
	input.ForEach(func(_, item gjson.Result) bool {
		if item.Get("type").String() != "additional_tools" {
			return true
		}
		if additional := item.Get("tools"); additional.IsArray() && len(additional.Array()) > 0 {
			hasAdditionalTools = true
			return false
		}
		return true
	})
	return hasAdditionalTools
}

// OpenAIChatBodyHasTools reports whether a Chat Completions request body
// declares tools/functions (including Responses-shaped Cursor payloads).
func OpenAIChatBodyHasTools(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	if tools := gjson.GetBytes(body, "tools"); tools.IsArray() && len(tools.Array()) > 0 {
		return true
	}
	if functions := gjson.GetBytes(body, "functions"); functions.IsArray() && len(functions.Array()) > 0 {
		return true
	}
	if !gjson.GetBytes(body, "messages").Exists() && gjson.GetBytes(body, "input").Exists() {
		return OpenAIResponsesBodyHasTools(body)
	}
	return false
}

// OpenAIMessagesBodyHasTools reports whether an Anthropic Messages request body
// declares any tools.
func OpenAIMessagesBodyHasTools(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	tools := gjson.GetBytes(body, "tools")
	return tools.IsArray() && len(tools.Array()) > 0
}

// OpenAIRequestRequiresResponsesForToolCalls reports whether a request
// targeting model (before account-level model_mapping) carries tools that
// cannot be served by a Chat-Completions-only upstream.
func OpenAIRequestRequiresResponsesForToolCalls(inbound, model string, body []byte) bool {
	model = strings.TrimSpace(model)
	if model == "" {
		return false
	}
	switch inbound {
	case APIProtocolResponses:
		return openai.RequiresResponsesForToolCalls(model) && OpenAIResponsesBodyHasTools(body)
	case APIProtocolChatCompletions:
		if !OpenAIChatBodyHasTools(body) {
			return false
		}
		if openai.RequiresResponsesForToolCalls(model) {
			return true
		}
		return openai.IsGPT6SolOrLunaModelSpelling(model) && gjson.GetBytes(body, "reasoning_effort").String() != "none"
	case APIProtocolAnthropic:
		return openai.RequiresResponsesForToolCalls(model) && OpenAIMessagesBodyHasTools(body)
	default:
		return false
	}
}

// AccountChatOnlyToolCallError returns a client-facing error message when
// account would forward the request through raw Chat Completions even though
// the account's resolved upstream model requires Responses for tool calls.
// Returning non-empty lets gateway handlers skip incompatible accounts in mixed
// pools (for example when account-level model_mapping remaps an alias to
// gpt-6.1-sol) and surface the exact error if no Responses-capable account
// remains.
func (s *OpenAIGatewayService) AccountChatOnlyToolCallError(
	ctx context.Context,
	account *Account,
	inbound string,
	forwardModel string,
	defaultMappedModel string,
	body []byte,
) string {
	if account == nil || account.Platform == PlatformGrok {
		return ""
	}
	inboundForRouting := inbound
	if inbound == APIProtocolChatCompletions && !gjson.GetBytes(body, "messages").Exists() && gjson.GetBytes(body, "input").Exists() {
		inboundForRouting = APIProtocolResponses
	}
	routingModel := upstreamRoutingModel(account, body, defaultMappedModel)
	var protocol string
	if s != nil {
		protocol = s.resolveUpstreamProtocolFor(ctx, account, inboundForRouting, routingModel)
	} else {
		protocol = resolveUpstreamProtocol(account, inboundForRouting, routingModel, nil)
	}
	if protocol != APIProtocolChatCompletions {
		return ""
	}

	resolvedSourceModel := strings.TrimSpace(forwardModel)
	if inbound == APIProtocolAnthropic {
		if normalized := NormalizeOpenAICompatRequestedModel(resolvedSourceModel); normalized != "" {
			resolvedSourceModel = normalized
		}
	}
	billingModel := resolveOpenAIForwardModel(account, resolvedSourceModel, defaultMappedModel)
	upstreamModel := normalizeOpenAIModelForUpstream(account, billingModel)
	if upstreamModel == "" {
		return ""
	}

	switch inbound {
	case APIProtocolResponses:
		if openai.RequiresResponsesForToolCalls(upstreamModel) && OpenAIResponsesBodyHasTools(body) {
			return fmt.Sprintf("%s requires Responses for tool calls; this account only supports Chat Completions", normalizeKnownOpenAICodexModel(upstreamModel))
		}
	case APIProtocolChatCompletions:
		if !OpenAIChatBodyHasTools(body) {
			return ""
		}
		if openai.RequiresResponsesForToolCalls(upstreamModel) {
			return fmt.Sprintf("%s requires Responses for tool calls; this account only supports Chat Completions", normalizeKnownOpenAICodexModel(upstreamModel))
		}
		if openai.IsGPT6SolOrLunaModelSpelling(upstreamModel) && gjson.GetBytes(body, "reasoning_effort").String() != "none" {
			return fmt.Sprintf("%s requires Responses for tool calls with reasoning; this account only supports Chat Completions. Use reasoning_effort=none or a Responses-capable account", upstreamModel)
		}
	case APIProtocolAnthropic:
		if openai.RequiresResponsesForToolCalls(upstreamModel) && OpenAIMessagesBodyHasTools(body) {
			return fmt.Sprintf("%s requires Responses for tool calls; this account only supports Chat Completions", normalizeKnownOpenAICodexModel(upstreamModel))
		}
	}
	return ""
}
