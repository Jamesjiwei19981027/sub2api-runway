package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIResponsesToolCallsRequiredCapability(t *testing.T) {
	codexToolsBody := []byte(`{"model":"gpt-6.1-sol","input":[{"type":"additional_tools","tools":[{"type":"function","name":"exec"}]}]}`)
	noToolsBody := []byte(`{"model":"gpt-6.1-sol","input":"hello"}`)

	require.Equal(t,
		service.OpenAIEndpointCapabilityResponses,
		openAIResponsesRequiredCapabilityForRequest(
			false,
			service.OpenAIRequestRequiresResponsesForToolCalls(service.APIProtocolResponses, "gpt-6.1-sol", codexToolsBody),
			service.PlatformOpenAI,
		),
	)
	require.Equal(t,
		service.OpenAIEndpointCapabilityChatCompletions,
		openAIResponsesRequiredCapabilityForRequest(
			false,
			service.OpenAIRequestRequiresResponsesForToolCalls(service.APIProtocolResponses, "gpt-6.1-sol", noToolsBody),
			service.PlatformOpenAI,
		),
	)
	require.Equal(t,
		service.OpenAIEndpointCapabilityChatCompletions,
		openAIResponsesRequiredCapabilityForRequest(
			false,
			service.OpenAIRequestRequiresResponsesForToolCalls(service.APIProtocolResponses, "gpt-6.1-sol", codexToolsBody),
			service.PlatformGrok,
		),
	)
}

func TestHandleFailoverExhausted_ResponsesToolCallsUnsupported(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &OpenAIGatewayHandler{}
	failoverErr := &service.UpstreamFailoverError{
		StatusCode:       http.StatusBadRequest,
		Reason:           service.OpenAIResponsesToolCallsUnsupportedReason,
		ClientStatusCode: http.StatusBadRequest,
		ClientMessage:    "gpt-6.1-sol requires Responses for tool calls; this account only supports Chat Completions",
	}

	t.Run("openai_format", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		h.handleFailoverExhausted(c, failoverErr, false)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Equal(t, "invalid_request_error", gjson.Get(rec.Body.String(), "error.type").String())
		require.Equal(t, failoverErr.ClientMessage, gjson.Get(rec.Body.String(), "error.message").String())
	})

	t.Run("anthropic_format", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		h.handleAnthropicFailoverExhausted(c, failoverErr, false)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Equal(t, "invalid_request_error", gjson.Get(rec.Body.String(), "error.type").String())
		require.Equal(t, failoverErr.ClientMessage, gjson.Get(rec.Body.String(), "error.message").String())
	})
}
