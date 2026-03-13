package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const DefaultEnvPath = `C:\Project BRI\BRIVA API\ms-briva-snap-7\ms-briva-snap\.env.dev`

type AppConfig struct {
	ActiveProfile string              `json:"active_profile"`
	Profiles      []ConnectionProfile `json:"profiles"`
}

type ConnectionProfile struct {
	Name    string `json:"name"`
	EnvPath string `json:"env_path,omitempty"`
	DBConfig
}

type DBConfig struct {
	Server            string `json:"server"`
	Port              int    `json:"port"`
	Database          string `json:"database"`
	User              string `json:"user"`
	Password          string `json:"password"`
	ConnectionTimeout int    `json:"connection_timeout"`
	Encrypt           string `json:"encrypt"`
}

func DefaultAppConfig() AppConfig {
	return AppConfig{
		Profiles: make([]ConnectionProfile, 0),
	}
}

func LoadAppConfig() (*AppConfig, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}

	cfg, err := LoadAppConfigFromPath(path)
	if err != nil {
		return nil, err
	}

	if len(cfg.Profiles) == 0 {
		if profile, err := ProfileFromEnv(DefaultEnvPath); err == nil {
			cfg.UpsertProfile(profile)
			cfg.ActiveProfile = profile.Name
		}
	}

	cfg.Normalize()
	return cfg, nil
}

func LoadAppConfigFromPath(path string) (*AppConfig, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg := DefaultAppConfig()
		cfg.Normalize()
		return &cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read app config %q: %w", path, err)
	}

	var cfg AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse app config %q: %w", path, err)
	}

	cfg.Normalize()
	return &cfg, nil
}

func SaveAppConfig(cfg AppConfig) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	return SaveAppConfigToPath(path, cfg)
}

func SaveAppConfigToPath(path string, cfg AppConfig) error {
	cfg.Normalize()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal app config: %w", err)
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write app config %q: %w", path, err)
	}

	return nil
}

func ConfigPath() (string, error) {
	baseDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(baseDir, "go-sql-server-gui", "connections.json"), nil
}

func ProfileFromEnv(envPath string) (ConnectionProfile, error) {
	if strings.TrimSpace(envPath) == "" {
		envPath = DefaultEnvPath
	}

	values, err := godotenv.Read(envPath)
	if err != nil {
		return ConnectionProfile{}, fmt.Errorf("read env file %q: %w", envPath, err)
	}

	port, err := parseEnvInt(values, "DB_BRIVA_PORT", "DB_PORT", 1433)
	if err != nil {
		return ConnectionProfile{}, fmt.Errorf("parse port: %w", err)
	}

	timeout, err := parseEnvInt(values, "DB_BRIVA_CONNECTION_TIMEOUT", "DB_CONNECTION_TIMEOUT", 30)
	if err != nil {
		return ConnectionProfile{}, fmt.Errorf("parse timeout: %w", err)
	}

	profile := ConnectionProfile{
		Name:    deriveProfileName(values, envPath),
		EnvPath: envPath,
		DBConfig: DBConfig{
			Server:            firstValue(values, "DB_BRIVA_SERVER", "DB_SERVER", "localhost"),
			Port:              port,
			Database:          firstValue(values, "DB_BRIVA_DATABASE", "", "master"),
			User:              firstValue(values, "DB_BRIVA_USER", "DB_USER", ""),
			Password:          firstValue(values, "DB_BRIVA_PASSWORD", "DB_PASSWORD", ""),
			ConnectionTimeout: timeout,
			Encrypt:           firstValue(values, "DB_BRIVA_ENCRYPT", "", "disable"),
		},
	}

	if err := profile.Validate(); err != nil {
		return ConnectionProfile{}, err
	}

	return profile, nil
}

func (c *AppConfig) Normalize() {
	if c.Profiles == nil {
		c.Profiles = make([]ConnectionProfile, 0)
	}

	filtered := make([]ConnectionProfile, 0, len(c.Profiles))
	seen := make(map[string]struct{}, len(c.Profiles))
	for _, profile := range c.Profiles {
		profile.Name = strings.TrimSpace(profile.Name)
		if profile.Name == "" {
			profile.Name = DefaultProfileName(profile)
		}
		if err := profile.Validate(); err != nil {
			continue
		}

		key := strings.ToLower(profile.Name)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		filtered = append(filtered, profile)
	}

	sort.Slice(filtered, func(i, j int) bool {
		return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
	})

	c.Profiles = filtered
	c.ActiveProfile = strings.TrimSpace(c.ActiveProfile)
	if c.ActiveProfile != "" {
		if _, ok := c.FindProfile(c.ActiveProfile); ok {
			return
		}
	}

	if len(c.Profiles) > 0 {
		c.ActiveProfile = c.Profiles[0].Name
	} else {
		c.ActiveProfile = ""
	}
}

func (c *AppConfig) FindProfile(name string) (ConnectionProfile, bool) {
	for _, profile := range c.Profiles {
		if strings.EqualFold(profile.Name, name) {
			return profile, true
		}
	}
	return ConnectionProfile{}, false
}

