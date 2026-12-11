package config

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("REDIS_ADDR", "localhost:6379")
	t.Setenv("CSRF_SECRET", testSecret)
	t.Setenv("JWT_SIGNING_KEYS", "k1:"+testSecret)
	t.Setenv("JWT_ACTIVE_KID", "k1")
	t.Setenv("ENCRYPTION_KEYS", "e1:"+testEncryptionKey)
	t.Setenv("ENCRYPTION_ACTIVE_KID", "e1")
	t.Setenv("SMTP_HOST", "mailpit")
	t.Setenv("SMTP_FROM", "Monthra <no-reply@monthra.example>")
}

// testSecret is built at run time so no key-looking literal enters git.
var (
	testSecret        = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32))
	testEncryptionKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x43}, 32))
)

func TestLoadDefaults(t *testing.T) {
	setRequired(t)

	cfg, err := Load()
	require.NoError(t, err)

	assert.Equal(t, EnvLocal, cfg.AppEnv)
	assert.Equal(t, slog.LevelInfo, cfg.LogLevel)
	assert.Equal(t, ":8080", cfg.HTTP.Addr)
	assert.Equal(t, ":9464", cfg.HTTP.MetricsAddr)
	assert.Equal(t, 5*time.Second, cfg.HTTP.ReadHeaderTimeout)
	assert.Equal(t, int64(1<<20), cfg.HTTP.MaxBodyBytes)
	assert.Equal(t, "monthra", cfg.Mongo.Database)
	assert.Equal(t, 365*24*time.Hour, cfg.AuditLogTTL)
	assert.Empty(t, cfg.Security.AllowedOrigins)
	assert.Empty(t, cfg.Security.TrustedProxies)
	assert.GreaterOrEqual(t, len(cfg.Security.CSRFSecret), 32)
	assert.Equal(t, Rate{Limit: 300, Period: time.Minute}, cfg.RateLimits.APIPerIP)
	assert.Equal(t, Rate{Limit: 100, Period: time.Minute}, cfg.RateLimits.APIPerUser)
	assert.Equal(t, Rate{Limit: 5, Period: time.Minute}, cfg.RateLimits.AuthPerIP)
	assert.Equal(t, Rate{Limit: 5, Period: time.Minute}, cfg.RateLimits.AuthPerEmail)
	assert.Equal(t, Rate{Limit: 30, Period: time.Minute}, cfg.RateLimits.RefreshPerIP)
	assert.Equal(t, Rate{Limit: 5, Period: time.Hour}, cfg.RateLimits.AuthMailPerEmail)
	assert.Equal(t, Rate{Limit: 30, Period: time.Minute}, cfg.RateLimits.ReportsPerUser)
	assert.Equal(t, Rate{Limit: 10, Period: time.Hour}, cfg.RateLimits.ExportPerUser)
	assert.Equal(t, Rate{Limit: 5, Period: time.Hour}, cfg.RateLimits.DataExportPerUser)

	assert.Equal(t, []string{"k1"}, cfg.Auth.SigningKeys.KIDs())
	assert.Equal(t, "k1", cfg.Auth.ActiveKID)
	assert.Equal(t, 15*time.Minute, cfg.Auth.AccessTokenTTL)
	assert.Equal(t, 30*24*time.Hour, cfg.Auth.RefreshTokenTTL)
	assert.Equal(t, 30*time.Minute, cfg.Auth.EmailTokenTTL)
	assert.Equal(t, 15*time.Minute, cfg.Auth.ResetTokenTTL)
	assert.Equal(t, []string{"e1"}, cfg.Encryption.Keys.KIDs())
	assert.Equal(t, "e1", cfg.Encryption.ActiveKID)
	assert.Equal(t, 10*time.Second, cfg.Auth.RefreshReuseGrace)
	assert.Equal(t, 4, cfg.Auth.PasswordHashConcurrency)
	assert.True(t, cfg.Auth.HIBPEnabled)
	assert.True(t, cfg.Auth.EmailVerification)
	assert.Equal(t, PublicURL("http://localhost:3000"), cfg.Auth.AppPublicURL)
	assert.Equal(t, "monthra-server:local", cfg.Issuer())
	assert.Equal(t, "Monthra (local)", cfg.MFAIssuer())
	assert.Equal(t, "Monthra", Config{AppEnv: EnvProduction}.MFAIssuer())
	assert.Equal(t, "Monthra (staging)", Config{AppEnv: EnvStaging}.MFAIssuer())

	assert.Equal(t, 587, cfg.SMTP.Port)
	assert.Equal(t, SMTPTLSStartTLS, cfg.SMTP.TLS)
	assert.Equal(t, 10*time.Second, cfg.SMTP.Timeout)
	assert.False(t, cfg.Captcha.Enabled())
}

