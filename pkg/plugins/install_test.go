package plugins

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/model"
)

func TestExtractArchiveAcceptsNormalEntries(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "content")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	archive := buildTarGz(t, []archiveEntry{
		{Name: "./", Typeflag: tar.TypeDir},
		{Name: "assets/", Typeflag: tar.TypeDir},
		{Name: "./main.js", Data: "console.log(1)"},
		{Name: "assets/style.css", Data: "body{}"},
		{Name: "assets/deep/nested.js", Data: "nested"},
	})
	if err := extractArchive(bytes.NewReader(archive), dir); err != nil {
		t.Fatalf("extractArchive() = %v, want nil", err)
	}
	assertFileContent(t, filepath.Join(dir, "main.js"), "console.log(1)")
	assertFileContent(t, filepath.Join(dir, "assets", "style.css"), "body{}")
	assertFileContent(t, filepath.Join(dir, "assets", "deep", "nested.js"), "nested")
	assertDirContainsOnly(t, parent, "content")
}

func TestExtractArchiveRejectsUnsafeEntries(t *testing.T) {
	cases := []struct {
		name  string
		entry archiveEntry
	}{
		{"parent traversal", archiveEntry{Name: "../escape.txt", Data: "x"}},
		{"double parent traversal", archiveEntry{Name: "../../etc/passwd", Data: "x"}},
		{"absolute path", archiveEntry{Name: "/etc/passwd", Data: "x"}},
		{"inner traversal", archiveEntry{Name: "a/../../escape.txt", Data: "x"}},
		{"traversal after dot prefix", archiveEntry{Name: "././../escape.txt", Data: "x"}},
		{"backslash traversal", archiveEntry{Name: `..\x`, Data: "x"}},
		{"traversal directory", archiveEntry{Name: "../dir", Typeflag: tar.TypeDir}},
		{"symlink", archiveEntry{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}},
		{"hardlink", archiveEntry{Name: "hard", Typeflag: tar.TypeLink, Linkname: "/etc/hostname"}},
		{"fifo", archiveEntry{Name: "fifo", Typeflag: tar.TypeFifo}},
		{"char device", archiveEntry{Name: "dev", Typeflag: tar.TypeChar}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			dir := filepath.Join(parent, "content")
			if err := os.Mkdir(dir, 0o750); err != nil {
				t.Fatal(err)
			}
			archive := buildTarGz(t, []archiveEntry{tc.entry})
			if err := extractArchive(bytes.NewReader(archive), dir); err == nil {
				t.Fatalf("extractArchive(%s) = nil, want error", tc.entry.Name)
			}
			// Nothing may be written outside the extraction directory.
			assertDirContainsOnly(t, parent, "content")
		})
	}
}

func TestExtractArchiveRejectsDuplicateEntry(t *testing.T) {
	dir := t.TempDir()
	archive := buildTarGz(t, []archiveEntry{
		{Name: "dup.txt", Data: "one"},
		{Name: "dup.txt", Data: "two"},
	})
	err := extractArchive(bytes.NewReader(archive), dir)
	if err == nil || !strings.Contains(err.Error(), "duplicate or invalid archive entry") {
		t.Fatalf("extractArchive() = %v, want duplicate entry error", err)
	}
}

func TestExtractArchiveRejectsEntryFlood(t *testing.T) {
	dir := t.TempDir()
	entries := make([]archiveEntry, 0, 10001)
	for i := 0; i <= 10000; i++ {
		entries = append(entries, archiveEntry{Name: fmt.Sprintf("f%05d.txt", i)})
	}
	err := extractArchive(bytes.NewReader(buildTarGz(t, entries)), dir)
	if err == nil || !strings.Contains(err.Error(), "10000 entries") {
		t.Fatalf("extractArchive() = %v, want entry count limit error", err)
	}
}

func TestExtractArchiveRejectsNonGzip(t *testing.T) {
	err := extractArchive(bytes.NewReader([]byte("definitely not gzip")), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "must be tar.gz") {
		t.Fatalf("extractArchive() = %v, want tar.gz error", err)
	}
}

