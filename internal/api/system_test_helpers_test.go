package api

// system_test_helpers_test.go：留在 api 的路由级用例仍需要的系统库夹具（运维 handler 的测试已迁到 internal/api/opshttp）。

import (
	_ "github.com/uglyer/go-sqlite3"
)
