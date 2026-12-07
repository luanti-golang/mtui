package types

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func getIntOrDefault(name string, def int) int {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	i, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		panic(fmt.Errorf("invalid value for '%s': %v", name, err))
	}
	return int(i)
}

// env provided configuration flags
type Config struct {
	WorldDir               string
	JWTKey                 string
	APIKey                 string
	CookieDomain           string
	CookieSecure           bool
	CookiePath             string
	Servername             string
	EnabledFeatures        []string
	InstallMtuiMod         bool
	LogRetention           string
	LogStreamURL           string
	LogStreamAuthorization string
	LuantiConfig           string
	TailEngineLogfile      string
	GeoIPAPI               string
	WASMLuantiHost         string
	WASMLuantiPort         int
	ProvisionGame          string
	AdminUser              string
	AdminPassword          string
}

func NewConfig(world_dir string) *Config {
	return &Config{
		WorldDir:               world_dir,
		CookieDomain:           os.Getenv("COOKIE_DOMAIN"),
		CookieSecure:           os.Getenv("COOKIE_SECURE") == "true",
		CookiePath:             os.Getenv("COOKIE_PATH"),
		APIKey:                 os.Getenv("API_KEY"),
		JWTKey:                 os.Getenv("JWT_KEY"),
		Servername:             os.Getenv("SERVER_NAME"),
		EnabledFeatures:        strings.Split(os.Getenv("ENABLE_FEATURES"), ","),
		InstallMtuiMod:         os.Getenv("INSTALL_MTUI_MOD") == "true",
		LogRetention:           os.Getenv("LOG_RETENTION"),
		LogStreamURL:           os.Getenv("LOG_STREAM_URL"),
		LogStreamAuthorization: os.Getenv("LOG_STREAM_AUTHORIZATION"),
		LuantiConfig:           os.Getenv("MINETEST_CONFIG"),
		TailEngineLogfile:      os.Getenv("TAIL_ENGINE_LOGFILE"),
		GeoIPAPI:               os.Getenv("GEOIP_API"),
		WASMLuantiHost:         os.Getenv("WASM_MINETEST_HOST"),
		WASMLuantiPort:         getIntOrDefault("WASM_MINETEST_PORT", 30000),
		ProvisionGame:          os.Getenv("PROVISION_GAME"),
		AdminUser:              os.Getenv("ADMIN_USER"),
		AdminPassword:          os.Getenv("ADMIN_PASSWORD"),
	}
}
