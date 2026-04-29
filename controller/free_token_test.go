package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type freeTokenBundleAPIResponse struct {
	Success bool                           `json:"success"`
	Message string                         `json:"message"`
	Data    freeTokenBundleResponsePayload `json:"data"`
}

type freeTokenBundleResponsePayload struct {
	Credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Created  bool   `json:"created"`
	} `json:"credentials"`
	Provider struct {
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
		API     string `json:"api"`
		Models  []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	} `json:"provider"`
}

func setupFreeTokenControllerTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	gin.SetMode(gin.TestMode)
	common.UsingSQLite = true
	common.UsingMySQL = false
	common.UsingPostgreSQL = false
	common.RedisEnabled = false
	common.RegisterEnabled = true
	common.PasswordRegisterEnabled = true
	common.EmailVerificationEnabled = false
	common.RegisterIPLimitCount = 0
	common.RegisterIPLimitWindowDays = 0
	common.FreeTokenAPIKey = ""
	common.DisableOtherUserCreation = false

	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite db: %v", err)
	}
	model.DB = db
	model.LOG_DB = db

	if err = db.AutoMigrate(&model.User{}, &model.Token{}, &model.Ability{}); err != nil {
		t.Fatalf("failed to migrate schema: %v", err)
	}
	if err = db.Create(&model.Ability{Group: "default", Model: "gpt-4.1-mini", ChannelId: 1, Enabled: true}).Error; err != nil {
		t.Fatalf("failed to seed ability: %v", err)
	}
	if err = db.Create(&model.Ability{Group: "default", Model: "auto", ChannelId: 2, Enabled: true}).Error; err != nil {
		t.Fatalf("failed to seed auto ability: %v", err)
	}
	if err = db.Create(&model.Ability{Group: "default", Model: "gpt-5.4", ChannelId: 2, Enabled: true}).Error; err != nil {
		t.Fatalf("failed to seed preferred ability: %v", err)
	}

	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})

	return db
}

func newFreeTokenRequestContext(t *testing.T, body any) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()

	payload, err := common.Marshal(body)
	if err != nil {
		t.Fatalf("failed to marshal request body: %v", err)
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/free-token", bytes.NewReader(payload))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Request.Host = "routeapi.test"
	ctx.Request.Header.Set("X-Forwarded-Proto", "https")
	ctx.Request.RemoteAddr = "127.0.0.1:12345"
	return ctx, recorder
}

func newFreeTokenGetRequestContext(username string) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	req := httptest.NewRequest(http.MethodGet, "/api/free-token?username="+username, nil)
	req.Host = "routeapi.test"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.RemoteAddr = "127.0.0.1:12345"
	ctx.Request = req
	return ctx, recorder
}

func decodeFreeTokenBundleResponse(t *testing.T, recorder *httptest.ResponseRecorder) freeTokenBundleAPIResponse {
	t.Helper()

	var response freeTokenBundleAPIResponse
	if err := common.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	return response
}

func TestCreateFreeTokenBundleCreatesUserTokenAndProvider(t *testing.T) {
	setupFreeTokenControllerTestDB(t)
	common.FreeTokenAPIKey = "expected-key"

	ctx, recorder := newFreeTokenRequestContext(t, map[string]any{})
	ctx.Request.Header.Set(common.FreeTokenAPIKeyHeader, "expected-key")
	CreateFreeTokenBundle(ctx)

	response := decodeFreeTokenBundleResponse(t, recorder)
	if !response.Success {
		t.Fatalf("expected success response, got message: %s", response.Message)
	}
	if response.Data.Credentials.Username == "" || response.Data.Credentials.Password == "" {
		t.Fatalf("expected credentials in response, got %+v", response.Data.Credentials)
	}
	if !response.Data.Credentials.Created {
		t.Fatalf("expected newly created credentials")
	}
	if !strings.HasPrefix(response.Data.Provider.APIKey, "sk-") {
		t.Fatalf("expected provider api key prefix, got %q", response.Data.Provider.APIKey)
	}
	if len(response.Data.Provider.Models) != 3 {
		t.Fatalf("expected three provider models, got %+v", response.Data.Provider.Models)
	}
	expectedOrder := []string{"auto", "gpt-4.1-mini", "gpt-5.4"}
	for i, modelID := range expectedOrder {
		if response.Data.Provider.Models[i].ID != modelID {
			t.Fatalf("expected model %d to be %q, got %q", i, modelID, response.Data.Provider.Models[i].ID)
		}
	}
	if response.Data.Provider.BaseURL != "https://routeapi.test/v1" {
		t.Fatalf("expected provider base url from request host, got %q", response.Data.Provider.BaseURL)
	}
	var tokenCount int64
	if err := model.DB.Model(&model.Token{}).Count(&tokenCount).Error; err != nil {
		t.Fatalf("failed to count tokens: %v", err)
	}
	if tokenCount != 1 {
		t.Fatalf("expected one created token, got %d", tokenCount)
	}
}

