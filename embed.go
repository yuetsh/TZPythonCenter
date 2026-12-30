package tzpythoncenter

import (
	"embed"
	"io/fs"
)

//go:embed migrations
var migrationsFS embed.FS

//go:embed web/admin.html
var webFS embed.FS

// MigrationsFS 内嵌的数据库迁移文件。
var MigrationsFS = migrationsFS

// WebFS 内嵌的管理界面静态资源。
func WebFS() fs.FS { return webFS }
