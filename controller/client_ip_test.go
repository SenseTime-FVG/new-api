package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

type clientIPAPIResponse struct {
	Success bool                `json:"success"`
	Message string              `json:"message"`
	Data    clientIPResponseDTO `json:"data"`
}

type clientIPResponseDTO struct {
	ClientIP      string `json:"client_ip"`
	RemoteAddr    string `json:"remote_addr"`
	XForwardedFor string `json:"x_forwarded_for"`
	XRealIP       string `json:"x_real_ip"`
}

func TestGetClientIPReturnsRequestIPDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/client-ip", nil)
	ctx.Request.RemoteAddr = "127.0.0.1:45678"
	ctx.Request.Header.Set("X-Forwarded-For", "203.0.113.10, 10.0.0.1")
	ctx.Request.Header.Set("X-Real-IP", "203.0.113.10")

	GetClientIP(ctx)

	var response clientIPAPIResponse
	if err := common.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !response.Success {
		t.Fatalf("expected success response, got message: %s", response.Message)
	}
	if response.Data.RemoteAddr != "127.0.0.1:45678" {
		t.Fatalf("expected remote_addr to match request, got %q", response.Data.RemoteAddr)
	}
	if response.Data.XForwardedFor != "203.0.113.10, 10.0.0.1" {
		t.Fatalf("expected x_forwarded_for header in response, got %q", response.Data.XForwardedFor)
	}
	if response.Data.XRealIP != "203.0.113.10" {
		t.Fatalf("expected x_real_ip header in response, got %q", response.Data.XRealIP)
	}
	if response.Data.ClientIP == "" {
		t.Fatal("expected client_ip to be populated")
	}
}
