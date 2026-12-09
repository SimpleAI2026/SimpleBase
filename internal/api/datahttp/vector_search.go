// 文件说明：vector_search.go — 集合向量相似度检索（add-row-rules-remote-databases-and-vectors 第三章）
//
// 用法
//
//	h.VectorSearch(c)  // POST /databases/:databaseID/data/collections/:collection/vector-search
//
// 调用架构
//
//	[上游] internal/api（路由）
//	         │ 调用本文件
//	         ▼
//	[本文件] internal/api/datahttp/vector_search.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase（方言）、internal/collection（规则与 schema）
//
// 主要符号
//
//	(DataHandler) VectorSearch
//
// 约束：
//   - 相似度检索 P0 只保证 DuckDB；SQLite 返回 engine_capability_unsupported；
//   - 行级读规则（表达式或 owner）在排序与 top_k 之前作为 WHERE 条件生效；
//   - top_k 有上限；响应默认不含向量字段本身。
package datahttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/collection"
	cquery "github.com/linkxzhou/SimpleBase/internal/collection/query"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// DefaultVectorTopK / MaxVectorTopK 是相似度检索的默认与最大返回条数。
const (
	DefaultVectorTopK = 10
	MaxVectorTopK     = 100
)

// MaxVectorQueryValues 是查询向量允许的最大长度（防止超大请求体）。
const MaxVectorQueryValues = collection.MaxVectorDimensions

type vectorSearchRequest struct {
	Field         string    `json:"field"`
	Vector        []float64 `json:"vector"`
	Metric        string    `json:"metric,omitempty"`
	TopK          int       `json:"top_k,omitempty"`
	Threshold     *float64  `json:"threshold,omitempty"`
	IncludeVector bool      `json:"include_vector,omitempty"`
}

type vectorSearchItem struct {
	documentDTO
	Score float64 `json:"score"`
}

