package relay

import (
	"net/http"
	"strings"

	appcommon "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/types"
)

func getRequiredSystemPromptPrefixes() []string {
	raw := strings.TrimSpace(appcommon.SystemPromptPrefix)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "|")
	prefixes := make([]string, 0, len(parts))
	for _, part := range parts {
		prefix := strings.TrimSpace(part)
		if prefix != "" {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

func shouldValidateSystemPromptPrefix() bool {
	return len(getRequiredSystemPromptPrefixes()) > 0
}

func newSystemPromptPolicyError(format string) *types.NewAPIError {
	return types.WithOpenAIError(types.OpenAIError{
		Message: "仅适合Openclaw使用。",
		Type:    "invalid_request_error",
		Code:    string(types.ErrorCodeInvalidRequest),
	}, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
}

func hasRequiredSystemPromptPrefix(text string) bool {
	trimmedText := strings.TrimSpace(text)
	for _, prefix := range getRequiredSystemPromptPrefixes() {
		if strings.HasPrefix(trimmedText, prefix) {
			return true
		}
	}
	return false
}

func validateOpenAISystemPromptPrefix(request *dto.GeneralOpenAIRequest) *types.NewAPIError {
	if request == nil || !shouldValidateSystemPromptPrefix() {
		return nil
	}

	systemRole := request.GetSystemRoleName()
	for i := range request.Messages {
		if request.Messages[i].Role != systemRole {
			continue
		}
		if request.Messages[i].IsStringContent() {
			if hasRequiredSystemPromptPrefix(request.Messages[i].StringContent()) {
				return nil
			}
			return newSystemPromptPolicyError("openai-chat")
		}
		contents := request.Messages[i].ParseContent()
		if len(contents) == 0 {
			return newSystemPromptPolicyError("openai-chat")
		}
		for j := range contents {
			if contents[j].Type != dto.ContentTypeText {
				continue
			}
			if hasRequiredSystemPromptPrefix(contents[j].Text) {
				return nil
			}
			return newSystemPromptPolicyError("openai-chat")
		}
		return newSystemPromptPolicyError("openai-chat")
	}

	return newSystemPromptPolicyError("openai-chat")
}

func validateClaudeSystemPromptPrefix(request *dto.ClaudeRequest) *types.NewAPIError {
	if request == nil || !shouldValidateSystemPromptPrefix() {
		return nil
	}

	if request.System == nil {
		return newSystemPromptPolicyError("claude")
	}

	if request.IsStringSystem() {
		if hasRequiredSystemPromptPrefix(request.GetStringSystem()) {
			return nil
		}
		return newSystemPromptPolicyError("claude")
	}

	systemContents := request.ParseSystem()
	if len(systemContents) == 0 {
		return newSystemPromptPolicyError("claude")
	}
	for i := range systemContents {
		if systemContents[i].Type != dto.ContentTypeText {
			continue
		}
		if hasRequiredSystemPromptPrefix(systemContents[i].GetText()) {
			return nil
		}
		return newSystemPromptPolicyError("claude")
	}
	return newSystemPromptPolicyError("claude")
}

func validateGeminiSystemPromptPrefix(request *dto.GeminiChatRequest) *types.NewAPIError {
	if request == nil || !shouldValidateSystemPromptPrefix() {
		return nil
	}

	if request.SystemInstructions == nil {
		return newSystemPromptPolicyError("gemini")
	}

	if len(request.SystemInstructions.Parts) == 0 {
		return newSystemPromptPolicyError("gemini")
	}

	for i := range request.SystemInstructions.Parts {
		if request.SystemInstructions.Parts[i].Text == "" {
			continue
		}
		if hasRequiredSystemPromptPrefix(request.SystemInstructions.Parts[i].Text) {
			return nil
		}
		return newSystemPromptPolicyError("gemini")
	}

	return newSystemPromptPolicyError("gemini")
}

func validateResponsesSystemPromptPrefix(request *dto.OpenAIResponsesRequest) *types.NewAPIError {
	if request == nil || !shouldValidateSystemPromptPrefix() {
		return nil
	}

	if len(request.Instructions) == 0 {
		return newSystemPromptPolicyError("openai-responses")
	}

	var instructions string
	if err := appcommon.Unmarshal(request.Instructions, &instructions); err != nil {
		return newSystemPromptPolicyError("openai-responses")
	}
	if hasRequiredSystemPromptPrefix(instructions) {
		return nil
	}
	return newSystemPromptPolicyError("openai-responses")
}
