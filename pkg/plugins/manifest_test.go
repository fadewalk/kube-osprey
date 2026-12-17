package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidPluginID(t *testing.T) {
	valid := []string{
		"a", "0", "9", "my-plugin", "a--b", "plugin1", "1a2b-3c",
		strings.Repeat("a", 64),
	}
	for _, id := range valid {
		if !validPluginID(id) {
			t.Errorf("validPluginID(%q) = false, want true", id)
		}
	}
	invalid := []string{
		"", ".", "..", "../evil", "a/b", `..\x`, "/etc/plugins", "-abc", "abc-",
		"ABC", "My-Plugin", "a b", "a_b", "café", "a\nb", "a.",
		strings.Repeat("a", 65),
	}
	for _, id := range invalid {
		if validPluginID(id) {
			t.Errorf("validPluginID(%q) = true, want false", id)
		}
	}
}

func TestValidThemeID(t *testing.T) {
	valid := []string{"dark", "high-contrast", "t2", "a-b-c", "0"}
	for _, id := range valid {
		if !validThemeID(id) {
			t.Errorf("validThemeID(%q) = false, want true", id)
		}
	}
	invalid := []string{"", "-dark", "dark-", "Dark", "d k", "../x", "a/b"}
	for _, id := range invalid {
		if validThemeID(id) {
			t.Errorf("validThemeID(%q) = true, want false", id)
		}
	}
}

func TestValidAssetPath(t *testing.T) {
	valid := []string{"main.js", "assets/main.css", "deep/nested/a.js", "assets", "9.js"}
	for _, name := range valid {
		if !validAssetPath(name) {
			t.Errorf("validAssetPath(%q) = false, want true", name)
		}
	}
	invalid := []string{
		"", ".", "..", "./x", "../x", "../../etc/passwd", "/etc/passwd", "/x",
		"dir/", "dir/./x", "dir/../x", `..\x`, "a\\b", "a\x00b", "a:b", "a#b",
		"a?b", "a%b",
	}
	for _, name := range invalid {
		if validAssetPath(name) {
			t.Errorf("validAssetPath(%q) = true, want false", name)
		}
	}
}

