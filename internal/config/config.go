package config

import (
	"os"
	"path/filepath"
)

const AppName = "台州市中职Python技能测试数据中心"

// Version 由 main 注入（构建时可用 -ldflags 覆盖）。
var Version = "0.1.0"

type Config struct {
	DataDir string
	Listen  string
}

func DefaultDataDir() string {
	if d := os.Getenv("TZPYTHONCENTER_DATA_DIR"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "tzpythoncenter")
	}
	return filepath.Join(".", "tzpythoncenter-data")
}

func (c *Config) DBPath() string  { return filepath.Join(c.DataDir, "center.db") }
func (c *Config) LogsDir() string { return filepath.Join(c.DataDir, "logs") }
