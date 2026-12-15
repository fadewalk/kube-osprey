package system

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// licensePayload is the accepted JSON shape, either raw or base64 encoded.
type licensePayload struct {
	Licensee  string   `json:"licensee"`
	IssuedAt  string   `json:"issuedAt"`
	ExpiresAt string   `json:"expiresAt"`
	MaxNodes  int      `json:"maxNodes"`
	Features  []string `json:"features"`
}

const (
	LicenseStatusCommunity = "community"
	LicenseStatusActive    = "active"
	LicenseStatusExpiring  = "expiring"
	LicenseStatusExpired   = "expired"
	// ExpiryWarningDays is how close to expiry the console starts warning.
	ExpiryWarningDays = 30
)

type licenseView struct {
	Status        string   `json:"status"`
	Licensee      string   `json:"licensee,omitempty"`
	IssuedAt      string   `json:"issuedAt,omitempty"`
	ExpiresAt     string   `json:"expiresAt,omitempty"`
	DaysRemaining int      `json:"daysRemaining"`
	MaxNodes      int      `json:"maxNodes"`
	Features      []string `json:"features"`
	Fingerprint   string   `json:"fingerprint,omitempty"`
}

// parseLicense accepts raw JSON or base64-encoded JSON so operators can paste
// either the file contents or a single-line token.
func parseLicense(content string) (*licensePayload, string, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, "", fmt.Errorf("license content is empty")
	}
	decoded := []byte(trimmed)
	if !strings.HasPrefix(trimmed, "{") {
		raw, err := base64.StdEncoding.DecodeString(trimmed)
		if err != nil {
			raw, err = base64.RawURLEncoding.DecodeString(trimmed)
		}
		if err != nil {
			return nil, "", fmt.Errorf("license is neither JSON nor base64 encoded JSON")
		}
		decoded = raw
	}
	var payload licensePayload
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return nil, "", fmt.Errorf("invalid license JSON: %w", err)
	}
	payload.Licensee = strings.TrimSpace(payload.Licensee)
	if payload.Licensee == "" {
		return nil, "", fmt.Errorf("licensee is required")
	}
	if payload.MaxNodes < 0 {
		return nil, "", fmt.Errorf("maxNodes must not be negative")
	}
	if _, err := time.Parse(time.RFC3339, payload.ExpiresAt); err != nil {
		return nil, "", fmt.Errorf("expiresAt must be RFC3339, e.g. 2027-12-01T00:00:00Z")
	}
	if payload.IssuedAt != "" {
		if _, err := time.Parse(time.RFC3339, payload.IssuedAt); err != nil {
			return nil, "", fmt.Errorf("issuedAt must be RFC3339")
		}
	}

	sum := sha256.Sum256(decoded)
	return &payload, hex.EncodeToString(sum[:])[:16], nil
}

func licenseToView(license *model.License) licenseView {
	now := time.Now().UTC()
	view := licenseView{
		Licensee:    license.Licensee,
		IssuedAt:    license.IssuedAt.UTC().Format(time.RFC3339),
		ExpiresAt:   license.ExpiresAt.UTC().Format(time.RFC3339),
		MaxNodes:    license.MaxNodes,
		Features:    license.Features,
		Fingerprint: license.Fingerprint,
	}
	if view.Features == nil {
		view.Features = []string{}
	}
	remaining := int(license.ExpiresAt.Sub(now).Hours() / 24)
	if remaining < 0 {
		remaining = 0
	}
	view.DaysRemaining = remaining
	switch {
	case !license.ExpiresAt.After(now):
		view.Status = LicenseStatusExpired
	case remaining <= ExpiryWarningDays:
		view.Status = LicenseStatusExpiring
	default:
		view.Status = LicenseStatusActive
	}
	return view
}

func communityView() licenseView {
	return licenseView{
		Status:   LicenseStatusCommunity,
		Features: []string{},
	}
}

// GetLicense reports the active entitlement. A missing row is the community
// edition rather than an error.
func GetLicense(c *gin.Context) {
	var license model.License
	err := model.DB.Order("id desc").First(&license).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusOK, communityView())
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read license: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, licenseToView(&license))
}

// PutLicense validates and stores a license, replacing any previous one.
func PutLicense(c *gin.Context) {
	var body struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	payload, fingerprint, err := parseLicense(body.Content)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	expiresAt, _ := time.Parse(time.RFC3339, payload.ExpiresAt)
	issuedAt := time.Now().UTC()
	if payload.IssuedAt != "" {
		issuedAt, _ = time.Parse(time.RFC3339, payload.IssuedAt)
	}

	license := model.License{
		Licensee:    payload.Licensee,
		IssuedAt:    issuedAt,
		ExpiresAt:   expiresAt,
		MaxNodes:    payload.MaxNodes,
		Features:    model.SliceString(payload.Features),
		Fingerprint: fingerprint,
		Raw:         strings.TrimSpace(body.Content),
	}
	if err := model.DB.Where("1 = 1").Delete(&model.License{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to replace license: " + err.Error()})
		return
	}
	if err := model.DB.Create(&license).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to store license: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, licenseToView(&license))
}

// DeleteLicense drops the entitlement and returns to the community edition.
func DeleteLicense(c *gin.Context) {
	if err := model.DB.Where("1 = 1").Delete(&model.License{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to remove license: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, communityView())
}
