package app

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config 全部来自环境变量，默认值对应本机演示环境。
type Config struct {
	Addr              string
	DatabaseURL       string
	RedisAddr         string
	RedisPassword     string
	RedisDB           int
	RedisPrefix       string
	CodeTTL           time.Duration
	QRCodeTTL         time.Duration // 动态二维码轮换周期（默认 15 秒）
	SessionTTL        time.Duration
	WXAppID, WXSecret string
	LegacyAttendance  bool // 微信旧包过渡开关，默认关闭
	AutoSeed          bool
	CodeWindow        time.Duration // 计划结束后保留的签退窗口
	OpenBeforeStart   time.Duration // 开场可提前时间
	MaxCodeFailures   int
	CodeLockTTL       time.Duration
	CORSOrigins       string
	AMapJSKey         string // 高德地图 JS API Key（浏览器加载地图 SDK；可公开）
	AMapWebKey        string // 高德地图 Web 服务 Key（仅服务端搜索/逆地理编码代理使用，不下发前端）
	AMapSecurityCode  string // 高德 JS API 安全密钥（仅服务端 _AMapService 代理注入 jscode，不下发前端）
	Location          *time.Location
	SeedNow           *time.Time // 测试用：固定种子参考时间
}

func LoadConfig() (*Config, error) {
	loc, err := time.LoadLocation(env("LJT_TZ", "Asia/Shanghai"))
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		Addr:             env("LJT_ADDR", "127.0.0.1:18080"),
		DatabaseURL:      env("LJT_DATABASE_URL", "postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable"),
		RedisAddr:        env("LJT_REDIS_ADDR", "127.0.0.1:56379"),
		RedisPassword:    os.Getenv("LJT_REDIS_PASSWORD"),
		RedisDB:          envInt("LJT_REDIS_DB", 0),
		RedisPrefix:      env("LJT_REDIS_PREFIX", "ljt:"),
		CodeTTL:          time.Duration(envInt("LJT_CODE_TTL_SECONDS", 60)) * time.Second,
		QRCodeTTL:        time.Duration(envInt("LJT_QR_TTL_SECONDS", 15)) * time.Second,
		SessionTTL:       time.Duration(envInt("LJT_SESSION_TTL_HOURS", 168)) * time.Hour,
		WXAppID:          env("LJT_WX_APP_ID", "wxa117629e3480e0db"),
		WXSecret:         os.Getenv("LJT_WX_APP_SECRET"),
		LegacyAttendance: envBool("LJT_LEGACY_ATTENDANCE", false),
		AutoSeed:         envBool("LJT_AUTO_SEED", true),
		CodeWindow:       15 * time.Minute,
		OpenBeforeStart:  0,
		MaxCodeFailures:  envInt("LJT_CODE_MAX_FAILURES", 5),
		CodeLockTTL:      time.Duration(envInt("LJT_CODE_LOCK_SECONDS", 60)) * time.Second,
		CORSOrigins:      env("LJT_CORS_ORIGINS", "*"),
		AMapJSKey:        env("LJT_AMAP_JS_KEY", ""),
		AMapWebKey:       env("LJT_AMAP_WEB_KEY", ""),
		AMapSecurityCode: env("LJT_AMAP_SECURITY_CODE", ""),
		Location:         loc,
	}
	return cfg, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func envInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return b
}
