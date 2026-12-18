package plugins

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/fadewalk/kube-osprey/pkg/model"
)

// TestServeAssetBlocksPathTraversal exercises the plugin asset route with
// malicious path parameters. model.DB is intentionally left nil: every request
// below must be rejected by path validation before any database access, so a
// missing guard would surface as a nil-pointer panic and fail the test.
func TestServeAssetBlocksPathTraversal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pluginDir := setPluginDir(t)
	digest := sha256Hex([]byte("demo"))
	root := filepath.Join(pluginDir, "demo", "1.0.0", digest)
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.js"), []byte("asset-body"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "secret.txt"), []byte("secret"), 0o640); err != nil {
		t.Fatal(err)
	}

	attacks := []struct {
		name   string
		params gin.Params
	}{
		{"parent traversal in asset name", gin.Params{
			{Key: "id", Value: "demo"}, {Key: "version", Value: "1.0.0"},
			{Key: "digest", Value: digest}, {Key: "path", Value: "/../../secret.txt"},
		}},
		{"traversal id", gin.Params{
			{Key: "id", Value: "../demo"}, {Key: "version", Value: "1.0.0"},
			{Key: "digest", Value: digest}, {Key: "path", Value: "/main.js"},
		}},
		{"dotdot version", gin.Params{
			{Key: "id", Value: "demo"}, {Key: "version", Value: ".."},
			{Key: "digest", Value: digest}, {Key: "path", Value: "/main.js"},
		}},
		{"traversal digest", gin.Params{
			{Key: "id", Value: "demo"}, {Key: "version", Value: "1.0.0"},
			{Key: "digest", Value: "../" + digest}, {Key: "path", Value: "/main.js"},
		}},
		{"double slash absolute path", gin.Params{
			{Key: "id", Value: "demo"}, {Key: "version", Value: "1.0.0"},
			{Key: "digest", Value: digest}, {Key: "path", Value: "//etc/passwd"},
		}},
		{"backslash traversal", gin.Params{
			{Key: "id", Value: "demo"}, {Key: "version", Value: "1.0.0"},
			{Key: "digest", Value: digest}, {Key: "path", Value: `/..\secret.txt`},
		}},
	}
	for _, attack := range attacks {
		t.Run(attack.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodGet, "/plugin-assets", nil)
			c.Params = attack.params
			ServeAsset(c)
			// gin defers status writes until a body is written; flush the
			// status set by c.Status(404) so the recorder reports it.
			c.Writer.WriteHeaderNow()
			if recorder.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", recorder.Code)
			}
			if recorder.Body.Len() != 0 {
				t.Fatalf("body = %q, want empty (no leakage)", recorder.Body.String())
			}
		})
	}
}

// TestServeAssetServesInstalledAsset verifies a legitimately installed plugin
// asset is still served after the traversal guards reject malicious requests.
func TestServeAssetServesInstalledAsset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pluginDir := setPluginDir(t)
	db := newTestDB(t)
	digest := sha256Hex([]byte("demo"))
	root := filepath.Join(pluginDir, "demo", "1.0.0", digest)
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.js"), []byte("asset-body"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plugin{ID: "demo", Enabled: true, Version: "1.0.0", Digest: digest}).Error; err != nil {
		t.Fatal(err)
	}

	request := func(id, version, dg, name string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/plugin-assets", nil)
		c.Params = gin.Params{
			{Key: "id", Value: id}, {Key: "version", Value: version},
			{Key: "digest", Value: dg}, {Key: "path", Value: name},
		}
		ServeAsset(c)
		// gin defers status writes until a body is written; flush so the
		// recorder reports the status chosen by the handler.
		c.Writer.WriteHeaderNow()
		return recorder
	}

	recorder := request("demo", "1.0.0", digest, "/main.js")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if recorder.Body.String() != "asset-body" {
		t.Fatalf("body = %q, want asset-body", recorder.Body.String())
	}

	// Unknown digest must 404, not serve arbitrary directories.
	recorder = request("demo", "1.0.0", sha256Hex([]byte("other")), "/main.js")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for unknown digest", recorder.Code)
	}
}

func TestDeleteRejectsInvalidPluginID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// model.DB is intentionally left nil: the ID guard must reject the request
	// before any database access.
	for _, id := range []string{"../evil", "a/b", "", "UPPER", strings.Repeat("a", 65)} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodDelete, "/api/plugins/"+id, nil)
		c.Params = gin.Params{{Key: "id", Value: id}}
		Delete(c)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("Delete(%q) status = %d, want 400", id, recorder.Code)
		}
		if !strings.Contains(recorder.Body.String(), "invalid plugin id") {
			t.Fatalf("Delete(%q) body = %q, want invalid plugin id", id, recorder.Body.String())
		}
	}
}
