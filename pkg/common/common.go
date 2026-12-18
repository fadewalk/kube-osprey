package common

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"k8s.io/klog/v2"
)

const (
	JWTExpirationSeconds = 24 * 60 * 60 // 24 hours
	DefaultJWTSecret     = "kube-osprey-default-jwt-secret-key-change-in-production"

	NodeTerminalPodName    = "kube-osprey-node-terminal-agent"
	KubectlTerminalPodName = "kube-osprey-kubectl-agent"

	// DefaultPluginCatalogURL is the fallback when no catalog URL is configured
	// in settings; empty by default so no upstream server is contacted unless
	// an admin configures one.
	DefaultPluginCatalogURL = ""

	KubectlAnnotation = "kubectl.kubernetes.io/last-applied-configuration"

	// db connection max idle time
	DBMaxIdleTime  = 10 * time.Minute
	DBMaxOpenConns = 100
	DBMaxIdleConns = 10
)

var (
	Port        = "8080"
	TLSCertFile = ""
	TLSKeyFile  = ""
	JwtSecret   = DefaultJWTSecret
	Host        = ""
	Base        = ""

	NodeTerminalImage    = "busybox:latest"
	KubectlTerminalImage = "zzde/kubectl:latest"
	ClusterAgentImage    = "ghcr.io/fadewalk/kube-osprey:latest"
	DBType               = "sqlite"
	DBDSN                = "dev.db"
	PluginDir            = "data/plugins"
	PluginDevURL         = ""

	// ExternalURL is the externally reachable base URL of this console
	// (KUBE_OSPREY_EXTERNAL_URL, e.g. https://osprey.example.com). It is used
	// to build absolute deep links for outbound notifications; empty disables
	// them and receivers only get the relative UI path.
	ExternalURL = ""

	EncryptKey = "kube-osprey-default-encryption-key-change-in-production"

	AllNamespaces = "_all"

	AnonymousUserEnabled = false

	// MCPEnabled is the bootstrap default for the built-in MCP server,
	// seeded into the general setting on first run; runtime state is DB-driven.
	MCPEnabled = false
	// MCPRateLimitPerMinute bounds tool calls per user per minute.
	MCPRateLimitPerMinute = 60

	CookieExpirationSeconds = 2 * JWTExpirationSeconds // double jwt

	DisableGZIP        = true
	EnableVersionCheck = true

	// CORSAllowedOrigins is empty by default (no CORS in production).
	// Developers can set CORS_ALLOWED_ORIGINS=http://localhost:5173 for
	// local Vite dev server cross-origin requests.
	CORSAllowedOrigins []string

	// AllowInsecureDefaults is intended only for local development. Production
	// deployments must provide an explicit encryption key.
	AllowInsecureDefaults = false

	// TrustedProxies controls which direct peer IPs may provide forwarding headers.
	// Set TRUSTED_PROXIES to override the defaults, or TRUSTED_PROXIES=none to
	// ignore all client-supplied forwarding headers.
	TrustedProxies = []string{
		"127.0.0.0/8",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"::1",
		"fc00::/7",
	}

	APIKeyProvider = "api_key"

	AgentPodNamespace = "kube-system"

	// ConfigFilePath is the path to the external config file (set via KUBE_OSPREY_CONFIG_FILE env)
	ConfigFilePath = ""

	// ManagedSections tracks which configuration sections are managed by the config file.
	// Keys: "clusters", "oauth", "ldap", "rbac", "superUser"
	ManagedSections = map[string]bool{}
	managedMu       sync.RWMutex
)

const ManagedSectionError = "This section is managed by configuration file and cannot be modified through the UI"

func ValidateWebSocketOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsedOrigin, err := url.Parse(origin)
	if err != nil || parsedOrigin.Scheme == "" || parsedOrigin.Host == "" {
		return false
	}
	for _, allowed := range CORSAllowedOrigins {
		if strings.TrimRight(strings.TrimSpace(allowed), "/") == strings.TrimRight(origin, "/") {
			return true
		}
	}
	if parsedOrigin.Scheme != "http" && parsedOrigin.Scheme != "https" {
		return false
	}
	// The Vite dev server proxies API/WebSocket traffic from a loopback port
	// to the backend, so the browser Origin (localhost:5174) differs from
	// r.Host (localhost:8080). Loopback origins are always the local
	// developer's own machine.
	if hostname := strings.ToLower(parsedOrigin.Hostname()); hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1" {
		return true
	}
	return strings.EqualFold(parsedOrigin.Host, r.Host)
}

func ValidateEncryptionKey() error {
	key := strings.TrimSpace(EncryptKey)
	if key == "" {
		return fmt.Errorf("KUBE_OSPREY_ENCRYPT_KEY must not be empty")
	}
	if key == "kube-osprey-default-encryption-key-change-in-production" && !AllowInsecureDefaults {
		return fmt.Errorf("KUBE_OSPREY_ENCRYPT_KEY must be explicitly configured; set KUBE_OSPREY_ALLOW_INSECURE_DEFAULTS=true only for local development")
	}
	if len(key) < 32 {
		return fmt.Errorf("KUBE_OSPREY_ENCRYPT_KEY must be at least 32 characters")
	}
	return nil
}

func IsSectionManaged(section string) bool {
	managedMu.RLock()
	defer managedMu.RUnlock()
	return ManagedSections[section]
}

