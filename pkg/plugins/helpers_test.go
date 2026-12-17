package plugins

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/version"
)

// setPluginDir points common.PluginDir at a fresh temporary directory and
// restores the original value when the test finishes.
func setPluginDir(t *testing.T) string {
	t.Helper()
	original := common.PluginDir
	dir := t.TempDir()
	common.PluginDir = dir
	t.Cleanup(func() { common.PluginDir = original })
	return dir
}

// setHostVersion pins version.Version so requires.kubeOsprey checks are
// deterministic (the default "dev" bypasses the host range check).
func setHostVersion(t *testing.T, v string) { //nolint:unparam // explicit version keeps the pin visible at call sites
	t.Helper()
	original := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = original })
}

// newTestDB swaps model.DB for an isolated sqlite database containing only the
// plugin table, and restores the original value when the test finishes.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "plugins-test.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Plugin{}); err != nil {
		t.Fatalf("migrate plugin table: %v", err)
	}
	original := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = original })
	return db
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func baseManifest() Manifest {
	return Manifest{
		SchemaVersion: 1,
		ID:            "sample-plugin",
		Name:          "Sample Plugin",
		Version:       "1.2.3",
		SDKVersion:    "0.0.6",
		Requires:      Requirements{KubeOsprey: ">=1.0.0"},
		Entry:         "main.js",
		Module:        "module.js",
	}
}

func manifestData(id, ver, sdk, requires string) Manifest {
	m := baseManifest()
	m.ID = id
	m.Version = ver
	m.SDKVersion = sdk
	m.Requires = Requirements{KubeOsprey: requires}
	return m
}

func writeManifestJSON(t *testing.T, m Manifest) string {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return string(data)
}

func writeManifestFile(t *testing.T, dir string, m Manifest) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(writeManifestJSON(t, m)), 0o640); err != nil {
		t.Fatalf("write plugin.json: %v", err)
	}
}

type archiveEntry struct {
	Name     string
	Data     string
	Typeflag byte
	Linkname string
}

func buildTarGz(t *testing.T, entries []archiveEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzipWriter := gzip.NewWriter(&buf)
	tarWriter := tar.NewWriter(gzipWriter)
	for _, entry := range entries {
		typeflag := entry.Typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{
			Name:     entry.Name,
			Typeflag: typeflag,
			Linkname: entry.Linkname,
			Mode:     0o640,
		}
		if typeflag == tar.TypeReg {
			header.Size = int64(len(entry.Data))
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			t.Fatalf("write tar header for %s: %v", entry.Name, err)
		}
		if header.Size > 0 {
			if _, err := tarWriter.Write([]byte(entry.Data)); err != nil {
				t.Fatalf("write tar data for %s: %v", entry.Name, err)
			}
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

func buildPluginArchiveFull(t *testing.T, id, ver, sdk, requires string, extra ...archiveEntry) []byte {
	t.Helper()
	entries := append([]archiveEntry{
		{Name: "plugin.json", Data: writeManifestJSON(t, manifestData(id, ver, sdk, requires))},
		{Name: "main.js", Data: "export default {};"},
	}, extra...)
	return buildTarGz(t, entries)
}

func buildPluginArchive(t *testing.T, id, ver string, extra ...archiveEntry) []byte {
	t.Helper()
	return buildPluginArchiveFull(t, id, ver, "0.0.6", ">=1.0.0", extra...)
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}