func TestCreateFreeTokenBundleReusesProvidedCredentials(t *testing.T) {
	db := setupFreeTokenControllerTestDB(t)
	common.FreeTokenAPIKey = "expected-key"

	user := &model.User{
		Username:    "oclaw-fixed",
		Password:    "Abcd1234Efgh",
		DisplayName: "oclaw-fixed",
		Role:        common.RoleCommonUser,
		Group:       "default",
	}
	if err := user.Insert(0); err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}
	if err := db.Where("id = ?", user.Id).First(user).Error; err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}

	ctx, recorder := newFreeTokenRequestContext(t, map[string]any{
		"username": user.Username,
		"password": "Abcd1234Efgh",
	})
	ctx.Request.Header.Set(common.FreeTokenAPIKeyHeader, "expected-key")
	CreateFreeTokenBundle(ctx)

	response := decodeFreeTokenBundleResponse(t, recorder)
	if !response.Success {
		t.Fatalf("expected success response, got message: %s", response.Message)
	}
	if response.Data.Credentials.Created {
		t.Fatalf("expected existing credentials to be reused")
	}
	var userCount int64
	if err := db.Model(&model.User{}).Count(&userCount).Error; err != nil {
		t.Fatalf("failed to count users: %v", err)
	}
	if userCount != 1 {
		t.Fatalf("expected one user record, got %d", userCount)
	}
	if !strings.HasPrefix(response.Data.Provider.APIKey, "sk-") {
		t.Fatalf("expected provider api key prefix, got %q", response.Data.Provider.APIKey)
	}
}

func TestCreateFreeTokenBundleRejectsInvalidAPIKey(t *testing.T) {
	setupFreeTokenControllerTestDB(t)
	common.FreeTokenAPIKey = "expected-key"

	ctx, recorder := newFreeTokenRequestContext(t, map[string]any{})
	ctx.Request.Header.Set(common.FreeTokenAPIKeyHeader, "wrong-key")
	CreateFreeTokenBundle(ctx)

	response := decodeFreeTokenBundleResponse(t, recorder)
	if response.Success {
		t.Fatalf("expected invalid api key request to fail")
	}
	if response.Message != "free token api key invalid" {
		t.Fatalf("unexpected error message: %q", response.Message)
	}
}

func TestCreateFreeTokenBundleRejectsMissingAPIKey(t *testing.T) {
	setupFreeTokenControllerTestDB(t)
	common.FreeTokenAPIKey = "expected-key"

	ctx, recorder := newFreeTokenRequestContext(t, map[string]any{})
	CreateFreeTokenBundle(ctx)

	response := decodeFreeTokenBundleResponse(t, recorder)
	if response.Success {
		t.Fatalf("expected missing api key request to fail")
	}
	if response.Message != "missing X-Free-Token-API-Key header" {
		t.Fatalf("unexpected error message: %q", response.Message)
	}
}

