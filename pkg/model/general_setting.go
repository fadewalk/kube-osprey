package model

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"gorm.io/gorm"
	"k8s.io/klog/v2"
)

const DefaultGeneralAIModel = "gpt-4o-mini"
const DefaultGeneralAnthropicModel = "claude-sonnet-5-5"
const DefaultGeneralKubectlImage = "zzde/kubectl:latest"
const DefaultGeneralNodeTerminalImage = "busybox:latest"
const DefaultGeneralClusterAgentImage = "ghcr.io/fadewalk/kube-osprey:latest"

const GeneralAIProviderOpenAI = "openai"
const GeneralAIProviderAnthropic = "anthropic"
const DefaultGeneralAIProvider = GeneralAIProviderOpenAI

const (
	KubectlPermissionOperator = "operator"
	KubectlPermissionAdmin    = "admin"
	KubectlPermissionCustom   = "custom"
	// Admin mode must be chosen explicitly; unknown/empty values fall back
	// to the least privileged built-in profile.
	DefaultKubectlPermissionMode = KubectlPermissionOperator
)

func DefaultGeneralNodeTerminalImageValue() string {
	image := strings.TrimSpace(common.NodeTerminalImage)
	if image == "" {
		return DefaultGeneralNodeTerminalImage
	}
	return image
}

func DefaultGeneralKubectlImageValue() string {
	image := strings.TrimSpace(common.KubectlTerminalImage)
	if image == "" {
		return DefaultGeneralKubectlImage
	}
	return image
}

func DefaultGeneralClusterAgentImageValue() string {
	image := strings.TrimSpace(common.ClusterAgentImage)
	if image == "" {
		return DefaultGeneralClusterAgentImage
	}
	return image
}

