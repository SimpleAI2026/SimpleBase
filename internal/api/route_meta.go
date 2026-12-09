// 文件说明：route_meta.go — internal/api 中 RouteMetadata 等符号的实现
//
// 用法
//
//	type RouteMetadata（导出类型，同包与上层均可使用）
//	type openAPIDocument（包内使用）
//	同包调用：buildOpenAPI() → router.go
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/route_meta.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] backup_handler.go, data_compat.go, error.go, file_compat.go, function_compat.go, health.go, mcp_builtin.go, mcp_builtin_admin.go 等 28 个
//	[关键引用] buildOpenAPI() ← router.go
//
// 主要符号
//
//	type RouteMetadata struct {…}
//	... 另有 11 个顶层符号

package api

import (
	"embed"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/labstack/echo/v4"
)

// routeDocsFS 内嵌模块划分与接口描述（route_docs.json）。用 JSON 而不是 Go 字面量：
// 中英文描述体量大，且 .json 不计入 TestKernelResidueFiles 锁定的顶层 .go 清单。
//
//go:embed route_docs.json
var routeDocsFS embed.FS

// routeDocsModule 是一个模块的匹配规则（有序，首个命中生效）。
type routeDocsModule struct {
	Key   string   `json:"key"`
	Match []string `json:"match"`
}

// routeDocsOperation 是单个接口的中英文描述；键为 "METHOD openapiPath"。
type routeDocsOperation struct {
	Summary         string               `json:"summary"`
	Description     string               `json:"description"`
	En              routeDocsOperationEn `json:"en"`
	RequestExample  any                  `json:"request_example,omitempty"`
	ResponseExample any                  `json:"response_example,omitempty"`
	Tryable         *bool                `json:"tryable,omitempty"`
	PasswordFields  []string             `json:"password_fields,omitempty"`
}

// routeDocsOperationEn 是接口的英文摘要与描述。
type routeDocsOperationEn struct {
	Summary     string `json:"summary"`
	Description string `json:"description"`
}

// routeDocs 是 route_docs.json 的根结构。
type routeDocs struct {
	ModuleList []routeDocsModule             `json:"modules"`
	Operations map[string]routeDocsOperation `json:"operations"`
}

// routeDocsData 是启动时解析一次的文档表；解析失败在 init 时 panic（数据文件随代码一起提交，属编译期错误）。
var routeDocsData = func() routeDocs {
	raw, err := routeDocsFS.ReadFile("route_docs.json")
	if err != nil {
		panic("route_docs.json: " + err.Error())
	}
	var docs routeDocs
	if err := json.Unmarshal(raw, &docs); err != nil {
		panic("route_docs.json: " + err.Error())
	}
	return docs
}()

// moduleOther 是未命中任何模块时的兜底分组键。
const moduleOther = "other"

// moduleDescriptions 是模块的中文说明（文档顶层 tags 的 description）。
var moduleDescriptions = map[string]string{
	"kv":         "Key-Value 存储",
	"data":       "数据管理（集合 / SQL / 实时）",
	"database":   "数据库管理",
	"files":      "文件与站点",
	"automation": "云函数与自动化",
	"agent":      "云助手与 MCP",
	"llm":        "LLM 网关",
	"sandbox":    "沙盒",
	"iam":        "身份与访问",
	"ops":        "运维治理",
	"project":    "项目与设置",
	"system":     "系统",
	moduleOther:  "其他",
}

// moduleFor 返回路由模板所属的模块键；未命中返回 moduleOther。
func moduleFor(path string) string {
	for _, module := range routeDocsData.ModuleList {
		for _, pattern := range module.Match {
			if ruleMatches(pattern, path) {
				return module.Key
			}
		}
	}
	return moduleOther
}

type RouteMetadata struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	OperationID string `json:"operation_id"`
	Tryable     bool   `json:"tryable"`
}

type openAPIDocument struct {
	OpenAPI string              `json:"openapi"`
	Info    map[string]any      `json:"info"`
	Servers []map[string]string `json:"servers"`
	// Tags 是有序的模块标签列表：顺序即控制台分组顺序。
	Tags       []openAPITag                    `json:"tags"`
	Paths      map[string]map[string]operation `json:"paths"`
	Components map[string]any                  `json:"components"`
}

