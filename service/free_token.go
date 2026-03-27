package service

import (
	"crypto/rand"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"gorm.io/gorm"
)

const (
	defaultFreeTokenUsernamePrefix  = "oclaw-"
	defaultFreeTokenTokenNamePrefix = "oclaw-token-"
	defaultFreeTokenTokenGroup      = "default"
)

type FreeTokenBundleRequest struct {
	Username               string `json:"username"`
	Password               string `json:"password"`
	TokenNamePrefix        string `json:"token_name_prefix"`
	TokenGroup             string `json:"token_group"`
	PreferredModelContains string `json:"preferred_model_contains"`
}

type FreeTokenBundleResponse struct {
	Credentials FreeTokenCredentials    `json:"credentials"`
	Provider    FreeTokenProviderConfig `json:"provider"`
}

type FreeTokenCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Created  bool   `json:"created"`
}

type FreeTokenProviderConfig struct {
	BaseURL string                   `json:"baseUrl"`
	APIKey  string                   `json:"apiKey"`
	API     string                   `json:"api"`
	Models  []FreeTokenProviderModel `json:"models"`
}

type FreeTokenProviderModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func BuildFreeTokenBundle(req FreeTokenBundleRequest, requestBaseURL string, clientIP string, skipIPLimit bool) (*FreeTokenBundleResponse, error) {
	credentials, user, created, err := ensureFreeTokenUser(req, clientIP, skipIPLimit)
	if err != nil {
		return nil, err
	}

	return buildFreeTokenBundleResponse(user, *credentials, created, requestBaseURL, req.TokenNamePrefix, req.TokenGroup, false)
}

func BuildFreeTokenBundleByUsername(username string, requestBaseURL string) (*FreeTokenBundleResponse, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, errors.New("username is required")
	}

	var user model.User
	if err := model.DB.Where("username = ?", username).First(&user).Error; err != nil {
		return nil, err
	}

	credentials := FreeTokenCredentials{
		Username: user.Username,
		Password: "",
		Created:  false,
	}
	return buildFreeTokenBundleResponse(&user, credentials, false, requestBaseURL, "", "", true)
}

func ensureFreeTokenUser(req FreeTokenBundleRequest, clientIP string, skipIPLimit bool) (*FreeTokenCredentials, *model.User, bool, error) {
	username := strings.TrimSpace(req.Username)
	password := strings.TrimSpace(req.Password)
	if (username == "") != (password == "") {
		return nil, nil, false, errors.New("username and password must be provided together")
	}

	if username != "" {
		user := &model.User{
			Username: username,
			Password: password,
		}
		if err := user.ValidateAndFill(); err == nil {
			return &FreeTokenCredentials{Username: username, Password: password}, user, false, nil
		}
	}

	if !common.RegisterEnabled {
		return nil, nil, false, errors.New("user register is disabled")
	}
	if !common.PasswordRegisterEnabled {
		return nil, nil, false, errors.New("user password register is disabled")
	}
	if common.EmailVerificationEnabled {
		return nil, nil, false, errors.New("email verification is required")
	}
	if err := model.CheckRegisterUserLimit(); err != nil {
		return nil, nil, false, err
	}

	credentials, err := createFreeTokenCredentials()
	if err != nil {
		return nil, nil, false, err
	}
	cleanUser := model.User{
		Username:    credentials.Username,
		Password:    credentials.Password,
		DisplayName: credentials.Username,
		RegisterIP:  clientIP,
		Role:        common.RoleCommonUser,
	}
	var reservation *common.RegisterIPReservation
	if !skipIPLimit {
		reservation, err = common.ReserveRegisterIPSlot(clientIP)
		if err != nil {
			return nil, nil, false, err
		}
		defer func() {
			if rollbackErr := reservation.Rollback(); rollbackErr != nil {
				common.SysError("failed to rollback register ip slot: " + rollbackErr.Error())
			}
		}()
	}
	if err = cleanUser.Insert(0); err != nil {
		return nil, nil, false, err
	}
	if reservation != nil {
		reservation.Commit()
	}

	user, err := model.GetUserById(cleanUser.Id, true)
	if err != nil {
		return nil, nil, false, err
	}
	return credentials, user, true, nil
}

