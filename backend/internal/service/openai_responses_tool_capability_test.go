//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
)

func TestOpenAIRequestRequiresResponsesForToolCalls(t *testing.T) {
	responsesWithTools := []byte(`{"model":"gpt-6.1-sol","input":"hi","tools":[{"type":"function","name":"exec"}]}`)
	responsesWithAdditionalTools := []byte(`{"model":"gpt-6.1-sol","input":[{"type":"message","role":"user","content":"hi"},{"type":"additional_tools","tools":[{"type":"function","name":"exec"}]}]}`)
	responsesWithoutTools := []byte(`{"model":"gpt-6.1-sol","input":"hi"}`)
	chatWithTools := []byte(`{"model":"gpt-6.1-sol","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"exec"}}]}`)
	chatWithFunctions := []byte(`{"model":"gpt-6.1-sol","messages":[{"role":"user","content":"hi"}],"functions":[{"name":"exec"}]}`)
	chatGPT6SolReasoning := []byte(`{"model":"gpt-6-sol","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"exec"}}]}`)
	chatGPT6SolNone := []byte(`{"model":"gpt-6-sol","reasoning_effort":"none","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"exec"}}]}`)
	messagesWithTools := []byte(`{"model":"gpt-6.1-sol","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"exec","input_schema":{"type":"object"}}]}`)
	messagesWithoutTools := []byte(`{"model":"gpt-6.1-sol","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`)

	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolResponses, "gpt-6.1-sol", responsesWithTools))
	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolResponses, "gpt-6.1-sol", responsesWithAdditionalTools))
	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolResponses, "gpt-6.1-terra", responsesWithTools))
	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolResponses, "gpt-6.2-sol", responsesWithTools))
	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolResponses, "gpt-6.2-astra", responsesWithTools))
	require.False(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolResponses, "gpt-6.1-sol", responsesWithoutTools))
	require.False(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolResponses, "gpt-5.4", responsesWithTools))

	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolChatCompletions, "gpt-6.1-sol", chatWithTools))
	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolChatCompletions, "gpt-6.1-sol", chatWithFunctions))
	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolChatCompletions, "gpt-6-sol", chatGPT6SolReasoning))
	require.False(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolChatCompletions, "gpt-6-sol", chatGPT6SolNone))

	require.True(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolAnthropic, "gpt-6.1-sol", messagesWithTools))
	require.False(t, OpenAIRequestRequiresResponsesForToolCalls(APIProtocolAnthropic, "gpt-6.1-sol", messagesWithoutTools))
}

func TestOpenAIGatewayService_AccountChatOnlyToolCallError(t *testing.T) {
	svc := &OpenAIGatewayService{}
	ctx := context.Background()

	responsesToolsBody := []byte(`{"model":"alias","input":"hi","tools":[{"type":"function","name":"exec"}]}`)
	responsesAdditionalToolsBody := []byte(`{"model":"gpt-6.1-sol","input":[{"type":"additional_tools","tools":[{"type":"function","name":"exec"}]}]}`)
	responsesNoToolsBody := []byte(`{"model":"gpt-6.1-sol","input":"hi"}`)
	chatToolsBody := []byte(`{"model":"alias","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"exec"}}]}`)
	messagesToolsBody := []byte(`{"model":"alias","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"exec","input_schema":{"type":"object"}}]}`)

	ccOnlyAliasAccount := &Account{
		ID:       10,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"model_mapping": map[string]any{"alias": "gpt-6.1-sol"},
		},
		Extra: map[string]any{
			openai_compat.ExtraKeyResponsesSupported: false,
		},
	}
	forceChatAccount := &Account{
		ID:       11,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Extra: map[string]any{
			openai_compat.ExtraKeyResponsesMode: string(openai_compat.ResponsesSupportModeForceChatCompletions),
		},
	}
	responsesAPIKeyAccount := &Account{
		ID:       12,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"model_mapping": map[string]any{"alias": "gpt-6.1-sol"},
		},
		Extra: map[string]any{
			openai_compat.ExtraKeyResponsesSupported: true,
		},
	}
	oauthAccount := &Account{
		ID:       13,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"model_mapping": map[string]any{"alias": "gpt-6.1-sol"},
		},
	}

	require.Equal(t,
		"gpt-6.1-sol requires Responses for tool calls; this account only supports Chat Completions",
		svc.AccountChatOnlyToolCallError(ctx, ccOnlyAliasAccount, APIProtocolResponses, "alias", "", responsesToolsBody),
	)
	require.Equal(t,
		"gpt-6.1-sol requires Responses for tool calls; this account only supports Chat Completions",
		svc.AccountChatOnlyToolCallError(ctx, forceChatAccount, APIProtocolResponses, "gpt-6.1-sol", "", responsesAdditionalToolsBody),
	)
	require.Equal(t,
		"gpt-6.1-sol requires Responses for tool calls; this account only supports Chat Completions",
		svc.AccountChatOnlyToolCallError(ctx, ccOnlyAliasAccount, APIProtocolChatCompletions, "alias", "", chatToolsBody),
	)
	require.Equal(t,
		"gpt-6.1-sol requires Responses for tool calls; this account only supports Chat Completions",
		svc.AccountChatOnlyToolCallError(ctx, ccOnlyAliasAccount, APIProtocolAnthropic, "alias", "", messagesToolsBody),
	)

	require.Empty(t, svc.AccountChatOnlyToolCallError(ctx, forceChatAccount, APIProtocolResponses, "gpt-6.1-sol", "", responsesNoToolsBody))
	require.Empty(t, svc.AccountChatOnlyToolCallError(ctx, responsesAPIKeyAccount, APIProtocolResponses, "alias", "", responsesToolsBody))
	require.Empty(t, svc.AccountChatOnlyToolCallError(ctx, oauthAccount, APIProtocolResponses, "alias", "", responsesToolsBody))
	require.Empty(t, svc.AccountChatOnlyToolCallError(ctx, &Account{ID: 14, Platform: PlatformGrok, Type: AccountTypeAPIKey}, APIProtocolResponses, "gpt-6.1-sol", "", responsesAdditionalToolsBody))
}
