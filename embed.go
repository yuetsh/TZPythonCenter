package tzpythoncenter

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var webDistFS embed.FS

//go:embed migrations
var migrationsFS embed.FS

// MigrationsFS 内嵌的数据库迁移文件。
var MigrationsFS = migrationsFS

// WebFS 内嵌的管理界面静态资源（web/dist 构建产物）。
func WebFS() fs.FS {
	sub, err := fs.Sub(webDistFS, "web/dist")
	if err != nil {
		panic(err)
	}
	return sub
}
