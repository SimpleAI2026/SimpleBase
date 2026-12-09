// 文件说明：open.go — godatabase 支持的外部 SQL 驱动注册与统一 database/sql 拨号入口
package sqldrivers

import (
	"database/sql"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
)

// Open 打开 Postgres（lib/pq）或 MySQL（go-sql-driver）连接池。
func Open(driverName, dsn string) (*sql.DB, error) {
	return sql.Open(driverName, dsn)
}