type operation struct {
	OperationID string `json:"operationId"`
	Tryable     bool   `json:"x-tryable"`
	// Tags 是模块标签（固定取第一个元素），Summary / Description 默认中文，
	// XI18n 提供其他语言的摘要与描述（当前为 en-US）。
	Tags            []string                 `json:"tags,omitempty"`
	Summary         string                   `json:"summary,omitempty"`
	Description     string                   `json:"description,omitempty"`
	XI18n           map[string]operationI18n `json:"x-sb-i18n,omitempty"`
	RequestExample  any                      `json:"x-sb-request-example,omitempty"`
	ResponseExample any                      `json:"x-sb-response-example,omitempty"`
	PasswordFields  []string                 `json:"x-sb-password-fields,omitempty"`
	Parameters      []operationParameter     `json:"parameters,omitempty"`
	RequestBody     *operationBody           `json:"requestBody,omitempty"`
	Responses       map[string]any           `json:"responses"`
	Security        []map[string][]string    `json:"security,omitempty"`
}

// operationI18n 是某个语言下的摘要与描述。
type operationI18n struct {
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
}

// openAPITag 是文档顶层的模块标签（name 稳定、description 可读）。
type openAPITag struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type operationParameter struct {
	Name     string         `json:"name"`
	In       string         `json:"in"`
	Required bool           `json:"required"`
	Schema   map[string]any `json:"schema"`
	Source   *paramSource   `json:"x-sb-source,omitempty"`
}

// paramSource 描述路径参数的取值来源（API 预览用于默认值与下拉）。
type paramSource struct {
	Kind      string   `json:"kind"`
	DependsOn []string `json:"depends_on,omitempty"`
}

// paramSourceRule 是 paramSourceFor 的一条匹配规则；pathContains 为空表示任意路径。
type paramSourceRule struct {
	param        string
	pathContains []string // 命中任一即可
	source       paramSource
}

// paramSourceRules 有序：前缀越具体越靠前，首个命中者生效。
var paramSourceRules = []paramSourceRule{
	{param: "projectID", source: paramSource{Kind: "project"}},
	{param: "databaseID", source: paramSource{Kind: "databases"}},
	{param: "collection", pathContains: []string{"/data/collections/"}, source: paramSource{Kind: "collections", DependsOn: []string{"databaseID"}}},
	{param: "table", pathContains: []string{"/schema/tables/"}, source: paramSource{Kind: "tables", DependsOn: []string{"databaseID"}}},
	{param: "agentID", source: paramSource{Kind: "agents"}},
	{param: "threadID", source: paramSource{Kind: "agent-threads"}},
	{param: "jobID", source: paramSource{Kind: "cron-jobs"}},
	{param: "name", pathContains: []string{"/gofunctions/", "/go/{projectID}/"}, source: paramSource{Kind: "gofunctions"}},
	{param: "id", pathContains: []string{"/function-triggers/"}, source: paramSource{Kind: "function-triggers"}},
	{param: "id", pathContains: []string{"/backups/"}, source: paramSource{Kind: "backups"}},
	{param: "serverID", source: paramSource{Kind: "mcp-servers"}},
	{param: "sandboxID", source: paramSource{Kind: "sandboxes"}},
	{param: "keyID", source: paramSource{Kind: "api-keys"}},
}

// paramSourceFor 返回路径参数的取值来源；没有来源的参数返回 nil，前端保持自由输入。
func paramSourceFor(paramName, path string) *paramSource {
	for _, rule := range paramSourceRules {
		if rule.param != paramName {
			continue
		}
		if len(rule.pathContains) > 0 {
			matched := false
			for _, part := range rule.pathContains {
				if strings.Contains(path, part) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		source := rule.source
		source.DependsOn = append([]string(nil), rule.source.DependsOn...)
		if len(source.DependsOn) == 0 {
			source.DependsOn = nil
		}
		return &source
	}
	return nil
}

type operationBody struct {
	Required bool           `json:"required"`
	Content  map[string]any `json:"content"`
}

var routeParamPattern = regexp.MustCompile(`:([A-Za-z][A-Za-z0-9_]*)`)

func routeMetadata(routes []*echo.Route) []RouteMetadata {
	items := []RouteMetadata{}
	seen := map[string]bool{}
	for _, route := range routes {
		if route == nil || route.Name == "echo_route_not_found" || route.Method == "echo_route_not_found" || !publicAPIRoute(route.Path) {
			continue
		}
		path := openAPIPath(route.Path)
		key := route.Method + " " + path
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, RouteMetadata{Method: route.Method, Path: path, OperationID: operationID(route.Method, path), Tryable: routeTryable(route.Method, route.Path)})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Path == items[j].Path {
			return items[i].Method < items[j].Method
		}
		return items[i].Path < items[j].Path
	})
	return items
}

