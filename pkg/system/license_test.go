package system

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/model"
)

func TestParseLicenseAcceptsRawJSON(t *testing.T) {
	content := `{"licensee":"Fadewalk","expiresAt":"2027-12-01T00:00:00Z","maxNodes":50,"features":["multi-cluster"]}`
	payload, fingerprint, err := parseLicense(content)
	if err != nil {
		t.Fatalf("parseLicense() error = %v", err)
	}
	if payload.Licensee != "Fadewalk" {
		t.Errorf("Licensee = %q, want Fadewalk", payload.Licensee)
	}
	if payload.MaxNodes != 50 {
		t.Errorf("MaxNodes = %d, want 50", payload.MaxNodes)
	}
	if len(fingerprint) != 16 {
		t.Errorf("fingerprint length = %d, want 16", len(fingerprint))
	}
}

func TestParseLicenseAcceptsBase64JSON(t *testing.T) {
	raw := `{"licensee":"Acme","expiresAt":"2028-01-01T00:00:00Z","maxNodes":10}`
	content := base64.StdEncoding.EncodeToString([]byte(raw))
	payload, _, err := parseLicense(content)
	if err != nil {
		t.Fatalf("parseLicense() error = %v", err)
	}
	if payload.Licensee != "Acme" {
		t.Errorf("Licensee = %q, want Acme", payload.Licensee)
	}
}

func TestParseLicenseRejectsInvalidPayloads(t *testing.T) {
	cases := map[string]string{
		"empty":            "   ",
		"missing licensee": `{"expiresAt":"2027-12-01T00:00:00Z"}`,
		"bad expiry":       `{"licensee":"A","expiresAt":"next year"}`,
		"negative nodes":   `{"licensee":"A","expiresAt":"2027-12-01T00:00:00Z","maxNodes":-1}`,
		"not json":         "!!!not-base64!!!",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := parseLicense(content); err == nil {
				t.Fatalf("parseLicense(%q) expected error", content)
			}
		})
	}
}

func TestLicenseToViewStatus(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name    string
		expires time.Time
		want    string
	}{
		{"active", now.AddDate(1, 0, 0), LicenseStatusActive},
		{"expiring", now.AddDate(0, 0, 10), LicenseStatusExpiring},
		{"expired", now.AddDate(0, 0, -1), LicenseStatusExpired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			license := &model.License{
				Licensee:  "Acme",
				ExpiresAt: tc.expires,
				MaxNodes:  5,
			}
			view := licenseToView(license)
			if view.Status != tc.want {
				t.Fatalf("Status = %q, want %q", view.Status, tc.want)
			}
			if view.Features == nil {
				t.Fatal("Features must be an empty slice, not nil, so the UI can map over it")
			}
		})
	}
}

func TestCommunityViewHasNoExpiry(t *testing.T) {
	view := communityView()
	if view.Status != LicenseStatusCommunity {
		t.Errorf("Status = %q, want %q", view.Status, LicenseStatusCommunity)
	}
	if view.DaysRemaining != 0 {
		t.Errorf("DaysRemaining = %d, want 0", view.DaysRemaining)
	}
}