type GeneralSetting struct {
	Model
	AIAgentEnabled         bool         `json:"aiAgentEnabled" gorm:"column:ai_agent_enabled;type:boolean;not null;default:false"`
	AIProvider             string       `json:"aiProvider" gorm:"column:ai_provider;type:varchar(50);not null;default:'openai'"`
	AIModel                string       `json:"aiModel" gorm:"column:ai_model;type:varchar(255);not null;default:'gpt-4o-mini'"`
	AIAPIKey               SecretString `json:"aiApiKey" gorm:"column:ai_api_key;type:text"`
	AIBaseURL              string       `json:"aiBaseUrl" gorm:"column:ai_base_url;type:varchar(500)"`
	AIMaxTokens            int          `json:"aiMaxTokens" gorm:"column:ai_max_tokens;type:integer;default:16384"`
	KubectlEnabled         bool         `json:"kubectlEnabled" gorm:"column:kubectl_enabled;type:boolean;not null;default:false"`
	KubectlImage           string       `json:"kubectlImage" gorm:"column:kubectl_image;type:varchar(255);not null;default:'zzde/kubectl:latest'"`
	KubectlPermissionMode  string       `json:"kubectlPermissionMode" gorm:"column:kubectl_permission_mode;type:varchar(20);not null;default:'operator'"`
	KubectlClusterRole     string       `json:"kubectlClusterRole" gorm:"column:kubectl_cluster_role;type:varchar(253)"`
	NodeTerminalEnabled    bool         `json:"nodeTerminalEnabled" gorm:"column:node_terminal_enabled;type:boolean;not null;default:false"`
	NodeTerminalImage      string       `json:"nodeTerminalImage" gorm:"column:node_terminal_image;type:varchar(255);not null;default:'busybox:latest'"`
	ClusterAgentImage      string       `json:"clusterAgentImage" gorm:"column:cluster_agent_image;type:varchar(255);not null;default:'ghcr.io/fadewalk/kube-osprey:latest'"`
	PluginCatalogURL       string       `json:"pluginCatalogUrl" gorm:"column:plugin_catalog_url;type:varchar(2048)"`
	AllowedImageRegistries SliceString  `json:"allowedImageRegistries" gorm:"column:allowed_image_registries;type:text"`
	MCPEnabled             bool         `json:"mcpEnabled" gorm:"column:mcp_enabled;type:boolean;not null;default:false"`
	MCPRateLimitPerMinute  int          `json:"mcpRateLimitPerMinute" gorm:"column:mcp_rate_limit_per_minute;type:integer;not null;default:60"`
	SyncEngineEnabled      bool         `json:"syncEngineEnabled" gorm:"column:sync_engine_enabled;type:boolean;not null;default:false"`
	// SyncEngineResources is a comma-separated whitelist of resource plurals;
	// empty means the built-in default whitelist.
	SyncEngineResources string `json:"syncEngineResources" gorm:"column:sync_engine_resources;type:text"`
	// AIChangePlanMode routes chat-assistant mutations through the change
	// plan approval flow instead of the in-chat single-step confirmation.
	AIChangePlanMode bool `json:"aiChangePlanMode" gorm:"column:ai_change_plan_mode;type:boolean;not null;default:false"`
	// WebhookChangePlanMode routes CI webhook helm upgrades through the
	// change plan approval flow instead of upgrading immediately.
	WebhookChangePlanMode bool   `json:"webhookChangePlanMode" gorm:"column:webhook_change_plan_mode;type:boolean;not null;default:false"`
	EnableVersionCheck    bool   `json:"enableVersionCheck" gorm:"column:enable_version_check;type:boolean;not null;default:true"`
	PasswordLoginDisabled bool   `json:"passwordLoginDisabled" gorm:"column:password_login_disabled;type:boolean;not null;default:false"`
	EnableMFA             bool   `json:"enableMFA" gorm:"column:enable_mfa;type:boolean;not null;default:true"`
	EnablePasskeyLogin    bool   `json:"enablePasskeyLogin" gorm:"column:enable_passkey_login;type:boolean;not null;default:true"`
	LoginPrompt           string `json:"loginPrompt" gorm:"column:login_prompt;type:text"`
	// Branding overrides: empty values keep the built-in KubeOsprey logo and title.
	SiteTitle               string       `json:"siteTitle" gorm:"column:site_title;type:varchar(100)"`
	SiteLogo                string       `json:"siteLogo" gorm:"column:site_logo;type:varchar(2048)"`
	JWTSecret               SecretString `json:"-" gorm:"column:jwt_secret;type:text"`
	GlobalSidebarPreference string       `json:"-" gorm:"column:global_sidebar_preference;type:text"`

	// Password policy: applied to every password set through the console.
	PasswordExpireDays       int  `json:"passwordExpireDays" gorm:"column:password_expire_days;type:integer;not null;default:0"`
	PasswordMinLength        int  `json:"passwordMinLength" gorm:"column:password_min_length;type:integer;not null;default:8"`
	PasswordRequireUppercase bool `json:"passwordRequireUppercase" gorm:"column:password_require_uppercase;type:boolean;not null;default:false"`
	PasswordRequireLowercase bool `json:"passwordRequireLowercase" gorm:"column:password_require_lowercase;type:boolean;not null;default:false"`
	PasswordRequireDigit     bool `json:"passwordRequireDigit" gorm:"column:password_require_digit;type:boolean;not null;default:false"`
	PasswordRequireSpecial   bool `json:"passwordRequireSpecial" gorm:"column:password_require_special;type:boolean;not null;default:false"`
	PasswordHistoryCount     int  `json:"passwordHistoryCount" gorm:"column:password_history_count;type:integer;not null;default:0"`

	// Audit policy: how long operation logs are kept and which modules are
	// not audited (comma-separated). Retention clamps to 1..3650 days.
	AuditRetentionDays  int    `json:"auditRetentionDays" gorm:"column:audit_retention_days;type:integer;not null;default:30"`
	AuditSkippedModules string `json:"auditSkippedModules" gorm:"column:audit_skipped_modules;type:varchar(500)"`

	// FinopsCostDisplayEnabled globally toggles the money estimates in FinOps
	// reports and exports; self-hosted teams that only track card counts and
	// utilization switch it off.
	FinopsCostDisplayEnabled bool `json:"finopsCostDisplayEnabled" gorm:"column:finops_cost_display_enabled;type:boolean;not null;default:true"`
}

func NormalizeGeneralAIProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case GeneralAIProviderAnthropic:
		return GeneralAIProviderAnthropic
	default:
		return GeneralAIProviderOpenAI
	}
}

func NormalizeKubectlPermissionMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case KubectlPermissionAdmin:
		return KubectlPermissionAdmin
	case KubectlPermissionCustom:
		return KubectlPermissionCustom
	default:
		return DefaultKubectlPermissionMode
	}
}

func IsKubectlPermissionModeSupported(mode string) bool {
	normalized := strings.ToLower(strings.TrimSpace(mode))
	return normalized == KubectlPermissionAdmin || normalized == KubectlPermissionOperator || normalized == KubectlPermissionCustom
}

func IsGeneralAIProviderSupported(provider string) bool {
	normalized := strings.ToLower(strings.TrimSpace(provider))
	return normalized == GeneralAIProviderOpenAI || normalized == GeneralAIProviderAnthropic
}

func DefaultGeneralAIModelByProvider(provider string) string {
	switch NormalizeGeneralAIProvider(provider) {
	case GeneralAIProviderAnthropic:
		return DefaultGeneralAnthropicModel
	default:
		return DefaultGeneralAIModel
	}
}

func GetGeneralSetting() (*GeneralSetting, error) {
	var setting GeneralSetting
	err := DB.First(&setting, 1).Error
	if err == nil {
		updates := map[string]interface{}{}
		if setting.AIProvider == "" {
			setting.AIProvider = DefaultGeneralAIProvider
			updates["ai_provider"] = DefaultGeneralAIProvider
		} else {
			normalizedProvider := NormalizeGeneralAIProvider(setting.AIProvider)
			if setting.AIProvider != normalizedProvider {
				setting.AIProvider = normalizedProvider
				updates["ai_provider"] = normalizedProvider
			}
		}
		if setting.AIModel == "" {
			setting.AIModel = DefaultGeneralAIModelByProvider(setting.AIProvider)
			updates["ai_model"] = setting.AIModel
		}
		if setting.KubectlImage == "" {
			setting.KubectlImage = DefaultGeneralKubectlImageValue()
			updates["kubectl_image"] = setting.KubectlImage
		}
		normalizedMode := NormalizeKubectlPermissionMode(setting.KubectlPermissionMode)
		if setting.KubectlPermissionMode != normalizedMode {
			setting.KubectlPermissionMode = normalizedMode
			updates["kubectl_permission_mode"] = normalizedMode
		}
		if setting.NodeTerminalImage == "" {
			setting.NodeTerminalImage = DefaultGeneralNodeTerminalImageValue()
			updates["node_terminal_image"] = setting.NodeTerminalImage
		}
		if setting.ClusterAgentImage == "" {
			setting.ClusterAgentImage = DefaultGeneralClusterAgentImageValue()
			updates["cluster_agent_image"] = setting.ClusterAgentImage
		}
		if setting.MCPRateLimitPerMinute <= 0 {
			setting.MCPRateLimitPerMinute = common.MCPRateLimitPerMinute
			updates["mcp_rate_limit_per_minute"] = setting.MCPRateLimitPerMinute
		}
		if err := ensureJWTSecret(&setting, updates); err != nil {
			return nil, err
		}
		if len(updates) > 0 {
			if err := DB.Model(&setting).Updates(updates).Error; err != nil {
				return nil, err
			}
		}
		applyRuntimeGeneralSetting(&setting)
		return &setting, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	setting = GeneralSetting{
		Model:                 Model{ID: 1},
		AIAgentEnabled:        false,
		AIProvider:            DefaultGeneralAIProvider,
		AIModel:               DefaultGeneralAIModel,
		AIMaxTokens:           16384,
		WebhookChangePlanMode: false,
		KubectlEnabled:        false,
		KubectlImage:          DefaultGeneralKubectlImageValue(),
		KubectlPermissionMode: DefaultKubectlPermissionMode,
		NodeTerminalImage:     DefaultGeneralNodeTerminalImageValue(),
		ClusterAgentImage:     DefaultGeneralClusterAgentImageValue(),
		MCPEnabled:            common.MCPEnabled,
		MCPRateLimitPerMinute: common.MCPRateLimitPerMinute,
		EnableVersionCheck:    common.EnableVersionCheck,
		EnableMFA:             true,
		EnablePasskeyLogin:    true,

		FinopsCostDisplayEnabled: true,
	}
	if err := ensureJWTSecret(&setting, nil); err != nil {
		return nil, err
	}
	if err := DB.Create(&setting).Error; err != nil {
		return nil, err
	}
	applyRuntimeGeneralSetting(&setting)
	return &setting, nil
}

// IsFinopsCostDisplayEnabled reports whether FinOps money estimates should be
// shown. It fails open to true when the database is not initialized or the
// setting row cannot be read yet (fresh install, missing table, test context),
// so report builds stay priced by default instead of erroring. It deliberately
// reads the row directly and never triggers the GetGeneralSetting
// auto-creation path.
func IsFinopsCostDisplayEnabled() bool {
	if DB == nil {
		return true
	}
	var setting GeneralSetting
	if err := DB.First(&setting, 1).Error; err != nil {
		return true
	}
	return setting.FinopsCostDisplayEnabled
}

func UpdateGeneralSetting(updates map[string]interface{}) (*GeneralSetting, error) {
	setting, err := GetGeneralSetting()
	if err != nil {
		return nil, err
	}
	if err := DB.Model(setting).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := DB.First(setting, setting.ID).Error; err != nil {
		return nil, err
	}
	applyRuntimeGeneralSetting(setting)
	return setting, nil
}

func applyRuntimeGeneralSetting(setting *GeneralSetting) {
	if setting == nil {
		return
	}
	common.EnableVersionCheck = setting.EnableVersionCheck
	registries, _ := common.NormalizeAllowedImageRegistries(setting.AllowedImageRegistries)
	setting.AllowedImageRegistries = SliceString(registries)
	common.SetAllowedImageRegistries(registries)
}

func ensureJWTSecret(setting *GeneralSetting, updates map[string]interface{}) error {
	storedSecret := strings.TrimSpace(string(setting.JWTSecret))
	configuredSecret := strings.TrimSpace(common.JwtSecret)

	switch {
	case configuredSecret != "" && configuredSecret != common.DefaultJWTSecret:
		if storedSecret != configuredSecret {
			setting.JWTSecret = SecretString(configuredSecret)
			if updates != nil {
				updates["jwt_secret"] = setting.JWTSecret
			}
		}
		common.JwtSecret = configuredSecret
		return nil
	case storedSecret != "" && storedSecret != common.DefaultJWTSecret:
		common.JwtSecret = storedSecret
		return nil
	default:
		generatedSecret, err := generateJWTSecret()
		if err != nil {
			return err
		}
		setting.JWTSecret = SecretString(generatedSecret)
		common.JwtSecret = generatedSecret
		if updates != nil {
			updates["jwt_secret"] = setting.JWTSecret
		}
		klog.Warningf("JWT secret is using the insecure default value, generated a random secret and stored it in general setting")
		return nil
	}
}

func generateJWTSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// SaveJWTSecret persists a new JWT signing key and makes it the live key.
// Callers must refresh the auth manager as well, otherwise in-flight handlers
// that hold a manager instance keep validating with the old key.
func SaveJWTSecret(secret string) error {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return fmt.Errorf("jwt secret must not be empty")
	}
	setting, err := GetGeneralSetting()
	if err != nil {
		return err
	}
	if err := DB.Model(setting).Update("jwt_secret", SecretString(trimmed)).Error; err != nil {
		return err
	}
	setting.JWTSecret = SecretString(trimmed)
	common.JwtSecret = trimmed
	return nil
}

// JWTSecretSource reports where the active signing key came from, which is what
// the admin console needs to explain why rotation may be overridden.
func JWTSecretSource() string {
	if strings.TrimSpace(common.JwtSecret) == "" {
		return "generated"
	}
	if strings.TrimSpace(common.JwtSecret) != common.DefaultJWTSecret {
		return "database"
	}
	return "default"
}
