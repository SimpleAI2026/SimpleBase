// 文件说明：sql_errors.go — SQL 接口的语句级错误翻译：把引擎对「这条 SQL 本身有问题」的报错写成 400 sql_error
//
// 用法
//
//	writeSQLError(c, err) error   // Query / Execute 的 lease.* 失败出口：语句级错误 → 400 sql_error，其余走 httpkit.WriteError
//	isSQLStatementError(err) bool // 判定 err 是否由语句本身引起（DuckDB 前缀白名单 + SQLite 消息模式；未列入白名单的 DuckDB 类型前缀一律判否）
//	sqlErrorMessage(err) string   // 取引擎错误首行并按 rune 截断，去掉 LINE 回显与候选清单
//
// 调用架构
//
//	[上游] internal/api/datahttp/sql_handler.go（Query / Execute）
//	         │ 同包调用
//	         ▼
//	[本文件] internal/api/datahttp/sql_errors.go
//	         │ 依赖
//	         ▼
//	[下游] internal/api/httpkit（APIError / Error / WriteError）
//	[同包] sql_handler.go
//
// 主要符号
//
//	const sqlErrorCode / sqlErrorMaxRunes
//	writeSQLError(c echo.Context, err error) error
//	isSQLStatementError(err error) bool
//	sqlErrorMessage(err error) string
//
// 设计要点
//
//   - 先让 httpkit.Error 认领：超时、取消、行数超限、写冲突、系统库保护等已知错误保持既有状态码与错误码。
//   - 只有「引擎明确说这条语句不对」才改成 400：IO Error、Out of Memory、INTERNAL 等存储 / 引擎内部故障
//     不在白名单内，继续落 500 并由 WriteError 记录日志。
//   - 响应只带错误首行：DuckDB 在首行之后会回显 SQL 片段（LINE 1: …）与候选列清单，
//     这些内容可能带出用户 SQL 中的字面量，不进响应也不进日志；语句错误不经 LogUnhandledError。

package datahttp

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

const (
	// sqlErrorCode 是语句级错误的统一错误码。
	sqlErrorCode = "sql_error"
	// sqlErrorMaxRunes 限制响应 message 的长度（按 rune，避免截断多字节字符）。
	sqlErrorMaxRunes = 300
)

// duckdbStatementErrorPrefixes 是 DuckDB 语句级错误的类型前缀（错误文本形如 "Catalog Error: …"）。
// 不含 IO Error / Out of Memory / INTERNAL / Fatal Error / TransactionContext Error 等非语句原因的类型。
var duckdbStatementErrorPrefixes = []string{
	"Parser Error:",
	"Syntax Error:",
	"Catalog Error:",
	"Binder Error:",
	"Conversion Error:",
	"Constraint Error:",
	"Invalid Input Error:",
	"Out of Range Error:",
	"Not implemented Error:",
	"Mismatch Type Error:",
	"Dependency Error:",
}

// sqliteStatementErrorPattern 匹配 SQLite 语句级错误。SQLite 错误没有类型前缀，只能按消息判断：
// no such table: x / near "x": syntax error / UNIQUE constraint failed: t.id / datatype mismatch 等。
var sqliteStatementErrorPattern = regexp.MustCompile(
	`(?i)^(sql logic error|no such (table|column|function|index|view)\b|(table|index|view|trigger) .+ already exists)` +
		`|syntax error|unrecognized token|incomplete input|constraint failed|datatype mismatch|ambiguous column name|has no column named`,
)

// duckdbTypedErrorPattern 识别 DuckDB 的「类型前缀」错误（"IO Error:"、"INTERNAL Error:" 等）。
// 前缀不在白名单时必须直接判否，不能再落到 SQLite 的消息模式上被误标成语句错误。
// 大小写敏感：SQLite 的 "SQL logic error:" 小写 error，不会命中。
var duckdbTypedErrorPattern = regexp.MustCompile(`^[A-Za-z]+( [A-Za-z]+)* Error:`)

// writeSQLError 是 Query / Execute 在 lease.* 失败时的统一出口。
// 已知领域错误与 context 语义沿用 httpkit.Error；其余若是语句级错误则写 400 sql_error，否则按未知错误走 500。
func writeSQLError(c echo.Context, err error) error {
	if err == nil {
		return nil
	}
	rid := httpkit.RequestID(c)
	if httpkit.Error(err, rid) == nil && isSQLStatementError(err) {
		ae := httpkit.NewAPIError(http.StatusBadRequest, sqlErrorCode, sqlErrorMessage(err), rid)
		return c.JSON(ae.HTTPStatus, ae.Body)
	}
	return httpkit.WriteError(c, err)
}

// isSQLStatementError 判断 err 是否由语句本身引起。只看首行：DuckDB 的回显 / 候选行不参与判定。
func isSQLStatementError(err error) bool {
	if err == nil {
		return false
	}
	first := firstErrorLine(err.Error())
	if first == "" {
		return false
	}
	for _, prefix := range duckdbStatementErrorPrefixes {
		if strings.HasPrefix(first, prefix) {
			return true
		}
	}
	if duckdbTypedErrorPattern.MatchString(first) {
		return false
	}
	return sqliteStatementErrorPattern.MatchString(first)
}

// sqlErrorMessage 返回 err 的首行文本；超长时按 rune 截断并以「…」结尾，总长不超过 sqlErrorMaxRunes。
func sqlErrorMessage(err error) string {
	first := firstErrorLine(err.Error())
	runes := []rune(first)
	if len(runes) <= sqlErrorMaxRunes {
		return first
	}
	return string(runes[:sqlErrorMaxRunes-1]) + "…"
}

// firstErrorLine 取第一条非空行并去除首尾空白。
func firstErrorLine(msg string) string {
	for _, line := range strings.Split(msg, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