func publicAPIRoute(path string) bool {
	return (strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/go/") || path == "/health/live" || path == "/health/ready") && !strings.Contains(path, "*")
}

func openAPIPath(path string) string {
	return routeParamPattern.ReplaceAllString(path, "{$1}")
}

func operationID(method, path string) string {
	replacer := strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_", ".", "_")
	return strings.ToLower(method) + replacer.Replace(path)
}

func routeTryable(method, path string) bool {
	if method != http.MethodGet && method != http.MethodPost && method != http.MethodPut && method != http.MethodPatch && method != http.MethodDelete {
		return false
	}
	for _, suffix := range []string{"/realtime", "/export", "/objects/content", "/download", "/oauth2/callback"} {
		if strings.HasSuffix(path, suffix) {
			return false
		}
	}
	return true
}

func publicEndUserAuthRoute(path string) bool {
	for _, suffix := range []string{"/end-users/signup", "/end-users/login", "/end-users/auth-methods", "/end-users/oauth2/start", "/end-users/oauth2/callback", "/end-users/oauth2/exchange"} {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

func buildOpenAPI(routes []*echo.Route) openAPIDocument {
	tags := make([]openAPITag, 0, len(routeDocsData.ModuleList)+1)
	for _, module := range routeDocsData.ModuleList {
		tags = append(tags, openAPITag{Name: module.Key, Description: moduleDescriptions[module.Key]})
	}
	tags = append(tags, openAPITag{Name: moduleOther, Description: moduleDescriptions[moduleOther]})
	document := openAPIDocument{
		OpenAPI:    "3.0.3",
		Info:       map[string]any{"title": "SimpleBase API", "version": "1"},
		Servers:    []map[string]string{{"url": "/"}},
		Tags:       tags,
		Paths:      map[string]map[string]operation{},
		Components: map[string]any{"securitySchemes": map[string]any{"bearerAuth": map[string]any{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}}},
	}
	for _, metadata := range routeMetadata(routes) {
		if document.Paths[metadata.Path] == nil {
			document.Paths[metadata.Path] = map[string]operation{}
		}
		module := moduleFor(metadata.Path)
		item := operation{
			OperationID: metadata.OperationID,
			Tryable:     metadata.Tryable,
			Tags:        []string{module},
			Responses:   map[string]any{"200": map[string]any{"description": "Success"}},
			Security:    []map[string][]string{{"bearerAuth": {}}},
		}
		// 描述来自 route_docs.json；缺失时不输出空字段（测试门禁会提示补齐）。
		if doc, ok := routeDocsData.Operations[metadata.Method+" "+metadata.Path]; ok {
			item.Summary = doc.Summary
			item.Description = doc.Description
			item.RequestExample = doc.RequestExample
			item.ResponseExample = doc.ResponseExample
			item.PasswordFields = doc.PasswordFields
			if doc.Tryable != nil {
				item.Tryable = *doc.Tryable
			}
			if doc.En.Summary != "" || doc.En.Description != "" {
				item.XI18n = map[string]operationI18n{"en-US": {Summary: doc.En.Summary, Description: doc.En.Description}}
			}
		}
		for _, segment := range strings.Split(metadata.Path, "/") {
			if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
				name := strings.Trim(segment, "{}")
				item.Parameters = append(item.Parameters, operationParameter{Name: name, In: "path", Required: true, Schema: map[string]any{"type": "string"}, Source: paramSourceFor(name, metadata.Path)})
			}
		}
		if metadata.Method == http.MethodPost || metadata.Method == http.MethodPut || metadata.Method == http.MethodPatch {
			contentType := "application/json"
			if strings.HasSuffix(metadata.Path, "/import") {
				contentType = "application/x-ndjson"
			}
			item.RequestBody = &operationBody{Required: true, Content: map[string]any{contentType: map[string]any{"schema": map[string]any{}}}}
		}
		if metadata.Path == "/v1/auth/login" || metadata.Path == "/v1/auth/refresh" || metadata.Path == "/v1/openapi.json" || strings.HasPrefix(metadata.Path, "/health/") || publicEndUserAuthRoute(metadata.Path) {
			item.Security = []map[string][]string{}
		}
		document.Paths[metadata.Path][strings.ToLower(metadata.Method)] = item
	}
	return document
}
