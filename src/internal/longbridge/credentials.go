package longbridge

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultCNHTTPURL is the mainland China Longbridge OpenAPI HTTP endpoint.
const DefaultCNHTTPURL = "https://openapi.longbridge.cn"

// NOTE: Importing github.com/longbridge/openapi-go/config triggers
// github.com/joho/godotenv/autoload during package init, which may read cwd/.env
// into process env once at startup. LoadCredentials therefore reads only the
// explicit <dataDir>/.env file (with process env vars taking precedence), and
// NewClient always passes explicit credentials via config.WithConfigKey /
// config.WithOAuthClient so our dataDir configuration remains authoritative.

const (
	AuthModeAPIKey = "api_key"
	AuthModeOAuth  = "oauth"
	AuthModeNone   = "none"
)

// Credentials holds resolved Longbridge authentication and endpoint settings.
// String/GoString redact all secret fields so accidental logging cannot leak them.
type Credentials struct {
	AppKey        string
	AppSecret     string
	AccessToken   string
	OAuthClientID string
	HttpURL       string
	UseCNDirect   bool
	HasDotEnv     bool
	DotEnvPath    string
	AuthMode      string // "api_key" | "oauth" | "none"
}

// String redacts sensitive fields.
func (c Credentials) String() string {
	return fmt.Sprintf(
		"Credentials{AuthMode:%q, UseCNDirect:%v, HasDotEnv:%v, HttpURL:%q, AppKey:[REDACTED], AppSecret:[REDACTED], AccessToken:[REDACTED], OAuthClientID:[REDACTED]}",
		c.AuthMode, c.UseCNDirect, c.HasDotEnv, c.HttpURL,
	)
}

// GoString redacts sensitive fields.
func (c Credentials) GoString() string {
	return c.String()
}

// StatusResponse matches Python's LongbridgeStatusResponse JSON contract
// without exposing any secret values.
type StatusResponse struct {
	SDKInstalled bool   `json:"sdk_installed"`
	Configured   bool   `json:"configured"`
	AuthMode     string `json:"auth_mode"`
	HasDotEnv    bool   `json:"has_dotenv"`
	Message      string `json:"message"`
}

// LoadCredentials loads Longbridge credentials from process environment variables
// and an explicit <dataDir>/.env file (never from cwd/.env).
// Environment variables take precedence over <dataDir>/.env (matching override=False).
func LoadCredentials(dataDir string) Credentials {
	var dotEnv map[string]string
	var dotEnvPath string
	hasDotEnv := false

	if trimmedDir := strings.TrimSpace(dataDir); trimmedDir != "" {
		dotEnvPath = filepath.Join(trimmedDir, ".env")
		if parsed, ok := readDotEnvFile(dotEnvPath); ok {
			dotEnv = parsed
			hasDotEnv = true
		}
	}

	lookup := func(key string) string {
		if val, ok := os.LookupEnv(key); ok {
			if trimmed := strings.TrimSpace(val); trimmed != "" {
				return trimmed
			}
		}
		if dotEnv != nil {
			return strings.TrimSpace(dotEnv[key])
		}
		return ""
	}

	appKey := lookup("LONGBRIDGE_APP_KEY")
	appSecret := lookup("LONGBRIDGE_APP_SECRET")
	accessToken := lookup("LONGBRIDGE_ACCESS_TOKEN")
	oauthClientID := lookup("LONGBRIDGE_OAUTH_CLIENT_ID")
	httpURL := lookup("LONGBRIDGE_HTTP_URL")
	region := lookup("LONGBRIDGE_REGION")
	if region == "" {
		region = lookup("LONGPORT_REGION")
	}

	useCNDirect := strings.EqualFold(region, "cn") || strings.Contains(strings.ToLower(httpURL), "longbridge.cn")
	if useCNDirect && httpURL == "" {
		httpURL = DefaultCNHTTPURL
	}

	authMode := AuthModeNone
	switch {
	case appKey != "" && appSecret != "" && accessToken != "":
		authMode = AuthModeAPIKey
	case oauthClientID != "":
		authMode = AuthModeOAuth
	}

	return Credentials{
		AppKey:        appKey,
		AppSecret:     appSecret,
		AccessToken:   accessToken,
		OAuthClientID: oauthClientID,
		HttpURL:       httpURL,
		UseCNDirect:   useCNDirect,
		HasDotEnv:     hasDotEnv,
		DotEnvPath:    dotEnvPath,
		AuthMode:      authMode,
	}
}

// Status returns a non-sensitive readiness summary for these credentials.
func (c Credentials) Status() StatusResponse {
	authMode := c.AuthMode
	if authMode == "" {
		switch {
		case c.AppKey != "" && c.AppSecret != "" && c.AccessToken != "":
			authMode = AuthModeAPIKey
		case c.OAuthClientID != "":
			authMode = AuthModeOAuth
		default:
			authMode = AuthModeNone
		}
	}

	configured := authMode != AuthModeNone
	var msg string
	if !configured {
		msg = "未检测到长桥凭证配置，请在数据目录 .env 或环境变量中配置 LONGBRIDGE_APP_KEY / LONGBRIDGE_APP_SECRET / LONGBRIDGE_ACCESS_TOKEN（或 LONGBRIDGE_OAUTH_CLIENT_ID）。"
	} else {
		msg = fmt.Sprintf("长桥 SDK 已就绪（认证模式：%s），可执行真实同步。", authMode)
	}

	return StatusResponse{
		SDKInstalled: true,
		Configured:   configured,
		AuthMode:     authMode,
		HasDotEnv:    c.HasDotEnv,
		Message:      msg,
	}
}

// readDotEnvFile parses KEY=VALUE lines from an explicit file path.
// It ignores blank lines and '#' comment lines, handles optional "export " prefix,
// and strips matching surrounding single or double quotes.
func readDotEnvFile(path string) (map[string]string, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	values := make(map[string]string)
	scanner := bufio.NewScanner(f)
	firstLine := true
	for scanner.Scan() {
		line := scanner.Text()
		if firstLine {
			line = strings.TrimPrefix(line, "\xef\xbb\xbf")
			firstLine = false
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		v = stripMatchingQuotes(strings.TrimSpace(v))
		values[k] = v
	}
	return values, true
}

func stripMatchingQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}
