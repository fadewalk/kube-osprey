package auth

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
)

// TestBootstrapFinopsCostDisplayCapability pins the login-free capability bit:
// /bootstrap mirrors the stored finops cost display setting so the UI can hide
// money columns before any authenticated call happens.
func TestBootstrapFinopsCostDisplayCapability(t *testing.T) {
	setupAuthIntegrationDB(t)
	gin.SetMode(gin.TestMode)
	handler := NewAuthHandler()
	router := gin.New()
	router.GET("/bootstrap", handler.Bootstrap)

	bootstrap := func() bootstrapCapabilities {
		t.Helper()
		response := performAuthRequest(router, http.MethodGet, "/bootstrap", "", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("bootstrap status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload bootstrapResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decoding bootstrap response: %v", err)
		}
		return payload.Capabilities
	}

	// The fixture row is created with the column default: cost display on.
	if !model.IsFinopsCostDisplayEnabled() {
		t.Fatalf("IsFinopsCostDisplayEnabled() = false on the fixture row, want the true default")
	}
	if capabilities := bootstrap(); !capabilities.FinopsCostDisplayEnabled {
		t.Fatalf("default capabilities = %+v, want finopsCostDisplayEnabled true", capabilities)
	}

	// The same update the settings PUT handler performs flips the bit.
	if _, err := model.UpdateGeneralSetting(map[string]interface{}{"finops_cost_display_enabled": false}); err != nil {
		t.Fatalf("disabling finops cost display: %v", err)
	}
	if capabilities := bootstrap(); capabilities.FinopsCostDisplayEnabled {
		t.Fatalf("capabilities after disable = %+v, want finopsCostDisplayEnabled false", capabilities)
	}

	if _, err := model.UpdateGeneralSetting(map[string]interface{}{"finops_cost_display_enabled": true}); err != nil {
		t.Fatalf("re-enabling finops cost display: %v", err)
	}
	if capabilities := bootstrap(); !capabilities.FinopsCostDisplayEnabled {
		t.Fatalf("capabilities after re-enable = %+v, want finopsCostDisplayEnabled true", capabilities)
	}
}
