// 文件说明：access_rule.go — 集合行级访问规则的读写接口与请求期判定。
//
// 用法
//
//	h := NewDataHandler(svc, true).WithAccessRules(get, put)
//	GET/PUT/DELETE /databases/:databaseID/data/collections/:collection/access
//
// 调用架构
//
//	[上游] internal/api（路由）与 internal/app（注入项目设置读写）
//	         │ 调用本文件
//	         ▼
//	[本文件] internal/api/datahttp/access_rule.go
//	         │ 依赖
//	         ▼
//	[下游] internal/collection（规则模型）、internal/auth（权限判定）、internal/api/httpkit
//
// 主要符号
//
//	type settingGetter / settingPutter
//	(DataHandler) WithAccessRules / GetAccessRule / PutAccessRule / DeleteAccessRule
//	(DataHandler) loadAccessRule / ruleScope
//	isRowAdmin / forbiddenRow

package datahttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/godatabase"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/audit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/collection"
	cquery "github.com/linkxzhou/SimpleBase/internal/collection/query"
)

// auditRecorder 是规则变更的审计端口（只记规则摘要）。
type auditRecorder interface {
	Record(ctx context.Context, e audit.Event) error
}

const accessRuleSettingPrefix = "collection.access."

type settingGetter func(ctx context.Context, projectID, key string) (string, error)
type settingPutter func(ctx context.Context, projectID, key, valueJSON string) error

// WithAccessRules 注入项目设置的读写端口；未注入时规则视为 off。
func (h *DataHandler) WithAccessRules(get settingGetter, put settingPutter) *DataHandler {
	h.getSetting = get
	h.putSetting = put
	return h
}

// WithAudit 注入规则变更的审计端口；未注入时跳过审计（测试与只读实例）。
func (h *DataHandler) WithAudit(rec auditRecorder) *DataHandler {
	h.audit = rec
	return h
}

func accessRuleSettingKey(name string) string { return accessRuleSettingPrefix + name }

// loadAccessRule 读取并解析规则。读取或解析失败必须 fail-closed，不得静默按 off 放行。
func (h *DataHandler) loadAccessRule(ctx context.Context, projectID, name string) (collection.AccessRule, error) {
	if h.getSetting == nil {
		return collection.DefaultAccessRule(), nil
	}
	raw, err := h.getSetting(ctx, projectID, accessRuleSettingKey(name))
	if err != nil {
		return collection.DefaultAccessRule(), err
	}
	return collection.ParseAccessRule(raw)
}

// ruleScope 返回当前请求的规则、主体标识与管理员标记。
func (h *DataHandler) ruleScope(c echo.Context, name string) (collection.AccessRule, string, bool, error) {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return collection.DefaultAccessRule(), "", false, err
	}
	rule, err := h.loadAccessRule(c.Request().Context(), pc.ID, name)
	if err != nil {
		return collection.DefaultAccessRule(), "", false, err
	}
	p := httpkit.PrincipalOf(c)
	return rule, p.Actor(), isRowAdmin(p), nil
}

// accessSubjectOf 把当前主体映射为行级表达式绑定。
// 项目成员取项目角色，API Key 取 apikey，终端用户取 enduser。
func accessSubjectOf(c echo.Context) collection.AccessSubject {
	p := httpkit.PrincipalOf(c)
	subject := collection.AccessSubject{ID: p.Actor()}
	switch {
	case isEndUserPrincipal(p):
		subject.Role = "enduser"
	case p.APIKeyID != "" && p.UserID == "":
		subject.Role = "apikey"
	default:
		subject.Role = string(p.Role)
	}
	return subject
}

// expressionCondition 编译某操作的行级表达式；未声明时返回 ok=false。
// 表达式引用主体但当前主体不可解析时返回错误（fail-closed）。
func (h *DataHandler) expressionCondition(c echo.Context, rule collection.AccessRule, name string, op collection.AccessOp, dialect godatabase.Dialect) (cquery.AccessExpressionSQL, bool, error) {
	expr, ok := rule.ExpressionFor(op)
	if !ok {
		return cquery.AccessExpressionSQL{}, false, nil
	}
	schema, err := h.schema(c.Request().Context(), name)
	if err != nil {
		return cquery.AccessExpressionSQL{}, false, err
	}
	subject := accessSubjectOf(c)
	cond, err := cquery.CompileAccessExpression(expr, subject, schema, dialect)
	if err != nil {
		return cquery.AccessExpressionSQL{}, false, err
	}
	return cond, true, nil
}

// endUserScope 返回终端用户主体的行级作用域：终端用户没有平台权限位，管理员标记恒为 false。
// 第二个返回值为 false 表示当前主体不是终端用户。
func endUserScope(c echo.Context) (string, bool) {
	p := httpkit.PrincipalOf(c)
	if !isEndUserPrincipal(p) {
		return "", false
	}
	return auth.EndUserActor(p.UserID), true
}

