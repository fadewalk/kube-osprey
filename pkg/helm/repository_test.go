package helm

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/stretchr/testify/require"
)

func TestValidateOCIRepositoryURL(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		wantErr string
	}{
		{name: "host and chart path accepted", rawURL: "oci://registry.example.com/charts/app"},
		{name: "tag rejected", rawURL: "oci://registry.example.com/charts/app:1.2.3", wantErr: "must not include a tag or digest"},
		{name: "digest rejected", rawURL: "oci://registry.example.com/charts/app@sha256:abcd", wantErr: "must not include a tag or digest"},
		{name: "missing chart path", rawURL: "oci://registry.example.com", wantErr: "must include a chart path"},
		{name: "bare slash is no chart path", rawURL: "oci://registry.example.com/", wantErr: "must include a chart path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := url.Parse(tt.rawURL)
			require.NoError(t, err)

			err = validateOCIRepositoryURL(parsed)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestListRepositories(t *testing.T) {
	setupHelmTestDB(t)
	router := newHelmTestRouter(t, NewHelmChartHandler())

	t.Run("empty database yields empty list", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/repositories", "")
		require.Equal(t, http.StatusOK, recorder.Code)
		require.JSONEq(t, `[]`, recorder.Body.String())
	})

	t.Run("lists repositories ordered by name", func(t *testing.T) {
		createHelmTestRepository(t, model.HelmRepository{Name: "zeta", URL: "https://charts.zeta.example.com"})
		createHelmTestRepository(t, model.HelmRepository{
			Name:     "alpha",
			URL:      "https://charts.alpha.example.com",
			Username: "deployer",
			Password: model.SecretString("secret-value"),
		})

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/repositories", "")
		require.Equal(t, http.StatusOK, recorder.Code)

		var items []helmRepositoryResponse
		decodeHelmJSON(t, recorder, &items)
		require.Len(t, items, 2)
		require.Equal(t, "alpha", items[0].Name)
		require.Equal(t, "https://charts.alpha.example.com", items[0].URL)
		require.Equal(t, "deployer", items[0].Username)
		require.True(t, items[0].HasAuth)
		require.Equal(t, "zeta", items[1].Name)
		require.False(t, items[1].HasAuth)
		require.NotContains(t, recorder.Body.String(), "secret-value", "passwords must never be serialized")
	})
}

func TestCreateRepositoryValidation(t *testing.T) {
	setupHelmTestDB(t)
	router := newHelmTestRouter(t, NewHelmChartHandler())
	unreachable := closedServerURL(t)

	tests := []struct {
		name     string
		body     string
		wantCode int
		wantErr  string
	}{
		{
			name:     "malformed json",
			body:     `{"name":`,
			wantCode: http.StatusBadRequest,
			wantErr:  "",
		},
		{
			name:     "missing name and url",
			body:     `{}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "required",
		},
		{
			name:     "missing url",
			body:     `{"name":"alpha"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "required",
		},
		{
			name:     "missing name",
			body:     `{"url":"https://charts.example.com"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "required",
		},
		{
			name:     "whitespace only name",
			body:     `{"name":"   ","url":"https://charts.example.com"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "repository name and URL are required",
		},
		{
			name:     "slash in name",
			body:     `{"name":"team/alpha","url":"https://charts.example.com"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "repository name cannot contain /",
		},
		{
			name:     "username without password",
			body:     `{"name":"alpha","url":"https://charts.example.com","username":"deployer"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "repository username and password must be provided together",
		},
		{
			name:     "password without username",
			body:     `{"name":"alpha","url":"https://charts.example.com","password":"secret"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "repository username and password must be provided together",
		},
		{
			name:     "relative url",
			body:     `{"name":"alpha","url":"charts.example.com/repo"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "repository URL must be absolute",
		},
		{
			name:     "unsupported scheme",
			body:     `{"name":"alpha","url":"ftp://charts.example.com/repo"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "repository URL must use http, https, or oci",
		},
		{
			name:     "plainHTTP requires oci",
			body:     `{"name":"alpha","url":"https://charts.example.com/repo","plainHTTP":true}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "plainHTTP is only supported for OCI repositories",
		},
		{
			name:     "oci url with tag",
			body:     `{"name":"alpha","url":"oci://registry.example.com/charts/app:1.2.3","plainHTTP":true}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "oci repository URL must not include a tag or digest",
		},
		{
			name:     "oci url without chart path",
			body:     `{"name":"alpha","url":"oci://registry.example.com"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "must include a chart path",
		},
		{
			name:     "unreachable repository fails connectivity check",
			body:     `{"name":"alpha","url":"` + unreachable + `"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := performHelmRequest(t, router, http.MethodPost, "/admin/api/charts/repositories", tt.body)
			require.Equal(t, tt.wantCode, recorder.Code, recorder.Body.String())
			if tt.wantErr != "" {
				require.Contains(t, recorder.Body.String(), tt.wantErr)
			}

			var count int64
			require.NoError(t, model.DB.Model(&model.HelmRepository{}).Count(&count).Error)
			require.Equal(t, int64(0), count, "a rejected create must not persist a row")
		})
	}
}

func TestCreateRepositoryDuplicateName(t *testing.T) {
	setupHelmTestDB(t)
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	createHelmTestRepository(t, model.HelmRepository{Name: "alpha", URL: server.URL})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodPost, "/admin/api/charts/repositories",
		`{"name":"alpha","url":"`+server.URL+`"}`)
	require.Equal(t, http.StatusConflict, recorder.Code)
	require.Contains(t, recorder.Body.String(), "repository name already exists")
	require.Equal(t, int64(0), server.indexFetches.Load(), "a duplicate is rejected before any connectivity check")

	var count int64
	require.NoError(t, model.DB.Model(&model.HelmRepository{}).Count(&count).Error)
	require.Equal(t, int64(1), count)
}

func TestCreateRepositorySuccess(t *testing.T) {
	setupHelmTestDB(t)
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodPost, "/admin/api/charts/repositories",
		`{"name":"alpha","url":"`+server.URL+`"}`)
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	var created helmRepositoryResponse
	decodeHelmJSON(t, recorder, &created)
	require.NotZero(t, created.ID)
	require.Equal(t, "alpha", created.Name)
	require.Equal(t, server.URL, created.URL)
	require.False(t, created.PlainHTTP)
	require.False(t, created.HasAuth)
	require.NotContains(t, recorder.Body.String(), "password")

	var stored model.HelmRepository
	require.NoError(t, model.DB.Where("name = ?", "alpha").First(&stored).Error)
	require.Equal(t, server.URL, stored.URL)
	require.Equal(t, int64(1), server.indexFetches.Load(), "create must verify repository connectivity")
}

func TestCreateRepositoryWithCredentials(t *testing.T) {
	setupHelmTestDB(t)
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	server.authUser = "deployer"
	server.authPassword = "super-secret"
	router := newHelmTestRouter(t, NewHelmChartHandler())

	t.Run("valid credentials create the repository", func(t *testing.T) {
		body := `{"name":"alpha","url":"` + server.URL + `","username":"deployer","password":"super-secret"}`
		recorder := performHelmRequest(t, router, http.MethodPost, "/admin/api/charts/repositories", body)
		require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

		var created helmRepositoryResponse
		decodeHelmJSON(t, recorder, &created)
		require.Equal(t, "deployer", created.Username)
		require.True(t, created.HasAuth)
		require.NotContains(t, recorder.Body.String(), "super-secret")

		var stored model.HelmRepository
		require.NoError(t, model.DB.Where("name = ?", "alpha").First(&stored).Error)
		require.Equal(t, "deployer", stored.Username)
		require.NotEmpty(t, stored.Password)
	})

	t.Run("wrong credentials fail the connectivity check", func(t *testing.T) {
		// A fresh server URL is required: the index cache is keyed by URL, so
		// the successful create above would otherwise satisfy this request.
		fresh := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
		fresh.authUser = "deployer"
		fresh.authPassword = "super-secret"
		freshRouter := newHelmTestRouter(t, NewHelmChartHandler())

		body := `{"name":"beta","url":"` + fresh.URL + `","username":"deployer","password":"wrong"}`
		recorder := performHelmRequest(t, freshRouter, http.MethodPost, "/admin/api/charts/repositories", body)
		require.Equal(t, http.StatusBadRequest, recorder.Code)
	})
}

func TestDeleteRepository(t *testing.T) {
	setupHelmTestDB(t)
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	handler := NewHelmChartHandler()
	repository := createHelmTestRepository(t, model.HelmRepository{Name: "alpha", URL: server.URL})
	router := newHelmTestRouter(t, handler)

	// Warm every cache tier so deletion must invalidate all of them.
	indexFile, err := handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	_, err = handler.loadChartContent(repository, indexFile.Entries["demo"][0])
	require.NoError(t, err)
	require.Equal(t, int64(1), server.indexFetches.Load())
	require.Equal(t, int64(1), server.archiveFetches.Load())

	t.Run("non numeric id returns 400", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodDelete, "/admin/api/charts/repositories/abc", "")
		require.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("unknown id returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodDelete, "/admin/api/charts/repositories/9999", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
		require.Contains(t, recorder.Body.String(), "repository not found")
	})

	t.Run("existing repository is deleted and caches cleared", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodDelete,
			"/admin/api/charts/repositories/"+strconv.FormatUint(uint64(repository.ID), 10), "")
		require.Equal(t, http.StatusOK, recorder.Code)
		require.JSONEq(t, `{"message":"repository deleted"}`, recorder.Body.String())

		var count int64
		require.NoError(t, model.DB.Model(&model.HelmRepository{}).Count(&count).Error)
		require.Equal(t, int64(0), count)

		again := performHelmRequest(t, router, http.MethodDelete,
			"/admin/api/charts/repositories/"+strconv.FormatUint(uint64(repository.ID), 10), "")
		require.Equal(t, http.StatusNotFound, again.Code)

		_, err := handler.loadRepositoryIndex(repository)
		require.NoError(t, err)
		require.Equal(t, int64(2), server.indexFetches.Load(), "deletion must clear the index cache")

		_, err = handler.loadChartContent(repository, indexFile.Entries["demo"][0])
		require.NoError(t, err)
		require.Equal(t, int64(2), server.archiveFetches.Load(), "deletion must clear the helmutil archive cache")
	})
}