// TestExtractArchiveRejectsExpandedSizeBomb declares a tar entry whose header
// size exceeds the expanded limit; the guard must trip on the header alone.
func TestExtractArchiveRejectsExpandedSizeBomb(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	gzipWriter := gzip.NewWriter(&buf)
	tarWriter := tar.NewWriter(gzipWriter)
	header := &tar.Header{
		Name:     "bomb.bin",
		Typeflag: tar.TypeReg,
		Size:     maxExpandedSize + 1,
		Mode:     0o640,
	}
	if err := tarWriter.WriteHeader(header); err != nil {
		t.Fatalf("write bomb header: %v", err)
	}
	if _, err := tarWriter.Write([]byte("truncated")); err != nil {
		t.Fatalf("write bomb body: %v", err)
	}
	// Intentionally do not write the declared body: the size guard must trip
	// while processing the header, before any bytes are extracted.
	_ = tarWriter.Close()
	if err := gzipWriter.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}

	err := extractArchive(bytes.NewReader(buf.Bytes()), dir)
	if err == nil || !strings.Contains(err.Error(), "200 MiB") {
		t.Fatalf("extractArchive() = %v, want expanded size limit error", err)
	}
}

func TestWithArchiveVerifiesDigest(t *testing.T) {
	setPluginDir(t)
	archive := buildPluginArchive(t, "digest-ok", "1.0.0")
	digest := sha256Hex(archive)
	expected := &CatalogPlugin{ID: "digest-ok", Version: "1.0.0", SHA256: strings.ToUpper(digest)}

	var gotManifest Manifest
	var gotDigest string
	var innerErr error
	err := withArchive(bytes.NewReader(archive), expected, func(content string, m Manifest, d string) error {
		gotManifest, gotDigest = m, d
		// The staging directory is removed once withArchive returns, so the
		// staged tree must be inspected from within the callback.
		if _, err := os.Stat(filepath.Join(content, "plugin.json")); err != nil {
			innerErr = fmt.Errorf("staged content missing plugin.json: %w", err)
			return innerErr
		}
		data, err := os.ReadFile(filepath.Join(content, "main.js"))
		if err != nil || string(data) != "export default {};" {
			innerErr = fmt.Errorf("staged main.js = %q (%w), want archived content", data, err)
			return innerErr
		}
		return nil
	})
	if err != nil || innerErr != nil {
		t.Fatalf("withArchive() = %v (inner %v), want nil", err, innerErr)
	}
	if gotManifest.ID != "digest-ok" || gotManifest.Version != "1.0.0" {
		t.Fatalf("unexpected manifest identity: %s@%s", gotManifest.ID, gotManifest.Version)
	}
	if gotDigest != digest {
		t.Fatalf("digest = %q, want %q", gotDigest, digest)
	}
}