// isEndUserPrincipal 判断主体是否为终端用户（由 api.EndUserDataGuard 注入）。
// 终端用户角色为 enduser 且带 UserID；这里不 import api 包，避免循环依赖。
func isEndUserPrincipal(p auth.Principal) bool {
	return p.Role == auth.Role("enduser") && p.UserID != ""
}

// endUserRowRuleRequired 要求终端用户访问的操作带 owner 限制：
// 读要求 owner_read / owner_write，写要求 owner_write；否则拒绝。
func endUserRowRuleRequired(c echo.Context) error {
	return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusForbidden, "enduser_row_rule_required", "collection must enable row-level rules for end users", httpkit.RequestID(c)))
}

// endUserCanRead 判断终端用户能否执行该读操作：owner 模式或表达式必须引用 auth.id。
func endUserCanRead(rule collection.AccessRule, op collection.AccessOp) bool {
	return rule.RestrictsReadOp(op)
}

// endUserCanWrite 判断终端用户能否执行该写操作：owner_write 或表达式必须引用 auth.id。
func endUserCanWrite(rule collection.AccessRule, op collection.AccessOp) bool {
	if _, ok := rule.ExpressionFor(op); ok {
		return rule.Rules.UsesAuthID(op)
	}
	return rule.RestrictsWrite()
}

// isRowAdmin 判断主体是否绕过行级规则。
func isRowAdmin(p auth.Principal) bool {
	return p.HasPermission(auth.DatabaseAdmin) || p.HasPermission(auth.ProjectAdmin)
}

// GetAccessRule 返回集合的行级规则。
func (h *DataHandler) GetAccessRule(c echo.Context) error {
	name := c.Param("collection")
	rule, err := h.loadAccessRule(c.Request().Context(), httpkit.ProjectID(c), name)
	if err != nil {
		return h.ruleError(c, err)
	}
	return c.JSON(http.StatusOK, accessRuleResponse(rule))
}

// PutAccessRule 覆盖集合的行级规则，仅项目管理员可调用（路由层已校验）。
// 规则包含 owner 模式与可选的按操作表达式；表达式无法解析或引用未允许绑定时拒绝落库。
func (h *DataHandler) PutAccessRule(c echo.Context) error {
	name := c.Param("collection")
	var req collection.AccessRule
	if err := c.Bind(&req); err != nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "invalid_request", "invalid access rule", httpkit.RequestID(c)))
	}
	rule := req.Normalize()
	if err := rule.Validate(); err != nil {
		return h.putRuleError(c, err)
	}
	if schema, err := h.schema(c.Request().Context(), name); err == nil && schema != nil && len(schema.Fields) > 0 {
		found := false
		for _, field := range schema.Fields {
			if field.Name == rule.OwnerField {
				found = true
				break
			}
		}
		if !found {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "invalid_request", "owner field must be a collection field", httpkit.RequestID(c)))
		}
		// 表达式引用的字段必须已登记，避免保存后在读取时才 fail-closed。
		if err := validateExpressionFields(rule, schema); err != nil {
			return h.putRuleError(c, err)
		}
		dialect, _ := godatabase.DialectFor(godatabase.EngineDuckDB)
		for op, expr := range rule.Rules {
			if op == collection.AccessOpCreate {
				_, err = cquery.EvaluateAccessSubjectExpression(expr, collection.AccessSubject{ID: "user:validation", Role: "user"})
			} else {
				_, err = cquery.CompileAccessExpression(expr, collection.AccessSubject{ID: "user:validation", Role: "user"}, schema, dialect)
			}
			if err != nil {
				return h.putRuleError(c, fmt.Errorf("%w: %v", collection.ErrAccessRuleInvalid, err))
			}
		}
	}
	if h.putSetting == nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusServiceUnavailable, "access_rule_unavailable", "access rules are not configured", httpkit.RequestID(c)))
	}
	payload, err := json.Marshal(rule)
	if err != nil {
		return h.ruleError(c, err)
	}
	if err := h.putSetting(c.Request().Context(), httpkit.ProjectID(c), accessRuleSettingKey(name), string(payload)); err != nil {
		return h.ruleError(c, err)
	}
	h.recordAccessChange(c, name, rule)
	return c.JSON(http.StatusOK, accessRuleResponse(rule))
}

