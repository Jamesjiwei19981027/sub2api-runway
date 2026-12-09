package admin

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
)

func TestShouldRescheduleOpenAIResponsesProbeOnExtraUpdate(t *testing.T) {
	require.False(t, shouldRescheduleOpenAIResponsesProbeOnExtraUpdate(nil))
	require.False(t, shouldRescheduleOpenAIResponsesProbeOnExtraUpdate(map[string]any{"other": true}))
	require.False(t, shouldRescheduleOpenAIResponsesProbeOnExtraUpdate(map[string]any{
		openai_compat.ExtraKeyResponsesMode: string(openai_compat.ResponsesSupportModeForceResponses),
	}))
	require.False(t, shouldRescheduleOpenAIResponsesProbeOnExtraUpdate(map[string]any{
		openai_compat.ExtraKeyResponsesMode: string(openai_compat.ResponsesSupportModeForceChatCompletions),
	}))
	require.True(t, shouldRescheduleOpenAIResponsesProbeOnExtraUpdate(map[string]any{
		openai_compat.ExtraKeyResponsesMode: string(openai_compat.ResponsesSupportModeAuto),
	}))
	require.True(t, shouldRescheduleOpenAIResponsesProbeOnExtraUpdate(map[string]any{
		openai_compat.ExtraKeyResponsesMode: "",
	}))
	require.True(t, shouldRescheduleOpenAIResponsesProbeOnExtraUpdate(map[string]any{
		openai_compat.ExtraKeyResponsesMode: nil,
	}))
}