func TestManifestValidate(t *testing.T) {
	if err := baseManifest().validate(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	prerelease := baseManifest()
	prerelease.Version = "1.2.3-rc.1"
	if err := prerelease.validate(); err != nil {
		t.Fatalf("prerelease semver rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(m *Manifest)
	}{
		{"schema version 0", func(m *Manifest) { m.SchemaVersion = 0 }},
		{"schema version 2", func(m *Manifest) { m.SchemaVersion = 2 }},
		{"traversal id", func(m *Manifest) { m.ID = "../evil" }},
		{"slash id", func(m *Manifest) { m.ID = "a/b" }},
		{"backslash id", func(m *Manifest) { m.ID = `..\x` }},
		{"empty id", func(m *Manifest) { m.ID = "" }},
		{"uppercase id", func(m *Manifest) { m.ID = "Nope" }},
		{"empty name", func(m *Manifest) { m.Name = "" }},
		{"blank name", func(m *Manifest) { m.Name = "   " }},
		{"overlong name", func(m *Manifest) { m.Name = strings.Repeat("n", 129) }},
		{"non semver version", func(m *Manifest) { m.Version = "one" }},
		{"v prefixed version", func(m *Manifest) { m.Version = "v1.2.3" }},
		{"partial version", func(m *Manifest) { m.Version = "1.2" }},
		{"overlong version", func(m *Manifest) { m.Version = "1.2.3+" + strings.Repeat("b", 129) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := baseManifest()
			tc.mutate(&m)
			if err := m.validate(); err == nil {
				t.Fatalf("manifest.validate() = nil, want error for %s", tc.name)
			}
		})
	}
}

func TestCheckCompatibility(t *testing.T) {
	setHostVersion(t, "1.2.3")

	accepts := []struct {
		name     string
		sdk      string
		requires string
	}{
		{"sdk at lower bound", "0.0.6", ">=1.0.0"},
		{"sdk above lower bound", "0.0.7", "^1.0.0"},
		{"exact host range", "0.0.6", "1.2.3"},
		{"open host range", "0.1.0", ">=0.0.1"},
	}
	for _, tc := range accepts {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			if err := checkCompatibility(tc.sdk, Requirements{KubeOsprey: tc.requires}); err != nil {
				t.Fatalf("checkCompatibility(%q, {kubeOsprey: %q}) = %v, want nil", tc.sdk, tc.requires, err)
			}
		})
	}

	rejects := []struct {
		name     string
		sdk      string
		requires string
		wantErr  string
	}{
		{"sdk too old", "0.0.5", ">=1.0.0", "supports SDK"},
		{"sdk empty", "", ">=1.0.0", "sdkVersion is required"},
		{"sdk not semver", "abc", ">=1.0.0", "sdkVersion"},
		{"sdk v prefixed", "v0.0.6", ">=1.0.0", "sdkVersion"},
		{"missing kubeOsprey", "0.0.6", "", "requires.kubeOsprey is required"},
		{"invalid kubeOsprey range", "0.0.6", ">=[[[", "invalid requires.kubeOsprey range"},
		{"unsatisfied kubeOsprey range", "0.0.6", ">=2.0.0", "plugin requires KubeOsprey"},
	}
	for _, tc := range rejects {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			err := checkCompatibility(tc.sdk, Requirements{KubeOsprey: tc.requires})
			if err == nil {
				t.Fatalf("checkCompatibility(%q, {kubeOsprey: %q}) = nil, want error", tc.sdk, tc.requires)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// TestLegacyKiteRequiresRejected pins the removal of the legacy requires.kite
// fallback: a manifest that only declares the old field must fail the host
// compatibility check instead of being silently accepted.
func TestLegacyKiteRequiresRejected(t *testing.T) {
	setHostVersion(t, "1.2.3")
	raw := `{"schemaVersion":1,"id":"legacy-plugin","name":"Legacy","version":"1.0.0",` +
		`"sdkVersion":"0.0.6","entry":"main.js","module":"module.js",` +
		`"requires":{"kite":">=0.3.0"}}`
	var manifest Manifest
	if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if manifest.Requires.KubeOsprey != "" {
		t.Fatalf("legacy requires.kite must not populate KubeOsprey, got %q", manifest.Requires.KubeOsprey)
	}
	if err := manifest.validate(); err != nil {
		t.Fatalf("manifest fields should otherwise be valid: %v", err)
	}
	err := checkCompatibility(manifest.SDKVersion, manifest.Requires)
	if err == nil {
		t.Fatal("manifest with only legacy requires.kite must be rejected, got nil error")
	}
	if !strings.Contains(err.Error(), "requires.kubeOsprey is required") {
		t.Fatalf("error %q does not mention requires.kubeOsprey is required", err.Error())
	}
}

func TestReadManifest(t *testing.T) {
	t.Run("accepts complete manifest", func(t *testing.T) {
		dir := t.TempDir()
		m := manifestData("demo-plugin", "1.0.0", "0.0.6", ">=1.0.0")
		m.Styles = []string{"style.css"}
		m.Themes = []Theme{{ID: "dark", Styles: []string{"dark.css"}}}
		writeManifestFile(t, dir, m)
		for _, asset := range []string{"main.js", "style.css", "dark.css"} {
			if err := os.WriteFile(filepath.Join(dir, asset), []byte("x"), 0o640); err != nil {
				t.Fatal(err)
			}
		}
		manifest, err := readManifest(dir)
		if err != nil {
			t.Fatalf("readManifest() = %v, want nil", err)
		}
		if manifest.ID != "demo-plugin" || manifest.Version != "1.0.0" {
			t.Fatalf("unexpected manifest identity: %s@%s", manifest.ID, manifest.Version)
		}
		if len(manifest.Themes) != 1 || manifest.Themes[0].ID != "dark" {
			t.Fatalf("unexpected themes: %+v", manifest.Themes)
		}
	})

	t.Run("rejects missing plugin.json", func(t *testing.T) {
		_, err := readManifest(t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "archive must contain plugin.json") {
			t.Fatalf("readManifest() = %v, want missing plugin.json error", err)
		}
	})

	t.Run("rejects oversized plugin.json", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(strings.Repeat("a", 1024*1024+1)), 0o640); err != nil {
			t.Fatal(err)
		}
		_, err := readManifest(dir)
		if err == nil || !strings.Contains(err.Error(), "must not exceed 1 MiB") {
			t.Fatalf("readManifest() = %v, want 1 MiB size error", err)
		}
	})

	t.Run("rejects corrupt plugin.json", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte("not json"), 0o640); err != nil {
			t.Fatal(err)
		}
		_, err := readManifest(dir)
		if err == nil || !strings.Contains(err.Error(), "invalid plugin.json") {
			t.Fatalf("readManifest() = %v, want invalid plugin.json error", err)
		}
	})

	rejections := []struct {
		name    string
		mutate  func(m *Manifest)
		wantErr string
		files   func(t *testing.T, dir string)
	}{
		{
			name:    "missing entry asset",
			mutate:  func(m *Manifest) {},
			wantErr: "missing asset: main.js",
			files:   func(t *testing.T, dir string) {},
		},
		{
			name:    "entry escapes directory",
			mutate:  func(m *Manifest) { m.Entry = "../evil.js" },
			wantErr: "invalid asset path: ../evil.js",
		},
		{
			name:    "entry is absolute path",
			mutate:  func(m *Manifest) { m.Entry = "/etc/evil.js" },
			wantErr: "invalid asset path: /etc/evil.js",
		},
		{
			name:    "missing stylesheet",
			mutate:  func(m *Manifest) { m.Styles = []string{"theme.css"} },
			wantErr: "missing asset: theme.css",
		},
		{
			name:    "stylesheet is a directory",
			mutate:  func(m *Manifest) { m.Styles = []string{"theme.css"} },
			wantErr: "missing asset: theme.css",
			files: func(t *testing.T, dir string) {
				if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte("x"), 0o640); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(dir, "theme.css"), 0o750); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:    "theme id traversal",
			mutate:  func(m *Manifest) { m.Themes = []Theme{{ID: "../t", Styles: []string{"dark.css"}}} },
			wantErr: "invalid theme ID: ../t",
		},
		{
			name:    "theme id leading hyphen",
			mutate:  func(m *Manifest) { m.Themes = []Theme{{ID: "-dark", Styles: []string{"dark.css"}}} },
			wantErr: "invalid theme ID: -dark",
		},
		{
			name: "duplicate theme ids",
			mutate: func(m *Manifest) {
				m.Themes = []Theme{{ID: "dark", Styles: []string{"dark.css"}}, {ID: "dark", Styles: []string{"dark2.css"}}}
			},
			wantErr: "duplicate theme ID: dark",
		},
		{
			name:    "theme without stylesheets",
			mutate:  func(m *Manifest) { m.Themes = []Theme{{ID: "dark"}} },
			wantErr: "must list at least one stylesheet",
		},
		{
			name:    "missing theme stylesheet",
			mutate:  func(m *Manifest) { m.Themes = []Theme{{ID: "dark", Styles: []string{"dark.css"}}} },
			wantErr: "missing asset: dark.css",
			files: func(t *testing.T, dir string) {
				if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte("x"), 0o640); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tc := range rejections {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			m := manifestData("demo-plugin", "1.0.0", "0.0.6", ">=1.0.0")
			tc.mutate(&m)
			writeManifestFile(t, dir, m)
			if tc.files == nil {
				if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte("x"), 0o640); err != nil {
					t.Fatal(err)
				}
			} else {
				tc.files(t, dir)
			}
			_, err := readManifest(dir)
			if err == nil {
				t.Fatalf("readManifest() = nil, want error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}
