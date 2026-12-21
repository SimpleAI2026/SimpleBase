// 文件说明：locale.go — 请求语言：Accept-Language 归一成白名单常量，供运行提示词与 DTO 使用
//
// 用法
//
//	RequestLocale(c)                       // 从 echo.Context 取归一后的语言（""=未知）
//	ParseAcceptLanguage(c.Request().Header.Get("Accept-Language"))
//	NormalizeLocale("zh")                  // "zh-CN"
//
// 调用架构
//
//	[上游] internal/api/<context>http（发起运行的 handler）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/httpkit/locale.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] context.go, errors.go
//
// 安全口径：语言是用户可控输入，只有白名单内的常量能离开本文件；
// 原始请求头绝不外传，避免把任意文本拼进系统提示词。

package httpkit

import (
	"strings"

	"github.com/labstack/echo/v4"
)

// 支持的语言标识；与前端 ui/src/locales 的 LocaleCode 一一对应。
const (
	LocaleZhCN = "zh-CN"
	LocaleEnUS = "en-US"
)

// RequestLocale 返回当前请求归一后的语言；缺失或不在白名单时返回 ""（=未知）。
func RequestLocale(c echo.Context) string {
	return ParseAcceptLanguage(c.Request().Header.Get(headerAcceptLanguage))
}

const headerAcceptLanguage = "Accept-Language"

// ParseAcceptLanguage 按 Accept-Language 顺序取第一个白名单语言。
//
// 只接受简体中文与英文：zh / zh-cn / zh-hans-* → zh-CN，en / en-us / en-gb-* → en-US，
// 其余（含 q 权重、未知语言）跳过；一个都不匹配时返回 ""，由调用方按缺省行为处理。
func ParseAcceptLanguage(header string) string {
	for _, part := range strings.Split(header, ",") {
		tag := part
		if i := strings.IndexByte(tag, ';'); i >= 0 {
			tag = tag[:i]
		}
		if locale := NormalizeLocale(tag); locale != "" {
			return locale
		}
	}
	return ""
}

// NormalizeLocale 把单个语言标签归一成白名单常量；无法识别返回 ""。
func NormalizeLocale(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if tag == "" {
		return ""
	}
	switch {
	case tag == "zh" || tag == "zh-cn" || strings.HasPrefix(tag, "zh-hans"):
		return LocaleZhCN
	case tag == "en" || tag == "en-us" || strings.HasPrefix(tag, "en-gb"):
		return LocaleEnUS
	}
	return ""
}