// VectorSearch 在集合上执行相似度检索。
//
// 行级读规则先以 WHERE 条件过滤，再按距离排序与 top_k 截断，保证不会先取全局
// top_k 再过滤（那会漏结果并通过数量泄露他人行）。
func (h *DataHandler) VectorSearch(c echo.Context) error {
	name, err := collectionParam(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	var req vectorSearchRequest
	if err := httpkit.DecodeJSONBody(c, &req, false); err != nil {
		return httpkit.WriteError(c, err)
	}
	req.Field = strings.TrimSpace(req.Field)
	if req.Field == "" || len(req.Vector) == 0 {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "field and vector required"))
	}
	if req.Metric == "" {
		req.Metric = "cosine"
	}
	if req.Metric != "cosine" && req.Metric != "l2" {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "metric must be cosine or l2"))
	}
	if req.TopK <= 0 {
		req.TopK = DefaultVectorTopK
	}
	if req.TopK > MaxVectorTopK {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "vector_top_k_too_large", "top_k exceeds the maximum", httpkit.RequestID(c)))
	}
	if len(req.Vector) > MaxVectorQueryValues {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "vector_dimension_mismatch", "query vector is too large", httpkit.RequestID(c)))
	}
	for _, v := range req.Vector {
		if v != v || v > 1e308 || v < -1e308 { // NaN / Inf
			return httpkit.WriteError(c, httpkit.BadRequest(c, "vector items must be finite numbers"))
		}
	}
	db, lease, err := h.acquireDatabase(c, godatabase.ReadOnly)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	defer lease.Release()
	engine, err := catalog.DatabaseEngine(db.DatabasePath)
	if err != nil {
		engine = catalog.EngineDuckDB
	}
	if engine != catalog.EngineDuckDB {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "engine_capability_unsupported", "vector similarity search requires duckdb", httpkit.RequestID(c)))
	}
	dialect, err := godatabase.DialectFor(engine)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	schema, err := h.schema(c.Request().Context(), name)
	if err != nil {
		return validationAPIError(c, err)
	}
	field, ok := vectorField(schema, req.Field)
	if !ok {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "field_not_vector", "field is not a vector field", httpkit.RequestID(c)))
	}
	if len(req.Vector) != collection.VectorDimensions(field) {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "vector_dimension_mismatch", "query vector dimensions do not match the field", httpkit.RequestID(c)))
	}
	rule, actor, admin, err := h.ruleScope(c, name)
	if err != nil {
		return h.ruleError(c, err)
	}
	if isEndUserPrincipal(httpkit.PrincipalOf(c)) && !endUserCanRead(rule, collection.AccessOpList) {
		return endUserRowRuleRequired(c)
	}
	// 行级过滤条件：list 表达式 → owner 等值 → 不注入。
	var where []string
	var args []any
	if !admin {
		if cond, ok, cerr := h.expressionCondition(c, rule, name, collection.AccessOpList, dialect); cerr != nil {
			return h.ruleError(c, cerr)
		} else if ok {
			where = append(where, cond.SQL)
			args = append(args, cond.Args...)
		} else if rule.RestrictsRead() {
			where = append(where, cquery.OwnerCondition(dialect, rule.OwnerField))
			args = append(args, actor)
		}
	}
	queryJSON, _ := json.Marshal(req.Vector)
	vectorType := fmt.Sprintf("DOUBLE[%d]", len(req.Vector))
	vectorValue := "(" + dialect.JSONExtractText("$."+req.Field) + ")::" + vectorType
	distance := "array_cosine_distance(" + vectorValue + ", ?::" + vectorType + ")"
	if req.Metric == "l2" {
		distance = "array_distance(" + vectorValue + ", ?::" + vectorType + ")"
	}
	// 占位符在 SQL 中的出现顺序决定参数顺序：
	// SELECT 距离函数（查询向量）→ WHERE 行级过滤 → WHERE 阈值（再次出现查询向量）→ LIMIT。
	sql := "SELECT id, data, created_at, updated_at, " + distance + " AS score FROM " + collectionSource(name, schema)
	orderedArgs := []any{string(queryJSON)}
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
		orderedArgs = append(orderedArgs, args...)
	}
	if req.Threshold != nil {
		sql += whereClause(len(where) > 0) + distance + " <= ?"
		orderedArgs = append(orderedArgs, string(queryJSON), *req.Threshold)
	}
	sql += " ORDER BY score ASC LIMIT ?"
	orderedArgs = append(orderedArgs, req.TopK)
	result, err := lease.Query(c.Request().Context(), godatabase.Statement{SQL: sql, Args: orderedArgs}, req.TopK)
	if err != nil {
		if isMissingRelation(err) {
			return c.JSON(http.StatusOK, map[string]any{"items": []vectorSearchItem{}})
		}
		return httpkit.WriteError(c, err)
	}
	items := make([]vectorSearchItem, 0, len(result.Rows))
	for _, row := range result.Rows {
		if len(row) < 5 {
			continue
		}
		dto, derr := rowDocument(row[:4], nil)
		if derr != nil {
			continue
		}
		score, _ := row[4].(float64)
		if !req.IncludeVector {
			dto.Data = withoutVectorFields(schema, dto.Data)
		}
		dto.Data = collection.HideDocumentFields(dto.Data, hiddenFieldNames(schema))
		items = append(items, vectorSearchItem{documentDTO: dto, Score: score})
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items, "metric": req.Metric, "request_id": httpkit.RequestID(c)})
}

// whereClause 返回带前导 AND 的片段（已有条件时）或 WHERE（无条件时）。
func whereClause(hasCondition bool) string {
	if hasCondition {
		return " AND "
	}
	return " WHERE "
}

// vectorField 返回集合中指定名称的向量字段。
func vectorField(schema *collection.Collection, name string) (collection.Field, bool) {
	if schema == nil {
		return collection.Field{}, false
	}
	for _, f := range schema.Fields {
		if f.Name == name && f.Type == "vector" {
			return f, true
		}
	}
	return collection.Field{}, false
}

// withoutVectorFields 从文档中移除全部向量字段（响应默认不回传向量本身）。
func withoutVectorFields(schema *collection.Collection, doc map[string]any) map[string]any {
	if schema == nil || doc == nil {
		return doc
	}
	for _, f := range schema.Fields {
		if f.Type == "vector" {
			delete(doc, f.Name)
		}
	}
	return doc
}

// VectorSearchRoutePath 是检索路由相对集合的路径后缀（路由注册与清单测试共用）。
const VectorSearchRoutePath = "/vector-search"