func SetManagedSections(sections map[string]bool) {
	managedMu.Lock()
	defer managedMu.Unlock()

	ManagedSections = make(map[string]bool, len(sections))
	for section, managed := range sections {
		if managed {
			ManagedSections[section] = true
		}
	}
}

// Getenv reads KUBE_OSPREY_<name>.
func Getenv(name string) string {
	return os.Getenv("KUBE_OSPREY_" + name)
}

func loadExternalURLEnv() {
	v := strings.TrimSpace(Getenv("EXTERNAL_URL"))
	if v == "" {
		return
	}
	parsed, err := url.Parse(v)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		klog.Warningf("Invalid KUBE_OSPREY_EXTERNAL_URL %q (want http:// or https://), ignoring", v)
		return
	}
	ExternalURL = strings.TrimRight(v, "/")
}

func loadMCPEnvs() {
	if v := Getenv("MCP_ENABLED"); v != "" {
		MCPEnabled = v == "true"
	}
	if v := Getenv("MCP_RATE_LIMIT_PER_MINUTE"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			MCPRateLimitPerMinute = n
		} else {
			klog.Warningf("Invalid KUBE_OSPREY_MCP_RATE_LIMIT_PER_MINUTE %q, keeping default %d", v, MCPRateLimitPerMinute)
		}
	}
}

func LoadEnvs() {
	if secret := os.Getenv("JWT_SECRET"); secret != "" {
		JwtSecret = secret
	}

	if port := os.Getenv("PORT"); port != "" {
		Port = port
	}

	TLSCertFile = os.Getenv("TLS_CERT_FILE")
	TLSKeyFile = os.Getenv("TLS_KEY_FILE")
	if (TLSCertFile == "") != (TLSKeyFile == "") {
		klog.Fatalf("TLS_CERT_FILE and TLS_KEY_FILE must be set together")
	}

	if ns := os.Getenv("NAMESPACE"); ns != "" {
		AgentPodNamespace = ns
	}

	if nodeTerminalImage := os.Getenv("NODE_TERMINAL_IMAGE"); nodeTerminalImage != "" {
		NodeTerminalImage = nodeTerminalImage
	}

	if kubectlTerminalImage := os.Getenv("KUBECTL_TERMINAL_IMAGE"); kubectlTerminalImage != "" {
		KubectlTerminalImage = kubectlTerminalImage
	}

	if clusterAgentImage := os.Getenv("CLUSTER_AGENT_IMAGE"); clusterAgentImage != "" {
		ClusterAgentImage = clusterAgentImage
	}

	if dbDSN := os.Getenv("DB_DSN"); dbDSN != "" {
		DBDSN = dbDSN
	}
	if v := os.Getenv("PLUGIN_DIR"); v != "" {
		PluginDir = v
	}
	PluginDevURL = strings.TrimSpace(os.Getenv("PLUGIN_DEV_URL"))

	if dbType := os.Getenv("DB_TYPE"); dbType != "" {
		if dbType != "sqlite" && dbType != "mysql" && dbType != "postgres" {
			klog.Fatalf("Invalid DB_TYPE: %s, must be one of sqlite, mysql, postgres", dbType)
		}
		DBType = dbType
	}

	AllowInsecureDefaults = Getenv("ALLOW_INSECURE_DEFAULTS") == "true"

	if key := Getenv("ENCRYPT_KEY"); key != "" {
		EncryptKey = strings.TrimSpace(key)
	} else {
		klog.Warningf("KUBE_OSPREY_ENCRYPT_KEY is not set, using default key, this is not secure for production!")
	}

	if v := os.Getenv("ANONYMOUS_USER_ENABLED"); v == "true" {
		AnonymousUserEnabled = true
		klog.Warningf("Anonymous user is enabled, this is not secure for production!")
	}
	if v := os.Getenv("HOST"); v != "" {
		Host = v
	}
	if v := os.Getenv("DISABLE_GZIP"); v != "" {
		DisableGZIP = v == "true"
	}

	if v := os.Getenv("DISABLE_VERSION_CHECK"); v == "true" {
		EnableVersionCheck = false
	}

	if v := Getenv("BASE"); v != "" {
		if v[0] != '/' {
			v = "/" + v
		}
		Base = strings.TrimRight(v, "/")
		klog.Infof("Using base path: %s", Base)
	}

	loadExternalURLEnv()

	if v := Getenv("CONFIG_FILE"); v != "" {
		ConfigFilePath = v
	}

	loadMCPEnvs()

	if v := os.Getenv("CORS_ALLOWED_ORIGINS"); v != "" {
		origins := strings.Split(v, ",")
		for _, o := range origins {
			o = strings.TrimSpace(o)
			if o != "" {
				CORSAllowedOrigins = append(CORSAllowedOrigins, o)
			}
		}
		klog.Warningf("CORS enabled for origins: %v — disable in production", CORSAllowedOrigins)
	}

	if v := os.Getenv("TRUSTED_PROXIES"); v != "" {
		TrustedProxies = nil
		if !strings.EqualFold(strings.TrimSpace(v), "none") {
			proxies := strings.Split(v, ",")
			for _, proxy := range proxies {
				proxy = strings.TrimSpace(proxy)
				if proxy != "" {
					TrustedProxies = append(TrustedProxies, proxy)
				}
			}
		}
	}
	klog.Infof("Trusted proxies configured: %v", TrustedProxies)
}
