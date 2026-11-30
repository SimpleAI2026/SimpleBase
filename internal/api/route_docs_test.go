// 文件说明：route_docs_test.go — internal/api 的单元测试（TestRouteDocsEveryPublicRouteClassified、TestRouteDocsEveryOperationDocumented 等）
//
// 用法
//
//	go test ./internal/api -run 'TestRouteDocs'
//
// 调用架构
//
//	[上游] 无（单元测试）
//	         │
//	         ▼
//	[本文件] internal/api/route_docs_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] route_meta.go, route_docs.json, route_meta_test.go
//	[关键引用] TestRouteDocsEveryPublicRouteClassified ← 本文件
//
// 主要符号
//
//	TestRouteDocsEveryPublicRouteClassified(t *testing.T)
//	TestRouteDocsEveryOperationDocumented(t *testing.T)
//	TestRouteDocsNoStaleOperations(t *testing.T)
//	TestOpenAPIModuleTagsAndI18n(t *testing.T)

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

// publicRouteKeys 返回全量路由下的公开接口键（"METHOD openapiPath"）。
func publicRouteKeys(t *testing.T) []string {
	t.Helper()
	deps, _ := fullRouterDeps(t)
	keys := make([]string, 0)
	for _, item := range routeMetadata(NewRouter(deps).Routes()) {
		keys = append(keys, item.Method+" "+item.Path)
	}
	sort.Strings(keys)
	return keys
}

func TestRouteDocsEveryPublicRouteClassified(t *testing.T) {
	var unclassified []string
	for _, key := range publicRouteKeys(t) {
		path := strings.SplitN(key, " ", 2)[1]
		if moduleFor(path) == moduleOther {
			unclassified = append(unclassified, key)
		}
	}
	if len(unclassified) > 0 {
		t.Fatalf("以下路由未归入任何模块，请在 route_docs.json 的 modules 中补充匹配规则：\n  %s", strings.Join(unclassified, "\n  "))
	}
}

func TestRouteDocsEveryOperationDocumented(t *testing.T) {
	var missingSummary, missingDesc []string
	for _, key := range publicRouteKeys(t) {
		doc, ok := routeDocsData.Operations[key]
		if !ok || strings.TrimSpace(doc.Summary) == "" {
			missingSummary = append(missingSummary, key)
			continue
		}
		if strings.TrimSpace(doc.Description) == "" {
			missingDesc = append(missingDesc, key)
		}
	}
	if len(missingSummary) > 0 {
		t.Fatalf("以下接口缺少中文 summary，请在 route_docs.json 的 operations 中补充：\n  %s", strings.Join(missingSummary, "\n  "))
	}
	if len(missingDesc) > 0 {
		t.Logf("以下接口暂缺 description（允许分批补齐）：\n  %s", strings.Join(missingDesc, "\n  "))
	}
}

func TestRouteDocsNoStaleOperations(t *testing.T) {
	known := map[string]bool{}
	for _, key := range publicRouteKeys(t) {
		known[key] = true
	}
	var stale, incomplete []string
	for key, doc := range routeDocsData.Operations {
		// 测试夹具只挂载部分 handler（KV / 云函数 / 沙盒等未注入），
		// 「夹具里没有」不等于「路由不存在」，这里只告警；真正陈旧的键会在
		// TestRouteDocsEveryOperationDocumented 之外由人工清理。
		if !known[key] {
			stale = append(stale, key)
		}
		if strings.TrimSpace(doc.Summary) == "" || strings.TrimSpace(doc.Description) == "" {
			incomplete = append(incomplete, key+" (missing zh summary/description)")
		}
		if doc.En.Summary == "" || doc.En.Description == "" {
			incomplete = append(incomplete, key+" (missing en summary/description)")
		}
	}
	if len(incomplete) > 0 {
		t.Fatalf("route_docs.json 存在不完整的条目：\n  %s", strings.Join(incomplete, "\n  "))
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Logf("以下键未出现在测试夹具路由表中（请确认它们仍由生产装配挂载，否则删除）：%s", strings.Join(stale, ", "))
	}
}

func TestOpenAPIModuleTagsAndI18n(t *testing.T) {
	deps, _ := fullRouterDeps(t)
	e := NewRouter(deps)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	var doc struct {
		Tags []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tags"`
		Paths map[string]map[string]struct {
			Tags        []string `json:"tags"`
			Summary     string   `json:"summary"`
			Description string   `json:"description"`
			XI18n       map[string]struct {
				Summary     string `json:"summary"`
				Description string `json:"description"`
			} `json:"x-sb-i18n"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	// 顶层 tags 有序且覆盖全部模块 + other。
	if len(doc.Tags) != len(routeDocsData.ModuleList)+1 || doc.Tags[len(doc.Tags)-1].Name != moduleOther {
		t.Fatalf("tags = %+v", doc.Tags)
	}
	// 数据库列表接口：模块 database，带中英文。
	db := doc.Paths["/v1/projects/{projectID}/databases"]["get"]
	if len(db.Tags) != 1 || db.Tags[0] != "database" {
		t.Fatalf("databases tags = %v", db.Tags)
	}
	if db.Summary == "" || db.Description == "" {
		t.Fatal("databases must have summary and description")
	}
	if db.XI18n["en-US"].Summary == "" || db.XI18n["en-US"].Description == "" {
		t.Fatalf("databases must have en-US i18n: %+v", db.XI18n)
	}
	// 每个操作都有且只有一个标签，且是顶层 tags 之一。
	valid := map[string]bool{}
	for _, tag := range doc.Tags {
		valid[tag.Name] = true
	}
	for path, methods := range doc.Paths {
		for method, op := range methods {
			if len(op.Tags) != 1 || !valid[op.Tags[0]] {
				t.Fatalf("%s %s tags = %v", strings.ToUpper(method), path, op.Tags)
			}
		}
	}
}