// DeleteAccessRule 把规则恢复为 off。
func (h *DataHandler) DeleteAccessRule(c echo.Context) error {
	name := c.Param("collection")
	if h.putSetting == nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusServiceUnavailable, "access_rule_unavailable", "access rules are not configured", httpkit.RequestID(c)))
	}
	rule := collection.DefaultAccessRule()
	payload, _ := json.Marshal(rule)
	if err := h.putSetting(c.Request().Context(), httpkit.ProjectID(c), accessRuleSettingKey(name), string(payload)); err != nil {
		return h.ruleError(c, err)
	}
	h.recordAccessChange(c, name, rule)
	return c.JSON(http.StatusOK, accessRuleResponse(rule))
}

func (h *DataHandler) recordAccessChange(c echo.Context, name string, rule collection.AccessRule) {
	if h.audit == nil {
		return
	}
	_ = h.audit.Record(c.Request().Context(), audit.Event{
		ProjectID:   httpkit.ProjectID(c),
		PrincipalID: httpkit.PrincipalOf(c).Actor(),
		Kind:        "config_change",
		RequestID:   httpkit.RequestID(c),
		Status:      "ok",
		Detail:      "collection.access " + name + " mode=" + string(rule.Mode) + " owner=" + rule.OwnerField + " expressions=" + formatAccessOps(rule.Rules),
	})
}

// formatAccessOps 输出已声明表达式的操作名（不含表达式正文）。
func formatAccessOps(exprs collection.AccessRuleExpressions) string {
	if len(exprs) == 0 {
		return "-"
	}
	ops := exprs.SortedOps()
	names := make([]string, 0, len(ops))
	for _, op := range ops {
		names = append(names, string(op))
	}
	return strings.Join(names, ",")
}

type accessRuleResponseBody struct {
	Mode       collection.AccessMode            `json:"mode"`
	OwnerField string                           `json:"owner_field"`
	Rules      collection.AccessRuleExpressions `json:"rules,omitempty"`
	Enforced   bool                             `json:"enforced"`
}

func accessRuleResponse(rule collection.AccessRule) accessRuleResponseBody {
	if strings.TrimSpace(rule.OwnerField) == "" {
		rule.OwnerField = collection.DefaultOwnerField
	}
	return accessRuleResponseBody{
		Mode:       rule.Mode,
		OwnerField: rule.OwnerField,
		Rules:      rule.Rules,
		Enforced:   rule.Enforced(),
	}
}

func (h *DataHandler) ruleError(c echo.Context, err error) error {
	if errors.Is(err, collection.ErrAccessRuleInvalid) {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusInternalServerError, "access_rule_invalid", "collection access rule is invalid", httpkit.RequestID(c)))
	}
	if apiErr, ok := err.(*httpkit.APIError); ok {
		return httpkit.WriteError(c, apiErr)
	}
	return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusInternalServerError, "access_rule_unavailable", "collection access rule is unavailable", httpkit.RequestID(c)))
}

// putRuleError 把规则校验失败映射为 400（保存阶段的表达式错误应可读，而不是 500）。
func (h *DataHandler) putRuleError(c echo.Context, err error) error {
	if errors.Is(err, collection.ErrAccessRuleInvalid) {
		var validation *collection.ValidationError
		if errors.As(err, &validation) {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, validation.Code, validation.Message, httpkit.RequestID(c)))
		}
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "access_rule_invalid", "collection access rule is invalid", httpkit.RequestID(c)))
	}
	return h.ruleError(c, err)
}

// validateExpressionFields 校验表达式引用的文档字段都已登记（create 表达式不含文档字段，跳过）。
func validateExpressionFields(rule collection.AccessRule, schema *collection.Collection) error {
	registered := make(map[string]struct{}, len(schema.Fields))
	for _, f := range schema.Fields {
		registered[f.Name] = struct{}{}
	}
	for op, expr := range rule.Rules {
		if op == collection.AccessOpCreate {
			continue
		}
		for _, name := range referencedFieldNames(expr) {
			if name == collection.AccessBindingID || name == collection.AccessBindingRole {
				continue
			}
			if _, ok := registered[name]; !ok {
				return fmt.Errorf("%w: expression references unknown field %q", collection.ErrAccessRuleInvalid, name)
			}
		}
	}
	return nil
}

// referencedFieldNames 粗提取表达式中作为操作数出现的标识符（不含字面量）。
func referencedFieldNames(expr string) []string {
	var out []string
	for _, token := range strings.FieldsFunc(expr, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '(' || r == ')' || r == '=' || r == '!' || r == '<' || r == '>' || r == '&' || r == '|'
	}) {
		if token == "" || strings.HasPrefix(token, `"`) || token == "&&" || token == "||" {
			continue
		}
		if _, err := strconv.ParseFloat(token, 64); err == nil {
			continue
		}
		out = append(out, token)
	}
	return out
}

func forbiddenRow(c echo.Context) error {
	return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusForbidden, "forbidden_row", "row is not accessible", httpkit.RequestID(c)))
}