func TestLoadParsesAuthSettings(t *testing.T) {
	setRequired(t)
	second := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x07}, 32))
	t.Setenv("JWT_SIGNING_KEYS", " k1:"+testSecret+" , k2026-11:"+second)
	t.Setenv("JWT_ACTIVE_KID", "k2026-11")
	t.Setenv("APP_PUBLIC_URL", "https://app.monthra.example/")
	t.Setenv("SMTP_TLS", "TLS")
	t.Setenv("TURNSTILE_SECRET", rand.Text())
	t.Setenv("TURNSTILE_HOSTNAMES", " App.Monthra.example , localhost")
	t.Setenv("AUTH_EMAIL_VERIFICATION", "false")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, []string{"k1", "k2026-11"}, cfg.Auth.SigningKeys.KIDs())
	key, ok := cfg.Auth.SigningKeys.Key("k2026-11")
	require.True(t, ok)
	assert.Equal(t, bytes.Repeat([]byte{0x07}, 32), key)
	_, ok = cfg.Auth.SigningKeys.Key("missing")
	assert.False(t, ok)
	assert.Equal(t, PublicURL("https://app.monthra.example"), cfg.Auth.AppPublicURL)
	assert.Equal(t, "https://app.monthra.example/verify-email", cfg.Auth.AppPublicURL.Join("/verify-email"))
	assert.Equal(t, SMTPTLSImplicit, cfg.SMTP.TLS)
	assert.True(t, cfg.Captcha.Enabled())
	assert.Equal(t, []string{"app.monthra.example", "localhost"}, cfg.Captcha.HostnameList())
	assert.False(t, cfg.Auth.EmailVerification)
}

