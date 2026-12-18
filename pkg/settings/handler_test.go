package settings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestGeneralSettingHandlersDoNotExposeOrEraseAPIKey(t *testing.T) {
	setupGeneralSettingTestDB(t, "existing-secret")
	router := generalSettingTestRouter()

	getResponse := performGeneralSettingRequest(t, router, http.MethodGet, "")
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d: %s", getResponse.Code, http.StatusOK, getResponse.Body.String())
	}
	getBody := decodeGeneralSettingResponse(t, getResponse)
	if getBody["aiApiKey"] != "" || getBody["aiApiKeyConfigured"] != true {
		t.Fatalf("GET API key fields = %#v", getBody)
	}
	if strings.Contains(getResponse.Body.String(), "existing-secret") {
		t.Fatal("GET response exposed the stored API key")
	}

	updateBody := `{"aiAgentEnabled":true,"aiProvider":" Anthropic ","aiModel":"","aiApiKey":"  "}`
	updateResponse := performGeneralSettingRequest(t, router, http.MethodPut, updateBody)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want %d: %s", updateResponse.Code, http.StatusOK, updateResponse.Body.String())
	}
	responseBody := decodeGeneralSettingResponse(t, updateResponse)
	if responseBody["aiApiKey"] != "" || responseBody["aiApiKeyConfigured"] != true {
		t.Fatalf("PUT API key fields = %#v", responseBody)
	}
	if responseBody["aiProvider"] != model.GeneralAIProviderAnthropic {
		t.Fatalf("aiProvider = %q, want %q", responseBody["aiProvider"], model.GeneralAIProviderAnthropic)
	}
	if responseBody["aiModel"] != model.DefaultGeneralAnthropicModel {
		t.Fatalf("aiModel = %q, want %q", responseBody["aiModel"], model.DefaultGeneralAnthropicModel)
	}
	if strings.Contains(updateResponse.Body.String(), "existing-secret") {
		t.Fatal("PUT response exposed the stored API key")
	}

	var stored model.GeneralSetting
	if err := model.DB.First(&stored, 1).Error; err != nil {
		t.Fatalf("loading stored setting: %v", err)
	}
	if stored.AIAPIKey != model.SecretString("existing-secret") {
		t.Fatalf("stored API key = %q, want preserved value", stored.AIAPIKey)
	}
}

func TestHandleUpdateGeneralSettingRejectsUnsafeAIConfiguration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name      string
		apiKey    string
		body      string
		wantError string
	}{
		{
			name:      "unsupported provider",
			apiKey:    "existing-secret",
			body:      `{"aiProvider":"gemini"}`,
			wantError: "Unsupported aiProvider",
		},
		{
			name:      "agent without API key",
			body:      `{"aiAgentEnabled":true}`,
			wantError: "aiApiKey is required when aiAgentEnabled is true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupGeneralSettingTestDB(t, tt.apiKey)
			response := performGeneralSettingRequest(t, generalSettingTestRouter(), http.MethodPut, tt.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusBadRequest, response.Body.String())
			}
			body := decodeGeneralSettingResponse(t, response)
			if body["error"] != tt.wantError {
				t.Fatalf("error = %q, want %q", body["error"], tt.wantError)
			}
		})
	}
}

