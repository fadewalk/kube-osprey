package plugins

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNPMSourceFromURL(t *testing.T) {
	cases := []struct {
		address string
		want    *npmSource
	}{
		{
			address: "https://registry.npmjs.org/my-plugin/-/my-plugin-1.0.0.tgz",
			want:    &npmSource{PackageName: "my-plugin", Registry: "npmjs"},
		},
		{
			address: "https://registry.npmjs.org/@scope/my-plugin/-/my-plugin-1.0.0.tgz",
			want:    &npmSource{PackageName: "@scope/my-plugin", Registry: "npmjs"},
		},
		{
			address: "http://registry.npmmirror.com/pkg-one/-/pkg-one-0.1.2.tgz",
			want:    &npmSource{PackageName: "pkg-one", Registry: "npmmirror"},
		},
		// Encoded traversal in the package name must not parse as a package.
		{address: "https://registry.npmjs.org/..%2Fevil/-/pkg-1.0.0.tgz", want: nil},
		// Unknown registries are rejected.
		{address: "https://evil.example.com/pkg/-/pkg-1.0.0.tgz", want: nil},
		// Non-tarball suffixes are rejected.
		{address: "https://registry.npmjs.org/pkg/-/pkg-1.0.0.zip", want: nil},
		{address: "https://registry.npmjs.org/pkg/-/pkg-1.0.0", want: nil},
		// URLs without the npm tarball layout are rejected.
		{address: "https://registry.npmjs.org/pkg-1.0.0.tgz", want: nil},
		{address: "https://registry.npmjs.org/", want: nil},
		// Non-HTTP schemes and garbage are rejected.
		{address: "ftp://registry.npmjs.org/pkg/-/pkg-1.0.0.tgz", want: nil},
		{address: "", want: nil},
		{address: "not a url", want: nil},
		// Uppercase package names violate the npm pattern.
		{address: "https://registry.npmjs.org/PKG/-/pkg-1.0.0.tgz", want: nil},
		// Overlong package names are rejected.
		{
			address: "https://registry.npmjs.org/" + strings.Repeat("a", 215) + "/-/a-1.0.0.tgz",
			want:    nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.address, func(t *testing.T) {
			got := npmSourceFromURL(tc.address)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("npmSourceFromURL(%q) = %+v, want nil", tc.address, got)
				}
				return
			}
			if got == nil || got.PackageName != tc.want.PackageName || got.Registry != tc.want.Registry {
				t.Fatalf("npmSourceFromURL(%q) = %+v, want %+v", tc.address, got, tc.want)
			}
		})
	}
}

func TestReadNPMMetadataRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name     string
		pkg      string
		registry string
		version  string
		wantErr  string
	}{
		{"empty package name", "", "npmjs", "1.0.0", "enter an npm package name"},
		{"traversal package name", "../evil", "npmjs", "1.0.0", "enter an npm package name"},
		{"uppercase package name", "My-Plugin", "npmjs", "1.0.0", "enter an npm package name"},
		{"overlong package name", strings.Repeat("a", 215), "npmjs", "1.0.0", "enter an npm package name"},
		{"non semver version", "my-plugin", "npmjs", "abc", "semantic version"},
		{"v prefixed version", "my-plugin", "npmjs", "v1.0.0", "semantic version"},
		{"empty version", "my-plugin", "npmjs", "", "semantic version"},
		{"overlong version", "my-plugin", "npmjs", strings.Repeat("9", 129), "semantic version"},
		{"unknown registry", "my-plugin", "unknown", "1.0.0", "registry must be npmjs or npmmirror"},
		{"empty registry", "my-plugin", "", "1.0.0", "registry must be npmjs or npmmirror"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readNPMMetadata(context.Background(), tc.pkg, tc.registry, tc.version)
			if err == nil {
				t.Fatalf("readNPMMetadata(%q, %q, %q) = nil, want error", tc.pkg, tc.registry, tc.version)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestValidatePluginURL(t *testing.T) {
	valid := []string{
		"https://example.com/plugin.tar.gz",
		"http://example.com/plugin.tar.gz",
		"https://192.168.1.10:8080/plugin.tar.gz",
	}
	for _, address := range valid {
		if err := validatePluginURL(address); err != nil {
			t.Errorf("validatePluginURL(%q) = %v, want nil", address, err)
		}
	}
	invalid := []string{
		"",
		"ftp://example.com/plugin.tar.gz",
		"file:///etc/passwd",
		"https://user@example.com/plugin.tar.gz",
		"https://user:pass@example.com/plugin.tar.gz",
		"https://example.com/plugin.tar.gz#fragment",
		"https://",
		"example.com/plugin.tar.gz",
		"not a url",
		"https://example.com/" + strings.Repeat("a", 2049),
	}
	for _, address := range invalid {
		if err := validatePluginURL(address); err == nil {
			t.Errorf("validatePluginURL(%q) = nil, want error", address)
		}
	}
}

func catalogJSON(entries ...string) string {
	return "{\"plugins\":[" + strings.Join(entries, ",") + "]}"
}

func catalogEntry(id, name, ver, sdk, requires, rawURL, sha string) string {
	return fmt.Sprintf(
		`{"id":%q,"name":%q,"version":%q,"sdkVersion":%q,"url":%q,"sha256":%q,"requires":{"kubeOsprey":%q}}`,
		id, name, ver, sdk, rawURL, sha, requires)
}

func serveCatalog(t *testing.T, body string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestReadCatalog(t *testing.T) {
	setHostVersion(t, "1.2.3")
	shaUpper := strings.Repeat("AB", 32)
	shaLower := strings.Repeat("cd", 32)
	entry := catalogEntry("plugin-a", "Plugin A", "1.0.0", "0.0.6", ">=1.0.0", "https://example.com/a.tar.gz", shaUpper)

	t.Run("accepts valid entries and normalizes digest case", func(t *testing.T) {
		body := catalogJSON(
			entry,
			catalogEntry("plugin-b", "Plugin B", "2.0.0", "0.0.7", ">=1.1.0", "https://example.com/b.tar.gz", shaLower),
		)
		plugins, err := readCatalog(context.Background(), serveCatalog(t, body))
		if err != nil {
			t.Fatalf("readCatalog() = %v, want nil", err)
		}
		if len(plugins) != 2 {
			t.Fatalf("plugin count = %d, want 2", len(plugins))
		}
		if plugins[0].SHA256 != strings.ToLower(shaUpper) {
			t.Fatalf("SHA256 = %q, want lowercased %q", plugins[0].SHA256, strings.ToLower(shaUpper))
		}
		for i, plugin := range plugins {
			if plugin.Error != "" {
				t.Fatalf("plugin %d unexpectedly incompatible: %s", i, plugin.Error)
			}
		}
	})

	t.Run("accepts empty catalog", func(t *testing.T) {
		plugins, err := readCatalog(context.Background(), serveCatalog(t, `{"plugins":[]}`))
		if err != nil {
			t.Fatalf("readCatalog() = %v, want nil", err)
		}
		if plugins == nil || len(plugins) != 0 {
			t.Fatalf("plugins = %+v, want empty non-nil slice", plugins)
		}
	})

	t.Run("flags incompatible sdk without failing the catalog", func(t *testing.T) {
		body := catalogJSON(catalogEntry("old-plugin", "Old", "1.0.0", "0.0.1", ">=1.0.0", "https://example.com/a.tar.gz", shaUpper))
		plugins, err := readCatalog(context.Background(), serveCatalog(t, body))
		if err != nil {
			t.Fatalf("readCatalog() = %v, want nil", err)
		}
		if plugins[0].Error == "" || !strings.Contains(plugins[0].Error, "SDK") {
			t.Fatalf("plugin error = %q, want SDK incompatibility", plugins[0].Error)
		}
	})

	t.Run("flags unsatisfied host requirement", func(t *testing.T) {
		body := catalogJSON(catalogEntry("future-plugin", "Future", "1.0.0", "0.0.6", ">=9.0.0", "https://example.com/a.tar.gz", shaUpper))
		plugins, err := readCatalog(context.Background(), serveCatalog(t, body))
		if err != nil {
			t.Fatalf("readCatalog() = %v, want nil", err)
		}
		if plugins[0].Error == "" || !strings.Contains(plugins[0].Error, "plugin requires KubeOsprey") {
			t.Fatalf("plugin error = %q, want unsatisfied host requirement", plugins[0].Error)
		}
	})

	t.Run("flags entry without requires.kubeOsprey", func(t *testing.T) {
		body := fmt.Sprintf(`{"plugins":[{"id":"no-requires","name":"No Requires","version":"1.0.0",`+
			`"sdkVersion":"0.0.6","url":"https://example.com/a.tar.gz","sha256":%q}]}`, shaUpper)
		plugins, err := readCatalog(context.Background(), serveCatalog(t, body))
		if err != nil {
			t.Fatalf("readCatalog() = %v, want nil", err)
		}
		if plugins[0].Error == "" || !strings.Contains(plugins[0].Error, "requires.kubeOsprey is required") {
			t.Fatalf("plugin error = %q, want missing requires.kubeOsprey", plugins[0].Error)
		}
	})

	rejections := []struct {
		name    string
		body    string
		wantErr string
	}{
		{
			name:    "digest of wrong length",
			body:    catalogJSON(catalogEntry("plugin-a", "Plugin A", "1.0.0", "0.0.6", ">=1.0.0", "https://example.com/a.tar.gz", "abcd")),
			wantErr: "invalid catalog entry",
		},
		{
			name:    "invalid plugin id",
			body:    catalogJSON(catalogEntry("../evil", "Evil", "1.0.0", "0.0.6", ">=1.0.0", "https://example.com/a.tar.gz", shaUpper)),
			wantErr: "invalid catalog entry",
		},
		{
			name:    "empty plugin name",
			body:    catalogJSON(catalogEntry("plugin-a", "  ", "1.0.0", "0.0.6", ">=1.0.0", "https://example.com/a.tar.gz", shaUpper)),
			wantErr: "invalid catalog entry",
		},
		{
			name:    "invalid semantic version",
			body:    catalogJSON(catalogEntry("plugin-a", "Plugin A", "abc", "0.0.6", ">=1.0.0", "https://example.com/a.tar.gz", shaUpper)),
			wantErr: "invalid semantic version",
		},
		{
			name:    "invalid download url",
			body:    catalogJSON(catalogEntry("plugin-a", "Plugin A", "1.0.0", "0.0.6", ">=1.0.0", "ftp://example.com/a.tar.gz", shaUpper)),
			wantErr: "invalid download URL",
		},
		{
			name: "duplicate catalog entry",
			body: catalogJSON(
				catalogEntry("plugin-a", "Plugin A", "1.0.0", "0.0.6", ">=1.0.0", "https://example.com/a.tar.gz", shaUpper),
				catalogEntry("plugin-a", "Plugin A", "1.0.0", "0.0.6", ">=1.0.0", "https://example.com/a.tar.gz", shaUpper),
			),
			wantErr: "duplicate catalog entry",
		},
		{
			name:    "invalid json",
			body:    "not json",
			wantErr: "invalid plugin catalog JSON",
		},
		{
			name:    "oversized catalog body",
			body:    strings.Repeat("a", 2*1024*1024+1),
			wantErr: "could not be read or exceeds",
		},
	}
	for _, tc := range rejections {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			plugins, err := readCatalog(context.Background(), serveCatalog(t, tc.body))
			if err == nil {
				t.Fatalf("readCatalog() = nil, want error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
			if plugins != nil {
				t.Fatalf("plugins = %+v, want nil on error", plugins)
			}
		})
	}
}