func TestLoadRejectsBadAuthSettings(t *testing.T) {
	for name, tc := range map[string]struct{ key, value, wantErr string }{
		"key ring without kid":   {"JWT_SIGNING_KEYS", testSecret, "want kid:base64"},
		"key ring bad kid":       {"JWT_SIGNING_KEYS", "k 1:" + testSecret, "invalid key id"},
		"key ring duplicate kid": {"JWT_SIGNING_KEYS", "k1:" + testSecret + ",k1:" + testSecret, "duplicate key id"},
		"key ring not base64":    {"JWT_SIGNING_KEYS", "k1:not base64!", "must be base64"},
		"key ring empty entries": {"JWT_SIGNING_KEYS", " , ", "key ring is empty"},
		"short ed25519 seed":     {"JWT_SIGNING_KEYS", "k1:c2hvcnQ=", "must decode to 32 bytes"},
		"unknown active kid":     {"JWT_ACTIVE_KID", "k9", `JWT_ACTIVE_KID "k9" is not in JWT_SIGNING_KEYS`},
		"access ttl too long":    {"ACCESS_TOKEN_TTL", "1h", "ACCESS_TOKEN_TTL must be between"},
		"refresh ttl too short":  {"REFRESH_TOKEN_TTL", "10m", "REFRESH_TOKEN_TTL must be between"},
		"email ttl too long":     {"EMAIL_TOKEN_TTL", "48h", "EMAIL_TOKEN_TTL must be between"},
		"reset ttl too long":     {"RESET_TOKEN_TTL", "1h", "RESET_TOKEN_TTL must be between"},
		"reset ttl too short":    {"RESET_TOKEN_TTL", "1m", "RESET_TOKEN_TTL must be between"},
		"encryption keys absent": {"ENCRYPTION_KEYS", "", "ENCRYPTION_KEYS"},
		"short aes key":          {"ENCRYPTION_KEYS", "e1:c2hvcnQ=", "must decode to 32 bytes (an AES-256 key)"},
		"unknown encryption kid": {"ENCRYPTION_ACTIVE_KID", "e9", `ENCRYPTION_ACTIVE_KID "e9" is not in ENCRYPTION_KEYS`},
		"encryption reuses csrf": {"ENCRYPTION_KEYS", "e1:" + testSecret, "reuses CSRF_SECRET or a JWT signing key"},
		"bad mail quota":         {"RATE_LIMIT_AUTH_MAIL", "5/d", "invalid rate"},
		"bad export budget":      {"RATE_LIMIT_EXPORT_USER", "10/d", "invalid rate"},
		"refresh grace too long": {"REFRESH_REUSE_GRACE", "5m", "REFRESH_REUSE_GRACE must be between"},
		"no hash concurrency":    {"PASSWORD_HASH_CONCURRENCY", "0", "PASSWORD_HASH_CONCURRENCY"},
		"relative public url":    {"APP_PUBLIC_URL", "/app", "invalid APP_PUBLIC_URL"},
		"public url with query":  {"APP_PUBLIC_URL", "https://app.example/?a=1", "invalid APP_PUBLIC_URL"},
		"bad smtp tls":           {"SMTP_TLS", "ssl", "invalid SMTP_TLS"},
		"bad smtp port":          {"SMTP_PORT", "70000", "SMTP_PORT must be between"},
		"bad smtp from":          {"SMTP_FROM", "not an address", "SMTP_FROM is not a valid address"},
		"smtp host missing":      {"SMTP_HOST", "", "SMTP_HOST"},
		"smtp user without pass": {"SMTP_USERNAME", "relay", "SMTP_PASSWORD is required"},
		"hostname with a scheme": {"TURNSTILE_HOSTNAMES", "https://app.example", "invalid hostname"},
		"hostname with a port":   {"TURNSTILE_HOSTNAMES", "app.example:443", "invalid hostname"},
		"hostname with a path":   {"TURNSTILE_HOSTNAMES", "app.example/login", "invalid hostname"},
		"hostname wildcard":      {"TURNSTILE_HOSTNAMES", "*.example", "invalid hostname"},
		"hostname empty label":   {"TURNSTILE_HOSTNAMES", "app..example", "invalid hostname"},
	} {
		t.Run(name, func(t *testing.T) {
			setRequired(t)
			t.Setenv(tc.key, tc.value)
			_, err := Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestKeyRingAndRedactedNeverPrintSecrets(t *testing.T) {
	var ring KeyRing
	require.NoError(t, ring.UnmarshalText([]byte("k1:"+testSecret)))
	for _, out := range []string{ring.String(), fmt.Sprintf("%v", ring), fmt.Sprintf("%#v", ring), fmt.Sprintf("%+v", Auth{SigningKeys: ring})} {
		assert.NotContains(t, out, testSecret)
	}
	assert.Equal(t, "KeyRing[k1]", ring.String())

	value := rand.Text()
	r := Redacted(value)
	assert.Equal(t, "[redacted]", r.String())
	assert.NotContains(t, fmt.Sprintf("%v %#v %+v", r, r, SMTP{Password: r}), value)
	assert.Equal(t, value, r.Reveal())
	assert.Empty(t, Redacted("").String())
}

func TestLoadParsesSecuritySettings(t *testing.T) {
	setRequired(t)
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://App.Monthra.example:443, http://localhost:3000")
	t.Setenv("HTTP_TRUSTED_PROXIES", "10.0.0.0/8,172.18.0.7, fd00::/8")
	t.Setenv("RATE_LIMIT_API_IP", "20/s")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, []string{"https://app.monthra.example", "http://localhost:3000"}, cfg.Security.Origins())
	prefixes := cfg.Security.Prefixes()
	require.Len(t, prefixes, 3)
	assert.Equal(t, "10.0.0.0/8", prefixes[0].String())
	assert.Equal(t, "172.18.0.7/32", prefixes[1].String())
	assert.Equal(t, "fd00::/8", prefixes[2].String())
	assert.Equal(t, Rate{Limit: 20, Period: time.Second}, cfg.RateLimits.APIPerIP)
}

func TestLoadAcceptsEmptyLists(t *testing.T) {
	setRequired(t)
	// docker compose passes "VAR=" lines from .env as empty values.
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	t.Setenv("HTTP_TRUSTED_PROXIES", "")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Empty(t, cfg.Security.AllowedOrigins)
	assert.Empty(t, cfg.Security.TrustedProxies)
}

func TestLoadRejectsBadSecuritySettings(t *testing.T) {
	for name, tc := range map[string]struct{ key, value, wantErr string }{
		"wildcard origin":       {"CORS_ALLOWED_ORIGINS", "*", "explicit http(s) origin"},
		"origin with a path":    {"CORS_ALLOWED_ORIGINS", "https://app.example/login", "scheme://host[:port] only"},
		"origin with wildcards": {"CORS_ALLOWED_ORIGINS", "https://*.example", "wildcards"},
		"null origin":           {"CORS_ALLOWED_ORIGINS", "null", "explicit http(s) origin"},
		"non-http origin":       {"CORS_ALLOWED_ORIGINS", "ftp://app.example", "scheme must be http or https"},
		"bad proxy":             {"HTTP_TRUSTED_PROXIES", "10.0.0.0/33", "invalid trusted proxy"},
		"secret not base64":     {"CSRF_SECRET", "change-me!", "must be base64"},
		"secret too short":      {"CSRF_SECRET", "c2hvcnQ=", "at least 32 bytes"},
		"secret missing":        {"CSRF_SECRET", "", "CSRF_SECRET"},
		"rate without unit":     {"RATE_LIMIT_API_IP", "300", "want <n>/s"},
		"rate with a bad unit":  {"RATE_LIMIT_API_IP", "300/d", "unit must be s, m or h"},
		"rate of zero":          {"RATE_LIMIT_API_IP", "0/m", "between 1 and"},
	} {
		t.Run(name, func(t *testing.T) {
			setRequired(t)
			t.Setenv(tc.key, tc.value)
			_, err := Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestSecretAndRateFormatting(t *testing.T) {
	s := Secret("super secret value")
	assert.Equal(t, "[redacted]", s.String())
	assert.Equal(t, "[redacted]", fmt.Sprintf("%v", s))
	assert.NotContains(t, fmt.Sprintf("%#v", s), "super")

	assert.Equal(t, "300/m", Rate{Limit: 300, Period: time.Minute}.String())
	assert.Equal(t, "5/s", Rate{Limit: 5, Period: time.Second}.String())
	assert.Equal(t, "9/h", Rate{Limit: 9, Period: time.Hour}.String())
}

func TestOriginOf(t *testing.T) {
	o, err := OriginOf("https://App.example:443/path?q=1#frag")
	require.NoError(t, err)
	assert.Equal(t, Origin("https://app.example"), o)

	o, err = OriginOf("http://[::1]:3000/x")
	require.NoError(t, err)
	assert.Equal(t, Origin("http://[::1]:3000"), o)

	_, err = OriginOf("/relative/path")
	assert.Error(t, err)
}

func TestLoadRequiresConnectionSettings(t *testing.T) {
	t.Setenv("MONGO_URI", "")
	t.Setenv("REDIS_ADDR", "")

	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "MONGO_URI")
	assert.Contains(t, err.Error(), "REDIS_ADDR")
}

func TestLoadRejectsUnknownEnv(t *testing.T) {
	setRequired(t)
	t.Setenv("APP_ENV", "prod")

	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid APP_ENV")
}

func TestLoadParsesLogLevel(t *testing.T) {
	setRequired(t)
	t.Setenv("LOG_LEVEL", "debug")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, slog.LevelDebug, cfg.LogLevel)
}

func TestValidate(t *testing.T) {
	base := func() Config {
		setRequired(t)
		cfg, err := Load()
		require.NoError(t, err)
		return cfg
	}

	tests := map[string]struct {
		mutate  func(*Config)
		wantErr string
	}{
		"redis password required outside local": {
			mutate:  func(c *Config) { c.AppEnv = EnvStaging },
			wantErr: "REDIS_PASSWORD is required in staging",
		},
		"redis password set in production": {
			mutate: func(c *Config) {
				c.AppEnv = EnvProduction
				c.Redis.Password = rand.Text()
				c.Security.AllowedOrigins = []Origin{"https://app.monthra.example"}
				c.Auth.AppPublicURL = "https://app.monthra.example"
			},
		},
		"origins required outside local": {
			mutate:  func(c *Config) { c.AppEnv = EnvStaging },
			wantErr: "CORS_ALLOWED_ORIGINS is required in staging",
		},
		"origins must use https outside local": {
			mutate: func(c *Config) {
				c.AppEnv = EnvProduction
				c.Security.AllowedOrigins = []Origin{"http://app.monthra.example"}
			},
			wantErr: "must use https in production",
		},
		"plain http origins are fine locally": {
			mutate: func(c *Config) { c.Security.AllowedOrigins = []Origin{"http://localhost:3000"} },
		},
		"metrics must not share the public port": {
			mutate:  func(c *Config) { c.HTTP.MetricsAddr = c.HTTP.Addr },
			wantErr: "METRICS_ADDR must differ",
		},
		"timeouts must be positive": {
			mutate:  func(c *Config) { c.HTTP.WriteTimeout = 0 },
			wantErr: "HTTP_WRITE_TIMEOUT must be greater than zero",
		},
		"body limit must be positive": {
			mutate:  func(c *Config) { c.HTTP.MaxBodyBytes = 0 },
			wantErr: "HTTP_MAX_BODY_BYTES",
		},
		"public url must use https outside local": {
			mutate:  func(c *Config) { c.AppEnv = EnvStaging },
			wantErr: "APP_PUBLIC_URL must use https in staging",
		},
		"clear text smtp is fine locally": {
			mutate: func(c *Config) { c.SMTP.TLS = SMTPTLSNone },
		},
		"clear text smtp in staging needs the opt-in": {
			mutate:  func(c *Config) { c.AppEnv = EnvStaging; c.SMTP.TLS = SMTPTLSNone },
			wantErr: "SMTP_TLS=none in staging requires SMTP_ALLOW_INSECURE=true",
		},
		"clear text smtp in staging with the opt-in": {
			mutate: func(c *Config) {
				c.AppEnv = EnvStaging
				c.Redis.Password = rand.Text()
				c.Security.AllowedOrigins = []Origin{"https://localhost"}
				c.Auth.AppPublicURL = "https://localhost"
				c.SMTP.TLS = SMTPTLSNone
				c.SMTP.AllowInsecure = true
			},
		},
		"clear text smtp never in production": {
			mutate:  func(c *Config) { c.AppEnv = EnvProduction; c.SMTP.TLS = SMTPTLSNone; c.SMTP.AllowInsecure = true },
			wantErr: "SMTP_TLS=none is not allowed in production",
		},
		"insecure opt-in never in production": {
			mutate:  func(c *Config) { c.AppEnv = EnvProduction; c.SMTP.AllowInsecure = true },
			wantErr: "SMTP_ALLOW_INSECURE must not be set in production",
		},
		"captcha hostnames optional locally": {
			mutate: func(c *Config) { c.Captcha.TurnstileSecret = Redacted(rand.Text()) },
		},
		"captcha hostnames required outside local": {
			mutate:  func(c *Config) { c.AppEnv = EnvStaging; c.Captcha.TurnstileSecret = Redacted(rand.Text()) },
			wantErr: "TURNSTILE_HOSTNAMES is required in staging when TURNSTILE_SECRET is set",
		},
		"captcha hostnames not needed while the captcha is off": {
			mutate: func(c *Config) {
				c.AppEnv = EnvProduction
				c.Redis.Password = rand.Text()
				c.Security.AllowedOrigins = []Origin{"https://app.monthra.example"}
				c.Auth.AppPublicURL = "https://app.monthra.example"
			},
		},
		"captcha with hostnames in production": {
			mutate: func(c *Config) {
				c.AppEnv = EnvProduction
				c.Redis.Password = rand.Text()
				c.Security.AllowedOrigins = []Origin{"https://app.monthra.example"}
				c.Auth.AppPublicURL = "https://app.monthra.example"
				c.Captcha.TurnstileSecret = Redacted(rand.Text())
				c.Captcha.Hostnames = []Hostname{"app.monthra.example"}
			},
		},
		"captcha testing secret never in production": {
			mutate: func(c *Config) {
				c.AppEnv = EnvProduction
				c.Captcha.TurnstileSecret = "1x0000000000000000000000000000000AA"
				c.Captcha.Hostnames = []Hostname{"app.monthra.example"}
			},
			wantErr: "one of Cloudflare's testing secrets",
		},
		"captcha testing secret is fine locally": {
			mutate: func(c *Config) { c.Captcha.TurnstileSecret = "1x0000000000000000000000000000000AA" },
		},
		"smtp credentials never in clear text": {
			mutate: func(c *Config) {
				c.SMTP.TLS = SMTPTLSNone
				c.SMTP.Username = "relay"
				c.SMTP.Password = Redacted(rand.Text())
			},
			wantErr: "SMTP_USERNAME requires SMTP_TLS=starttls or tls",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := base()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if tc.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestEnvHelpers(t *testing.T) {
	assert.True(t, EnvLocal.IsLocal())
	assert.False(t, EnvStaging.IsLocal())
	assert.True(t, EnvProduction.IsProduction())
	assert.False(t, EnvStaging.IsProduction())
}
