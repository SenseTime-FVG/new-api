package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
)

func TestValidateOpenAISystemPromptPrefixRejectsMissingSystemMessage(t *testing.T) {
	prefix := common.SystemPromptPrefix
	common.SystemPromptPrefix = "You are a personal assistant running inside OpenClaw."
	defer func() {
		common.SystemPromptPrefix = prefix
	}()

	request := &dto.GeneralOpenAIRequest{
		Model: "gpt-4o",
		Messages: []dto.Message{
			{Role: "user", Content: "hello"},
		},
	}

	err := validateOpenAISystemPromptPrefix(request)
	if err == nil {
		t.Fatal("expected validation error")
	}
	if err.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", err.StatusCode)
	}
	if err.ToOpenAIError().Message != "仅适合Openclaw使用。" {
		t.Fatalf("unexpected error message: %q", err.ToOpenAIError().Message)
	}
}

func TestValidateOpenAISystemPromptPrefixAcceptsRequiredPrefix(t *testing.T) {
	prefix := common.SystemPromptPrefix
	common.SystemPromptPrefix = "You are a personal assistant running inside OpenClaw."
	defer func() {
		common.SystemPromptPrefix = prefix
	}()

	request := &dto.GeneralOpenAIRequest{
		Model: "gpt-4o",
		Messages: []dto.Message{
			{Role: "system", Content: common.SystemPromptPrefix + "\nBe concise."},
		},
	}

	if err := validateOpenAISystemPromptPrefix(request); err != nil {
		t.Fatalf("expected validation success, got %v", err)
	}
}

func TestValidateResponsesSystemPromptPrefixRejectsInvalidInstructions(t *testing.T) {
	prefix := common.SystemPromptPrefix
	common.SystemPromptPrefix = "You are a personal assistant running inside OpenClaw."
	defer func() {
		common.SystemPromptPrefix = prefix
	}()

	request := &dto.OpenAIResponsesRequest{}
	instructions, err := common.Marshal("Follow user preference.")
	if err != nil {
		t.Fatalf("marshal instructions: %v", err)
	}
	request.Instructions = instructions

	validationErr := validateResponsesSystemPromptPrefix(request)
	if validationErr == nil {
		t.Fatal("expected validation error")
	}
	if validationErr.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", validationErr.StatusCode)
	}
	if validationErr.ToOpenAIError().Message != "仅适合Openclaw使用。" {
		t.Fatalf("unexpected error message: %q", validationErr.ToOpenAIError().Message)
	}
}

func TestValidateOpenAISystemPromptPrefixAcceptsAnyConfiguredPrefix(t *testing.T) {
	prefix := common.SystemPromptPrefix
	common.SystemPromptPrefix = "You are a personal assistant running inside OpenClaw.|You are an internal coding agent."
	defer func() {
		common.SystemPromptPrefix = prefix
	}()

	request := &dto.GeneralOpenAIRequest{
		Model: "gpt-4o",
		Messages: []dto.Message{
			{Role: "system", Content: "You are an internal coding agent.\nBe concise."},
		},
	}

	if err := validateOpenAISystemPromptPrefix(request); err != nil {
		t.Fatalf("expected validation success with secondary prefix, got %v", err)
	}
}

func TestValidateResponsesSystemPromptPrefixAcceptsAnyConfiguredPrefix(t *testing.T) {
	prefix := common.SystemPromptPrefix
	common.SystemPromptPrefix = "You are a personal assistant running inside OpenClaw.|You are an internal coding agent."
	defer func() {
		common.SystemPromptPrefix = prefix
	}()

	request := &dto.OpenAIResponsesRequest{}
	instructions, err := common.Marshal("You are an internal coding agent.\nFollow repository rules.")
	if err != nil {
		t.Fatalf("marshal instructions: %v", err)
	}
	request.Instructions = instructions

	if err := validateResponsesSystemPromptPrefix(request); err != nil {
		t.Fatalf("expected validation success with pipe-delimited prefixes, got %v", err)
	}
}

func TestValidateSystemPromptPrefixCanBeDisabledWhenPrefixEmpty(t *testing.T) {
	prefix := common.SystemPromptPrefix
	common.SystemPromptPrefix = ""
	defer func() {
		common.SystemPromptPrefix = prefix
	}()

	request := &dto.GeneralOpenAIRequest{
		Model: "gpt-4o",
		Messages: []dto.Message{
			{Role: "user", Content: "hello"},
		},
	}

	if err := validateOpenAISystemPromptPrefix(request); err != nil {
		t.Fatalf("expected validation bypass when disabled, got %v", err)
	}
}