func TestWithArchiveRejectsWrongDigest(t *testing.T) {
	setPluginDir(t)
	archive := buildPluginArchive(t, "digest-bad", "1.0.0")
	expected := &CatalogPlugin{ID: "digest-bad", Version: "1.0.0", SHA256: strings.Repeat("0", 64)}
	consumed := false
	err := withArchive(bytes.NewReader(archive), expected, func(string, Manifest, string) error {
		consumed = true
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "SHA256 does not match") {
		t.Fatalf("withArchive() = %v, want digest mismatch error", err)
	}
	if consumed {
		t.Fatal("consume callback must not run for a mismatched digest")
	}
}

func TestWithArchiveRejectsIdentityMismatch(t *testing.T) {
	setPluginDir(t)
	archive := buildPluginArchive(t, "real-plugin", "1.0.0")
	expected := &CatalogPlugin{ID: "different-plugin", Version: "9.9.9", SHA256: sha256Hex(archive)}
	err := withArchive(bytes.NewReader(archive), expected, func(string, Manifest, string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "identity does not match") {
		t.Fatalf("withArchive() = %v, want identity mismatch error", err)
	}
}

func TestWithArchiveRejectsOversizedArchive(t *testing.T) {
	setPluginDir(t)
	consumed := false
	err := withArchive(io.LimitReader(zeroReader{}, maxArchiveSize+1), nil, func(string, Manifest, string) error {
		consumed = true
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "exceeds 50 MiB") {
		t.Fatalf("withArchive() = %v, want archive size limit error", err)
	}
	if consumed {
		t.Fatal("consume callback must not run for an oversized archive")
	}
}

func TestWithArchiveFindsNestedPluginJSON(t *testing.T) {
	setPluginDir(t)
	archive := buildTarGz(t, []archiveEntry{
		{Name: "package/dist/plugin.json", Data: writeManifestJSON(t, manifestData("nested-plugin", "1.0.0", "0.0.6", ">=1.0.0"))},
		{Name: "package/dist/main.js", Data: "export default {};"},
	})
	var gotContent string
	if err := withArchive(bytes.NewReader(archive), nil, func(content string, _ Manifest, _ string) error {
		gotContent = content
		return nil
	}); err != nil {
		t.Fatalf("withArchive() = %v, want nil", err)
	}
	if filepath.Base(gotContent) != "dist" || filepath.Base(filepath.Dir(gotContent)) != "package" {
		t.Fatalf("content root = %q, want package/dist", gotContent)
	}
}

func TestWithArchivePrefersRootManifest(t *testing.T) {
	setPluginDir(t)
	root := writeManifestJSON(t, manifestData("root-plugin", "1.0.0", "0.0.6", ">=1.0.0"))
	nested := writeManifestJSON(t, manifestData("nested-plugin", "1.0.0", "0.0.6", ">=1.0.0"))
	archive := buildTarGz(t, []archiveEntry{
		{Name: "plugin.json", Data: root},
		{Name: "package/plugin.json", Data: nested},
		{Name: "main.js", Data: "export default {};"},
	})
	var gotID string
	if err := withArchive(bytes.NewReader(archive), nil, func(_ string, m Manifest, _ string) error {
		gotID = m.ID
		return nil
	}); err != nil {
		t.Fatalf("withArchive() = %v, want nil", err)
	}
	if gotID != "root-plugin" {
		t.Fatalf("manifest ID = %q, want root-plugin to take precedence", gotID)
	}
}

func TestInstallArchiveInstallsAndReplaces(t *testing.T) {
	pluginDir := setPluginDir(t)
	db := newTestDB(t)
	setHostVersion(t, "1.2.3")

	archive := buildPluginArchive(t, "demo-plugin", "1.0.0")
	digest := sha256Hex(archive)
	id, err := installArchive(bytes.NewReader(archive), nil, true)
	if err != nil {
		t.Fatalf("installArchive() = %v, want nil", err)
	}
	if id != "demo-plugin" {
		t.Fatalf("installed id = %q, want demo-plugin", id)
	}

	var record model.Plugin
	if err := db.First(&record, "id = ?", "demo-plugin").Error; err != nil {
		t.Fatalf("load installed record: %v", err)
	}
	if record.Version != "1.0.0" || record.Digest != digest || !record.Enabled || record.DownloadURL != "" {
		t.Fatalf("unexpected record: %+v", record)
	}
	assertFileContent(t, filepath.Join(pluginDir, "demo-plugin", "1.0.0", digest, "main.js"), "export default {};")
	if _, err := os.Stat(filepath.Join(pluginDir, "demo-plugin", "1.0.0", digest, "plugin.json")); err != nil {
		t.Fatalf("installed plugin.json missing: %v", err)
	}
	// The staging directory must be cleaned up.
	assertDirContainsOnly(t, pluginDir, "demo-plugin")

	// Re-publishing the same version with different content must be rejected.
	tampered := buildPluginArchive(t, "demo-plugin", "1.0.0", archiveEntry{Name: "extra.txt", Data: "x"})
	if _, err := installArchive(bytes.NewReader(tampered), nil, true); err == nil ||
		!strings.Contains(err.Error(), "already installed with different content") {
		t.Fatalf("installArchive(tampered) = %v, want digest conflict error", err)
	}
	var count int64
	if err := db.Model(&model.Plugin{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("plugin row count = %d, want 1", count)
	}
	assertDirContainsOnly(t, pluginDir, "demo-plugin")

	// Upgrading to a new version must replace the previous version's assets.
	upgrade := buildPluginArchive(t, "demo-plugin", "1.0.1")
	if _, err := installArchive(bytes.NewReader(upgrade), nil, false); err != nil {
		t.Fatalf("installArchive(upgrade) = %v, want nil", err)
	}
	var upgraded model.Plugin
	if err := db.First(&upgraded, "id = ?", "demo-plugin").Error; err != nil {
		t.Fatal(err)
	}
	if upgraded.Version != "1.0.1" || upgraded.Enabled {
		t.Fatalf("unexpected upgraded record: %+v", upgraded)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "demo-plugin", "1.0.0")); !os.IsNotExist(err) {
		t.Fatalf("old version directory still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "demo-plugin", "1.0.1", sha256Hex(upgrade), "main.js")); err != nil {
		t.Fatalf("upgraded assets missing: %v", err)
	}
}

func TestInstallArchiveRejectsUnsafeInstalls(t *testing.T) {
	cases := []struct {
		name    string
		archive func(t *testing.T) []byte
		wantErr string
	}{
		{
			name: "traversal entry",
			archive: func(t *testing.T) []byte {
				return buildPluginArchive(t, "demo-plugin", "1.0.0", archiveEntry{Name: "../evil.sh", Data: "x"})
			},
			wantErr: "unsafe archive path",
		},
		{
			name: "deep traversal entry",
			archive: func(t *testing.T) []byte {
				return buildPluginArchive(t, "demo-plugin", "1.0.0", archiveEntry{Name: "../../../evil-escape.txt", Data: "x"})
			},
			wantErr: "unsafe archive path",
		},
		{
			name:    "traversal id",
			archive: func(t *testing.T) []byte { return buildPluginArchive(t, "../evil", "1.0.0") },
			wantErr: "plugin ID must be",
		},
		{
			name:    "slash id",
			archive: func(t *testing.T) []byte { return buildPluginArchive(t, "a/b", "1.0.0") },
			wantErr: "plugin ID must be",
		},
		{
			name: "unsatisfied host requirement",
			archive: func(t *testing.T) []byte {
				return buildPluginArchiveFull(t, "demo-plugin", "1.0.0", "0.0.6", ">=9.0.0")
			},
			wantErr: "plugin requires KubeOsprey",
		},
		{
			name: "sdk too old",
			archive: func(t *testing.T) []byte {
				return buildPluginArchiveFull(t, "demo-plugin", "1.0.0", "0.0.5", ">=1.0.0")
			},
			wantErr: "supports SDK",
		},
		{
			name:    "missing kubeOsprey requirement",
			archive: func(t *testing.T) []byte { return buildPluginArchiveFull(t, "demo-plugin", "1.0.0", "0.0.6", "") },
			wantErr: "requires.kubeOsprey is required",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pluginDir := setPluginDir(t)
			db := newTestDB(t)
			setHostVersion(t, "1.2.3")

			if _, err := installArchive(bytes.NewReader(tc.archive(t)), nil, true); err == nil {
				t.Fatalf("installArchive() = nil, want error containing %q", tc.wantErr)
			} else if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}

			var count int64
			if err := db.Model(&model.Plugin{}).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatalf("plugin row count = %d, want 0", count)
			}
			// No staging leftovers and no escaped files.
			entries, err := os.ReadDir(pluginDir)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".install-") {
					t.Fatalf("stale staging directory %q left behind", entry.Name())
				}
				if strings.Contains(entry.Name(), "evil") {
					t.Fatalf("malicious file %q written into plugin directory", entry.Name())
				}
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(pluginDir), "evil.sh")); !os.IsNotExist(err) {
				t.Fatalf("escaped file written next to plugin directory: %v", err)
			}
		})
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != want {
		t.Fatalf("content of %s = %q, want %q", path, data, want)
	}
}

func assertDirContainsOnly(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if len(got) != len(want) {
		t.Fatalf("dir %s contains %v, want %v", dir, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dir %s contains %v, want %v", dir, got, want)
		}
	}
}
