package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	defaultPort          = "3000"
	defaultStaticDir     = "/app/dist"
	defaultPublicSiteURL = "https://sherif.stride.kg"
	minAdminPasswordLen  = 12
)

// Config is the runtime configuration, read from environment variables.
type Config struct {
	Port             string // PORT
	StaticDir        string // STATIC_DIR
	DatabaseURL      string // DATABASE_URL (optional)
	PreviewMode      bool   // PREVIEW_MODE: only the literal "false" turns it off
	PublicSiteURL    string // PUBLIC_SITE_URL, without a trailing slash
	TelegramBotToken string // TELEGRAM_BOT_TOKEN (optional)
	TelegramChatID   string // TELEGRAM_CHAT_ID (optional)
	AdminUser        string // ADMIN_USER (optional)
	AdminPassword    string // ADMIN_PASSWORD (optional, >= 12 characters)
	TrustProxy       bool   // TRUST_PROXY: only the literal "false" turns it off
}

func loadConfig(getenv func(string) string) Config {
	cfg := Config{
		Port:             strings.TrimSpace(getenv("PORT")),
		StaticDir:        strings.TrimSpace(getenv("STATIC_DIR")),
		DatabaseURL:      strings.TrimSpace(getenv("DATABASE_URL")),
		PreviewMode:      getenv("PREVIEW_MODE") != "false",
		PublicSiteURL:    strings.TrimRight(strings.TrimSpace(getenv("PUBLIC_SITE_URL")), "/"),
		TelegramBotToken: strings.TrimSpace(getenv("TELEGRAM_BOT_TOKEN")),
		TelegramChatID:   strings.TrimSpace(getenv("TELEGRAM_CHAT_ID")),
		AdminUser:        getenv("ADMIN_USER"),
		AdminPassword:    getenv("ADMIN_PASSWORD"),
		TrustProxy:       getenv("TRUST_PROXY") != "false",
	}
	if cfg.Port == "" {
		cfg.Port = defaultPort
	}
	if cfg.StaticDir == "" {
		cfg.StaticDir = defaultStaticDir
	}
	if cfg.PublicSiteURL == "" {
		cfg.PublicSiteURL = defaultPublicSiteURL
	}
	return cfg
}

func validatePort(port string) error {
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid PORT %q: must be a number between 1 and 65535", port)
	}
	return nil
}

func (c Config) validate() error {
	if err := validatePort(c.Port); err != nil {
		return err
	}
	u, err := url.Parse(c.PublicSiteURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("invalid PUBLIC_SITE_URL %q: must be an absolute http(s) URL", c.PublicSiteURL)
	}
	return nil
}

// publicHost is the host[:port] of PUBLIC_SITE_URL, lower-cased.
func (c Config) publicHost() string {
	u, err := url.Parse(c.PublicSiteURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func (c Config) adminEnabled() bool {
	return c.AdminUser != "" && utf8.RuneCountInString(c.AdminPassword) >= minAdminPasswordLen
}

func (c Config) telegramEnabled() bool {
	return c.TelegramBotToken != "" && c.TelegramChatID != ""
}