func buildFreeTokenBundleResponse(user *model.User, credentials FreeTokenCredentials, created bool, requestBaseURL string, tokenNamePrefix string, tokenGroup string, reuseExistingToken bool) (*FreeTokenBundleResponse, error) {
	if _, err := ensureUserAccessToken(user); err != nil {
		return nil, err
	}

	tokenNamePrefix = strings.TrimSpace(tokenNamePrefix)
	if tokenNamePrefix == "" {
		tokenNamePrefix = defaultFreeTokenTokenNamePrefix
	}
	tokenGroup = strings.TrimSpace(tokenGroup)
	if tokenGroup == "" {
		tokenGroup = defaultFreeTokenTokenGroup
	}

	var (
		token *model.Token
		err   error
	)
	if reuseExistingToken {
		token, err = getReusableFreeToken(user.Id)
		if err != nil {
			return nil, err
		}
	}
	if token == nil {
		token, err = createFreeToken(user.Id, tokenNamePrefix, tokenGroup)
		if err != nil {
			return nil, err
		}
	}

	models := collectUserModels(user.Group)
	if len(models) == 0 {
		return nil, errors.New("failed to find any available model")
	}

	providerModels := buildFreeTokenProviderModels(models)

	baseURL := normalizeFreeTokenBaseURL(requestBaseURL)
	return &FreeTokenBundleResponse{
		Credentials: FreeTokenCredentials{
			Username: credentials.Username,
			Password: credentials.Password,
			Created:  created,
		},
		Provider: FreeTokenProviderConfig{
			BaseURL: baseURL + "/v1",
			APIKey:  "sk-" + token.GetFullKey(),
			API:     "openai-completions",
			Models:  providerModels,
		},
	}, nil
}

func ensureUserAccessToken(user *model.User) (string, error) {
	if user == nil || user.Id == 0 {
		return "", errors.New("invalid user")
	}
	if token := strings.TrimSpace(user.GetAccessToken()); token != "" {
		return token, nil
	}
	randI := common.GetRandomInt(4)
	key, err := common.GenerateRandomKey(29 + randI)
	if err != nil {
		return "", err
	}
	user.SetAccessToken(key)
	var duplicateCount int64
	if err = model.DB.Model(&model.User{}).Where("access_token = ?", user.GetAccessToken()).Count(&duplicateCount).Error; err != nil {
		return "", err
	}
	if duplicateCount != 0 {
		return "", errors.New("duplicate access token")
	}
	if err = user.Update(false); err != nil {
		return "", err
	}
	return user.GetAccessToken(), nil
}

func createFreeToken(userID int, tokenNamePrefix string, tokenGroup string) (*model.Token, error) {
	maxTokens := operation_setting.GetMaxUserTokens()
	count, err := model.CountUserTokens(userID)
	if err != nil {
		return nil, err
	}
	if int(count) >= maxTokens {
		return nil, fmt.Errorf("已达到最大令牌数量限制 (%d)", maxTokens)
	}
	key, err := common.GenerateKey()
	if err != nil {
		return nil, err
	}
	token := &model.Token{
		UserId:             userID,
		Name:               tokenNamePrefix + strconvBase36(time.Now().UnixMilli()),
		Key:                key,
		CreatedTime:        common.GetTimestamp(),
		AccessedTime:       common.GetTimestamp(),
		ExpiredTime:        -1,
		RemainQuota:        0,
		UnlimitedQuota:     true,
		ModelLimitsEnabled: false,
		ModelLimits:        "",
		Group:              tokenGroup,
		CrossGroupRetry:    false,
	}
	if setting.DefaultUseAutoGroup && token.Group == "" {
		token.Group = "auto"
	}
	if err = token.Insert(); err != nil {
		return nil, err
	}
	return token, nil
}

func getReusableFreeToken(userID int) (*model.Token, error) {
	if userID == 0 {
		return nil, errors.New("invalid user id")
	}

	now := common.GetTimestamp()
	var token model.Token
	err := model.DB.
		Where("user_id = ?", userID).
		Where("status = ?", common.TokenStatusEnabled).
		Where("(expired_time = ? OR expired_time > ?)", -1, now).
		Where("(unlimited_quota = ? OR remain_quota > ?)", true, 0).
		Order("id desc").
		First(&token).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &token, nil
}

