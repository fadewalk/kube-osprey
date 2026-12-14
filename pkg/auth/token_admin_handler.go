package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
)

// TokenStatus describes the active JWT signing configuration. It never returns
// the secret itself, only a fingerprint that lets an operator confirm two
// instances share the same key.
type TokenStatus struct {
	Algorithm          string `json:"algorithm"`
	SecretFingerprint  string `json:"secretFingerprint"`
	SecretSource       string `json:"secretSource"`
	SecretLength       int    `json:"secretLength"`
	ExpirationHours    int    `json:"expirationHours"`
	CookieMaxAgeSecond int    `json:"cookieMaxAgeSeconds"`
	Rotatable          bool   `json:"rotatable"`
	RotateBlockedBy    string `json:"rotateBlockedBy,omitempty"`
}

func fingerprintSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])[:16]
}

// GetTokenStatus returns a redacted view of the signing configuration.
func (h *AuthHandler) GetTokenStatus(c *gin.Context) {
	secret := strings.TrimSpace(common.JwtSecret)
	status := TokenStatus{
		Algorithm:          "HS256",
		SecretFingerprint:  fingerprintSecret(secret),
		SecretSource:       model.JWTSecretSource(),
		SecretLength:       len(secret),
		ExpirationHours:    int(common.CookieExpirationSeconds / 3600),
		CookieMaxAgeSecond: common.CookieExpirationSeconds,
		Rotatable:          true,
	}
	// A key injected through JWT_SECRET is reapplied by ensureJWTSecret on every
	// settings read, so rotating from the console would silently revert.
	if status.SecretSource == "database" && common.IsSectionManaged("jwtSecret") {
		status.Rotatable = false
		status.RotateBlockedBy = "environment"
	}
	c.JSON(http.StatusOK, status)
}

// RotateJWTSecret generates a new signing key, persists it and makes it live.
// Response carries the new fingerprint so the operator can verify a second
// replica picked it up after a restart.
func (h *AuthHandler) RotateJWTSecret(c *gin.Context) {
	var body struct {
		Confirm string `json:"confirm"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if strings.TrimSpace(body.Confirm) != "ROTATE" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "confirmation required: send {\"confirm\":\"ROTATE\"}",
		})
		return
	}
	if model.JWTSecretSource() == "database" && common.IsSectionManaged("jwtSecret") {
		c.JSON(http.StatusConflict, gin.H{
			"error": "the signing key is managed by the JWT_SECRET environment variable; change it there and restart",
		})
		return
	}

	secret, err := generateJWTSecret()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate signing key"})
		return
	}
	if err := model.SaveJWTSecret(secret); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to persist signing key: " + err.Error()})
		return
	}
	h.manager.SetJWTSecret(secret)

	c.JSON(http.StatusOK, gin.H{
		"secretFingerprint": fingerprintSecret(secret),
		"rotatedAt":         time.Now().UTC().Format(time.RFC3339),
		"sessionsRevoked":   true,
	})
}

// generateJWTSecret returns a 256-bit URL-safe key.
func generateJWTSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
