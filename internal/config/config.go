// Package config loads settings from the environment (and an optional .env
// file), mirroring the fields and defaults of the Python app/core/config.py.
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
)

type Settings struct {
	ProjectName string
	APIV1Str    string

	// Local dev defaults to SQLite (zero setup). Point DATABASE_URL at Postgres
	// for production. The Python-style driver suffixes ("+asyncpg",
	// "+aiosqlite") are accepted and ignored so the same value works unchanged.
	DatabaseURL string

	SecretKey                string
	AccessTokenExpireMinutes int
	// StaffSessions makes every admin request carry a short staff session (12 hours, or 2 hours idle)
	// on top of the normal sign-in. Tests that don't exercise it turn it off.
	StaffSessions bool
	// PersonalMessages lets the AI rewrite each notification for the person reading it (their name, country,
	// local time of day). Facts are checked, and the original text is used if anything looks off.
	PersonalMessages bool
	// AllowLocalHandoff lets a developer point the sign-in hand-off at localhost (never on in production).
	AllowLocalHandoff          bool
	BackendCORSOrigins         []string
	ResendAPIKey               string
	EmailFrom                  string
	MarketingReplyTo           string // replies to marketing emails go here
	MarketingEmailsPerDay      int    // marketing emails sent a day; Resend's free plan allows about 100 in total, codes included
	EmailVerifyExpireMinutes   int
	EmailVerifyCooldownSeconds int
	PasswordResetExpireMinutes int
	PasswordResetCooldownSecs  int

	CloudinaryCloudName string
	CloudinaryAPIKey    string
	CloudinaryAPISecret string

	// Google Maps Platform (Places + Routes). Server-side only; empty disables it.
	GoogleMapsAPIKey string

	// OpenRouter (https://openrouter.ai) powers the Cribby AI concierge. Server-side only.
	OpenRouterAPIKey string
	// ExpoAccessToken is only needed if "enhanced push security" is on in the Expo project.
	ExpoAccessToken string
	OpenRouterModel string
	// OpenRouterFallbackModel answers when OpenRouterModel fails (an error, a rate limit, a timeout): a comma-separated
	// list, tried in order. Empty turns it off.
	OpenRouterFallbackModel string
	OpenRouterReasoning     bool
	// Eden AI draws the marketing images (server-side only). The model is an Eden id.
	EdenAIAPIKey     string
	EdenAIImageModel string
	EdenAIChatModel  string
	// AIML API is the backup picture drawer, used when Eden AI fails.
	AIMLAPIKey        string
	AIMLAPIImageModel string

	// Paystack takes card payments for marketplace orders. Empty keeps buying switched off.
	PaystackSecretKey string
	// PlatformFeePercent is Cribby's cut of each sale, taken from the seller's side.
	PlatformFeePercent int
	// PaystackCurrencies are the currencies the Paystack account can charge (comma-separated, e.g.
	// "NGN,GHS"). Each country needs Paystack switched on for it; others can't pay through Cribby yet.
	PaystackCurrencies []string
	// OrderAutoReleaseDays: after the seller says they handed it over, the buyer has this long to object before the money is released.
	OrderAutoReleaseDays int
	// PaymentReturnURL is the page the buyer lands on after paying.
	PaymentReturnURL string

	Port string
}