func TestCreateFreeTokenBundleAcceptsValidAPIKeyHeader(t *testing.T) {
	setupFreeTokenControllerTestDB(t)
	common.FreeTokenAPIKey = "expected-key"
	common.RegisterIPLimitCount = 1
	common.RegisterIPLimitWindowDays = 7

	ctx, recorder := newFreeTokenRequestContext(t, map[string]any{})
	ctx.Request.Header.Set(common.FreeTokenAPIKeyHeader, "expected-key")
	CreateFreeTokenBundle(ctx)

	response := decodeFreeTokenBundleResponse(t, recorder)
	if !response.Success {
		t.Fatalf("expected valid api key request to succeed, got message: %s", response.Message)
	}
}

func TestGetFreeTokenBundleByUsernameReturnsProviderConfig(t *testing.T) {
	db := setupFreeTokenControllerTestDB(t)

	user := &model.User{
		Username:    "oclaw-query",
		Password:    "Abcd1234Efgh",
		DisplayName: "oclaw-query",
		Role:        common.RoleCommonUser,
		Group:       "default",
	}
	if err := user.Insert(0); err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}
	if err := db.Where("id = ?", user.Id).First(user).Error; err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}

	ctx, recorder := newFreeTokenGetRequestContext(user.Username)
	GetFreeTokenBundleByUsername(ctx)

	response := decodeFreeTokenBundleResponse(t, recorder)
	if !response.Success {
		t.Fatalf("expected success response, got message: %s", response.Message)
	}
	if response.Data.Credentials.Username != user.Username {
		t.Fatalf("expected username %q, got %q", user.Username, response.Data.Credentials.Username)
	}
	if response.Data.Credentials.Password != "" {
		t.Fatalf("expected empty password for username lookup, got %q", response.Data.Credentials.Password)
	}
	if response.Data.Credentials.Created {
		t.Fatalf("expected existing user response")
	}
	if response.Data.Provider.BaseURL != "https://routeapi.test/v1" {
		t.Fatalf("expected provider base url from request host, got %q", response.Data.Provider.BaseURL)
	}
	if !strings.HasPrefix(response.Data.Provider.APIKey, "sk-") {
		t.Fatalf("expected provider api key prefix, got %q", response.Data.Provider.APIKey)
	}
}

func TestGetFreeTokenBundleByUsernameReusesExistingToken(t *testing.T) {
	db := setupFreeTokenControllerTestDB(t)

	user := &model.User{
		Username:    "oclaw-existing-token",
		Password:    "Abcd1234Efgh",
		DisplayName: "oclaw-existing-token",
		Role:        common.RoleCommonUser,
		Group:       "default",
	}
	if err := user.Insert(0); err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}

	key, err := common.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate token key: %v", err)
	}
	token := &model.Token{
		UserId:             user.Id,
		Name:               "existing-token",
		Key:                key,
		Status:             common.TokenStatusEnabled,
		CreatedTime:        common.GetTimestamp(),
		AccessedTime:       common.GetTimestamp(),
		ExpiredTime:        -1,
		RemainQuota:        0,
		UnlimitedQuota:     true,
		ModelLimitsEnabled: false,
		Group:              "default",
	}
	if err := token.Insert(); err != nil {
		t.Fatalf("failed to seed token: %v", err)
	}

	ctx, recorder := newFreeTokenGetRequestContext(user.Username)
	GetFreeTokenBundleByUsername(ctx)

	response := decodeFreeTokenBundleResponse(t, recorder)
	if !response.Success {
		t.Fatalf("expected success response, got message: %s", response.Message)
	}
	if response.Data.Provider.APIKey != "sk-"+token.GetFullKey() {
		t.Fatalf("expected existing token key, got %q", response.Data.Provider.APIKey)
	}

	var tokenCount int64
	if err := db.Model(&model.Token{}).Where("user_id = ?", user.Id).Count(&tokenCount).Error; err != nil {
		t.Fatalf("failed to count user tokens: %v", err)
	}
	if tokenCount != 1 {
		t.Fatalf("expected token count to remain 1, got %d", tokenCount)
	}
}