// TestGeneralSettingFinopsCostDisplayToggle pins the admin contract for the
// global FinOps money switch: the default row is created with cost display on,
// GET exposes it, PUT flips it off (and back on), and the model helper used by
// report builds follows the stored value.
func TestGeneralSettingFinopsCostDisplayToggle(t *testing.T) {
	originalDB := model.DB
	originalEncryptKey := common.EncryptKey
	originalJWTSecret := common.JwtSecret
	originalVersionCheck := common.EnableVersionCheck

	common.EncryptKey = "finops-toggle-test-key"
	common.JwtSecret = "finops-toggle-test-jwt-secret"

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	if err := db.AutoMigrate(&model.GeneralSetting{}); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	model.DB = db
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
		model.DB = originalDB
		common.EncryptKey = originalEncryptKey
		common.JwtSecret = originalJWTSecret
		common.EnableVersionCheck = originalVersionCheck
	})

	// The first read creates the default row with cost display enabled.
	setting, err := model.GetGeneralSetting()
	if err != nil {
		t.Fatalf("creating default general setting: %v", err)
	}
	if !setting.FinopsCostDisplayEnabled {
		t.Fatalf("default row FinopsCostDisplayEnabled = false, want true")
	}
	if !model.IsFinopsCostDisplayEnabled() {
		t.Fatalf("IsFinopsCostDisplayEnabled() = false on the default row, want true")
	}

	router := generalSettingTestRouter()

	initial := performGeneralSettingRequest(t, router, http.MethodGet, "")
	if initial.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d: %s", initial.Code, http.StatusOK, initial.Body.String())
	}
	if got := decodeGeneralSettingResponse(t, initial); got["finopsCostDisplayEnabled"] != true {
		t.Fatalf("default GET finopsCostDisplayEnabled = %#v, want true", got["finopsCostDisplayEnabled"])
	}

	update := performGeneralSettingRequest(t, router, http.MethodPut, `{"finopsCostDisplayEnabled":false}`)
	if update.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want %d: %s", update.Code, http.StatusOK, update.Body.String())
	}
	if got := decodeGeneralSettingResponse(t, update); got["finopsCostDisplayEnabled"] != false {
		t.Fatalf("PUT response finopsCostDisplayEnabled = %#v, want false", got["finopsCostDisplayEnabled"])
	}

	var stored model.GeneralSetting
	if err := model.DB.First(&stored, 1).Error; err != nil {
		t.Fatalf("loading stored setting: %v", err)
	}
	if stored.FinopsCostDisplayEnabled {
		t.Fatalf("stored finops_cost_display_enabled = true, want false after PUT")
	}
	if model.IsFinopsCostDisplayEnabled() {
		t.Fatalf("IsFinopsCostDisplayEnabled() = true, want false after PUT")
	}

	again := performGeneralSettingRequest(t, router, http.MethodGet, "")
	if again.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d: %s", again.Code, http.StatusOK, again.Body.String())
	}
	if got := decodeGeneralSettingResponse(t, again); got["finopsCostDisplayEnabled"] != false {
		t.Fatalf("persisted GET finopsCostDisplayEnabled = %#v, want false", got["finopsCostDisplayEnabled"])
	}

	reEnable := performGeneralSettingRequest(t, router, http.MethodPut, `{"finopsCostDisplayEnabled":true}`)
	if reEnable.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want %d: %s", reEnable.Code, http.StatusOK, reEnable.Body.String())
	}
	if got := decodeGeneralSettingResponse(t, reEnable); got["finopsCostDisplayEnabled"] != true {
		t.Fatalf("re-enable PUT finopsCostDisplayEnabled = %#v, want true", got["finopsCostDisplayEnabled"])
	}
	if !model.IsFinopsCostDisplayEnabled() {
		t.Fatalf("IsFinopsCostDisplayEnabled() = false, want true after re-enable")
	}
}

func setupGeneralSettingTestDB(t *testing.T, apiKey string) {
	t.Helper()
	originalDB := model.DB
	originalEncryptKey := common.EncryptKey
	originalJWTSecret := common.JwtSecret
	originalVersionCheck := common.EnableVersionCheck

	common.EncryptKey = "settings-handler-test-key"
	common.JwtSecret = "settings-handler-test-jwt-secret"
	common.EnableVersionCheck = true

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	if err := db.AutoMigrate(&model.GeneralSetting{}); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	model.DB = db
	setting := model.GeneralSetting{
		Model:              model.Model{ID: 1},
		AIProvider:         model.DefaultGeneralAIProvider,
		AIModel:            model.DefaultGeneralAIModel,
		AIAPIKey:           model.SecretString(apiKey),
		AIMaxTokens:        4096,
		KubectlEnabled:     true,
		KubectlImage:       model.DefaultGeneralKubectlImage,
		NodeTerminalImage:  model.DefaultGeneralNodeTerminalImage,
		EnableVersionCheck: true,
		EnableMFA:          true,
		EnablePasskeyLogin: true,
		JWTSecret:          model.SecretString(common.JwtSecret),
	}
	if err := db.Create(&setting).Error; err != nil {
		t.Fatalf("creating general setting: %v", err)
	}

	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
		model.DB = originalDB
		common.EncryptKey = originalEncryptKey
		common.JwtSecret = originalJWTSecret
		common.EnableVersionCheck = originalVersionCheck
	})
}

func generalSettingTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/settings", HandleGetGeneralSetting)
	router.PUT("/settings", HandleUpdateGeneralSetting)
	return router
}

func performGeneralSettingRequest(t *testing.T, router *gin.Engine, method string, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, "/settings", strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	router.ServeHTTP(recorder, request)
	return recorder
}

func decodeGeneralSettingResponse(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	return body
}