func collectUserModels(userGroup string) []string {
	groups := GetUserUsableGroups(userGroup)
	modelSet := make(map[string]struct{})
	for group := range groups {
		var groupModels []string
		err := model.DB.Model(&model.Ability{}).
			Where(&model.Ability{Group: group, Enabled: true}).
			Distinct("model").
			Pluck("model", &groupModels).Error
		if err != nil {
			common.SysError("failed to collect group models: " + err.Error())
			continue
		}
		for _, modelName := range groupModels {
			modelName = strings.TrimSpace(modelName)
			if modelName == "" {
				continue
			}
			modelSet[modelName] = struct{}{}
		}
	}
	models := make([]string, 0, len(modelSet))
	for modelName := range modelSet {
		models = append(models, modelName)
	}
	sort.SliceStable(models, func(i, j int) bool {
		left := freeTokenModelSortWeight(models[i])
		right := freeTokenModelSortWeight(models[j])
		if left != right {
			return left < right
		}
		return models[i] < models[j]
	})
	return models
}

func buildFreeTokenProviderModels(models []string) []FreeTokenProviderModel {
	result := make([]FreeTokenProviderModel, 0, len(models))
	for _, modelName := range models {
		result = append(result, FreeTokenProviderModel{
			ID:   modelName,
			Name: modelName,
		})
	}
	return result
}

func freeTokenModelSortWeight(modelName string) int {
	modelName = strings.TrimSpace(modelName)
	switch {
	case modelName == "auto":
		return 0
	case strings.Contains(modelName, "gpt-5.4"):
		return 2
	default:
		return 1
	}
}

func normalizeFreeTokenBaseURL(requestBaseURL string) string {
	baseURL := strings.TrimRight(strings.TrimSpace(requestBaseURL), "/")
	if baseURL != "" {
		return baseURL
	}
	baseURL = strings.TrimRight(strings.TrimSpace(system_setting.ServerAddress), "/")
	if baseURL != "" {
		return baseURL
	}
	return "http://localhost:3000"
}

func createFreeTokenCredentials() (*FreeTokenCredentials, error) {
	for range 8 {
		credentials, err := randomFreeTokenCredentials()
		if err != nil {
			return nil, err
		}
		exists, err := model.CheckUserExistOrDeleted(credentials.Username, "")
		if err != nil {
			return nil, err
		}
		if !exists {
			return credentials, nil
		}
	}
	return nil, errors.New("failed to generate free token credentials")
}

func randomFreeTokenCredentials() (*FreeTokenCredentials, error) {
	return &FreeTokenCredentials{
		Username: generateFreeTokenUsername(),
		Password: generateFreeTokenPassword(),
	}, nil
}

func generateFreeTokenUsername() string {
	suffix := strconvBase36(time.Now().UnixMilli()) + randomFromCharset("abcdefghijklmnopqrstuvwxyz0123456789", 6)
	username := defaultFreeTokenUsernamePrefix + suffix
	if len(username) > model.UserNameMaxLength {
		return username[:model.UserNameMaxLength]
	}
	return username
}

func generateFreeTokenPassword() string {
	lower := randomFromCharset("abcdefghijklmnopqrstuvwxyz", 4)
	upper := randomFromCharset("ABCDEFGHIJKLMNOPQRSTUVWXYZ", 4)
	digits := randomFromCharset("0123456789", 4)
	return shuffleString(lower + upper + digits)
}

func randomFromCharset(charset string, length int) string {
	if length <= 0 || charset == "" {
		return ""
	}
	bytes := make([]byte, length)
	randomBytes := make([]byte, length)
	if _, err := rand.Read(randomBytes); err != nil {
		for i := range bytes {
			bytes[i] = charset[common.GetRandomInt(len(charset))]
		}
		return string(bytes)
	}
	for i := range bytes {
		bytes[i] = charset[int(randomBytes[i])%len(charset)]
	}
	return string(bytes)
}

func shuffleString(input string) string {
	if len(input) <= 1 {
		return input
	}
	bytes := []byte(input)
	randomBytes := make([]byte, len(bytes))
	if _, err := rand.Read(randomBytes); err != nil {
		return input
	}
	for i := len(bytes) - 1; i > 0; i-- {
		j := int(randomBytes[i]) % (i + 1)
		bytes[i], bytes[j] = bytes[j], bytes[i]
	}
	return string(bytes)
}

func strconvBase36(v int64) string {
	return strings.ToLower(strconv.FormatInt(v, 36))
}