func (c *AppConfig) UpsertProfile(profile ConnectionProfile) {
	profile.Name = strings.TrimSpace(profile.Name)
	if profile.Name == "" {
		profile.Name = DefaultProfileName(profile)
	}

	for i, existing := range c.Profiles {
		if strings.EqualFold(existing.Name, profile.Name) {
			c.Profiles[i] = profile
			c.Normalize()
			if c.ActiveProfile == "" {
				c.ActiveProfile = profile.Name
			}
			return
		}
	}

	c.Profiles = append(c.Profiles, profile)
	if c.ActiveProfile == "" {
		c.ActiveProfile = profile.Name
	}
	c.Normalize()
}

func (c *AppConfig) DeleteProfile(name string) bool {
	for i, profile := range c.Profiles {
		if !strings.EqualFold(profile.Name, name) {
			continue
		}
		c.Profiles = append(c.Profiles[:i], c.Profiles[i+1:]...)
		c.Normalize()
		return true
	}
	return false
}

func (c AppConfig) ProfileNames() []string {
	names := make([]string, 0, len(c.Profiles))
	for _, profile := range c.Profiles {
		names = append(names, profile.Name)
	}
	return names
}

func (c ConnectionProfile) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("profile name is required")
	}
	return c.DBConfig.Validate()
}

func (c ConnectionProfile) SafeSummary() string {
	return fmt.Sprintf("%s (%s)", c.Name, c.SafeConnectionString())
}

func (c ConnectionProfile) AsDBConfig() DBConfig {
	return c.DBConfig
}

func (c DBConfig) Validate() error {
	if strings.TrimSpace(c.Server) == "" {
		return fmt.Errorf("server is required")
	}
	if c.Port <= 0 {
		return fmt.Errorf("port must be greater than zero")
	}
	if strings.TrimSpace(c.Database) == "" {
		return fmt.Errorf("database is required")
	}
	if strings.TrimSpace(c.User) == "" {
		return fmt.Errorf("user is required")
	}
	if c.ConnectionTimeout <= 0 {
		return fmt.Errorf("connection timeout must be greater than zero")
	}
	return nil
}

func (c DBConfig) ConnectionString() string {
	connStr := fmt.Sprintf(
		"server=%s;user id=%s;password=%s;database=%s;port=%d;connection timeout=%d",
		c.Server,
		c.User,
		c.Password,
		c.Database,
		c.Port,
		c.ConnectionTimeout,
	)

	if encrypt := strings.TrimSpace(c.Encrypt); encrypt != "" {
		connStr += ";encrypt=" + encrypt
	}

	return connStr
}

func (c DBConfig) SafeConnectionString() string {
	connStr := fmt.Sprintf(
		"server=%s;user id=%s;password=%s;database=%s;port=%d;connection timeout=%d",
		c.Server,
		c.User,
		maskSecret(c.Password),
		c.Database,
		c.Port,
		c.ConnectionTimeout,
	)

	if encrypt := strings.TrimSpace(c.Encrypt); encrypt != "" {
		connStr += ";encrypt=" + encrypt
	}

	return connStr
}

func DefaultProfileName(profile ConnectionProfile) string {
	if server := strings.TrimSpace(profile.Server); server != "" {
		if database := strings.TrimSpace(profile.Database); database != "" {
			return fmt.Sprintf("%s@%s", database, server)
		}
	}
	return "SQL Server"
}

func deriveProfileName(values map[string]string, envPath string) string {
	if name := strings.TrimSpace(values["DB_BRIVA_NAME"]); name != "" {
		return name
	}

	server := firstValue(values, "DB_BRIVA_SERVER", "DB_SERVER", "")
	database := firstValue(values, "DB_BRIVA_DATABASE", "", "")
	if server != "" && database != "" {
		return fmt.Sprintf("%s@%s", database, server)
	}

	base := strings.TrimSuffix(filepath.Base(envPath), filepath.Ext(envPath))
	if base != "" && base != "." {
		return base
	}

	return "Imported Connection"
}

func firstValue(values map[string]string, primaryKey string, fallbackKey string, defaultValue string) string {
	if value := strings.TrimSpace(values[primaryKey]); value != "" {
		return value
	}
	if fallbackKey != "" {
		if value := strings.TrimSpace(values[fallbackKey]); value != "" {
			return value
		}
	}
	return defaultValue
}

func parseEnvInt(values map[string]string, primaryKey string, fallbackKey string, defaultValue int) (int, error) {
	raw := firstValue(values, primaryKey, fallbackKey, strconv.Itoa(defaultValue))
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q: %w", primaryKey, raw, err)
	}
	return value, nil
}

func maskSecret(secret string) string {
	if secret == "" {
		return ""
	}
	if len(secret) <= 4 {
		return strings.Repeat("*", len(secret))
	}
	return secret[:2] + strings.Repeat("*", len(secret)-4) + secret[len(secret)-2:]
}