// Load reads .env (without overriding real environment variables, matching
// pydantic-settings) and then builds Settings from the environment.
func Load() *Settings {
	loadDotEnv(".env")
	return &Settings{
		ProjectName: str("PROJECT_NAME", "Cribby API"),
		APIV1Str:    str("API_V1_STR", "/api/v1"),
		DatabaseURL: str("DATABASE_URL", "sqlite+aiosqlite:///./campus.db"),

		SecretKey:                str("SECRET_KEY", "change-me-in-production"),
		AccessTokenExpireMinutes: integer("ACCESS_TOKEN_EXPIRE_MINUTES", 60*24*30), // 30 days: log in once, stay in for a month
		StaffSessions:            boolean("STAFF_SESSIONS", true),
		PersonalMessages:         boolean("PERSONAL_MESSAGES", true),
		AllowLocalHandoff:        boolean("ALLOW_LOCAL_HANDOFF", false),
		BackendCORSOrigins: list("BACKEND_CORS_ORIGINS", []string{
			"http://localhost:8081",
			"http://localhost:8099",
			"http://localhost:19006",
			"http://localhost:5180",
			"https://admin.cribby.space",
			"https://agent.cribby.space",     // the Cribby Agents dashboard (same code as admin)
			"https://marketing.cribby.space", // the marketers dashboard (same code as admin)
			"https://www.cribby.space",       // the public website (landlords register and post from here)
			"https://cribby.space",
			"http://localhost:5173", // cribby-web dev server
		}),

		ResendAPIKey:               str("RESEND_API_KEY", ""),
		EmailFrom:                  str("EMAIL_FROM", "Cribby <onboarding@resend.dev>"),
		MarketingReplyTo:           str("MARKETING_REPLY_TO", "Cribby <hello@cribby.space>"),
		MarketingEmailsPerDay:      integer("MARKETING_EMAILS_PER_DAY", 60),
		EmailVerifyExpireMinutes:   integer("EMAIL_VERIFICATION_TOKEN_EXPIRE_MINUTES", 30),
		EmailVerifyCooldownSeconds: integer("EMAIL_VERIFICATION_RESEND_COOLDOWN_SECONDS", 60),
		PasswordResetExpireMinutes: integer("PASSWORD_RESET_TOKEN_EXPIRE_MINUTES", 30),
		PasswordResetCooldownSecs:  integer("PASSWORD_RESET_RESEND_COOLDOWN_SECONDS", 60),

		CloudinaryCloudName: str("CLOUDINARY_CLOUD_NAME", ""),
		CloudinaryAPIKey:    str("CLOUDINARY_API_KEY", ""),
		CloudinaryAPISecret: str("CLOUDINARY_API_SECRET", ""),

		GoogleMapsAPIKey: str("GOOGLE_MAPS_API_KEY", ""),

		OpenRouterAPIKey:        str("OPENROUTER_API_KEY", ""),
		ExpoAccessToken:         str("EXPO_ACCESS_TOKEN", ""),
		OpenRouterModel:         str("OPENROUTER_MODEL", "nvidia/nemotron-3.5-super-vl:free"),
		OpenRouterFallbackModel: str("OPENROUTER_FALLBACK_MODEL", "google/gemma-4-31b-it:free,nvidia/nemotron-3.5-lightning:free,openrouter/free"),
		OpenRouterReasoning:     boolean("OPENROUTER_REASONING", true),
		EdenAIAPIKey:            str("EDENAI_API_KEY", ""),
		EdenAIChatModel:         str("EDENAI_CHAT_MODEL", "olala-v1.0-mini-7a1b"),
		EdenAIImageModel:        str("EDENAI_IMAGE_MODEL", "image/generation/ovhcloud/stable-diffusion-xl-base-v10"),
		AIMLAPIKey:              str("AIMLAPI_KEY", ""),
		AIMLAPIImageModel:       str("AIMLAPI_IMAGE_MODEL", "flux/schnell"),

		PaystackSecretKey:    str("PAYSTACK_SECRET_KEY", ""),
		PlatformFeePercent:   integer("PLATFORM_FEE_PERCENT", 5),
		PaystackCurrencies:   strings.Split(strings.ToUpper(strings.ReplaceAll(str("PAYSTACK_CURRENCIES", "NGN"), " ", "")), ","),
		OrderAutoReleaseDays: integer("ORDER_AUTO_RELEASE_DAYS", 3),
		PaymentReturnURL:     str("PAYMENT_RETURN_URL", "https://www.cribby.space/payment-done"),

		Port: str("PORT", "8000"),
	}
}

func str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func integer(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func boolean(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			return b
		}
	}
	return def
}

// list accepts either a JSON array (pydantic-settings style) or a
// comma-separated string.
func list(key string, def []string) []string {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "[") {
		var out []string
		if err := json.Unmarshal([]byte(v), &out); err == nil {
			return out
		}
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
}

// DefaultSecretKey is the placeholder used when SECRET_KEY isn't set. It is public (it's in the
// source), so anyone could forge sign-in tokens, including admin ones, against a server using it.
const DefaultSecretKey = "change-me-in-production"

const minSecretKeyLength = 32

// Production reports whether this looks like a real deployment: ENV=production, or a database
// that isn't the throwaway local SQLite file.
func (s *Settings) Production() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ENV")), "production") {
		return true
	}
	u := strings.ToLower(s.DatabaseURL)
	return !strings.HasPrefix(u, "sqlite")
}

// Validate refuses settings that would be unsafe on a real server. Local development (SQLite, no
// ENV) is left alone so it still works with zero setup.
func (s *Settings) Validate() error {
	if !s.Production() {
		return nil
	}
	if s.SecretKey == "" || s.SecretKey == DefaultSecretKey {
		return errors.New("SECRET_KEY is not set (or is the public default). Set it to a long random value, " +
			"for example: openssl rand -hex 32. Keep the same value across deploys or everyone is signed out")
	}
	if len(s.SecretKey) < minSecretKeyLength {
		return errors.New("SECRET_KEY is too short: use at least 32 characters (openssl rand -hex 32)")
	}
	return nil
}
