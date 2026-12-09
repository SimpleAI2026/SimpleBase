// 文件说明：access_expr.go — 行级规则按操作表达式（add-row-rules-remote-databases-and-vectors）
//
// 用法
//
//	exprs, err := collection.ParseAccessExpressions(rawJSON) // 解析 {list,view,create,update,delete}
//	collection.ValidateAccessExpression(`owner_id = @request.auth.id`, collection.AccessOpList)
//	exprs.UsesSubject(op) // 该操作的表达式是否引用 @request.auth.*（构成行级限制）
//
// 调用架构
//
//	[上游] internal/api/datahttp（集合文档 API）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/collection/access_expr.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库；SQL 编译在 internal/collection/query（该包依赖本包，不能反向引用）
//
// 主要符号
//
//	type AccessOp / type AccessRuleExpressions
//	ParseAccessExpressions / ValidateAccessExpression / SortedOps / UsesSubject
package collection

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// AccessOp 是行级规则作用的操作（对齐 PocketBase list / view / create / update / delete）。
type AccessOp string

// 行级规则支持的操作。
const (
	AccessOpList   AccessOp = "list"
	AccessOpView   AccessOp = "view"
	AccessOpCreate AccessOp = "create"
	AccessOpUpdate AccessOp = "update"
	AccessOpDelete AccessOp = "delete"
)

// AccessOps 是全部操作，按固定顺序输出（预览与审计用）。
var AccessOps = []AccessOp{AccessOpList, AccessOpView, AccessOpCreate, AccessOpUpdate, AccessOpDelete}

// 行级表达式的只读主体绑定名。
const (
	AccessBindingID   = "@request.auth.id"
	AccessBindingRole = "@request.auth.role"
)

// AccessRuleExpressions 是按操作的表达式规则；省略的操作回退 owner 模式或项目权限。
type AccessRuleExpressions map[AccessOp]string

// ParseAccessExpressions 解析表达式规则 JSON（形如 {"list":"...","view":"..."}）。
// 空串、空对象与 null 视为无表达式。
func ParseAccessExpressions(raw string) (AccessRuleExpressions, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var exprs AccessRuleExpressions
	if err := json.Unmarshal([]byte(raw), &exprs); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAccessRuleInvalid, err)
	}
	for op, expr := range exprs {
		switch op {
		case AccessOpList, AccessOpView, AccessOpCreate, AccessOpUpdate, AccessOpDelete:
		default:
			return nil, fmt.Errorf("%w: unknown operation %q", ErrAccessRuleInvalid, op)
		}
		if err := ValidateAccessExpression(expr, op); err != nil {
			return nil, err
		}
	}
	return exprs, nil
}

// SortedOps 返回已声明表达式的操作（固定顺序）。
func (e AccessRuleExpressions) SortedOps() []AccessOp {
	out := make([]AccessOp, 0, len(e))
	for _, op := range AccessOps {
		if _, ok := e[op]; ok {
			out = append(out, op)
		}
	}
	return out
}

// accessSubjectPattern 匹配只读主体绑定。
var accessSubjectPattern = regexp.MustCompile(`@request\.auth\.(id|role)`)

// accessBannedPattern 匹配 P0 不支持的绑定（跨集合子查询与请求体）。
var accessBannedPattern = regexp.MustCompile(`@collection\b|@request\.body\b`)

// accessRequestPattern 匹配任意 @request.* 绑定（用于发现非法绑定名）。
var accessRequestPattern = regexp.MustCompile(`@request\.[A-Za-z_][A-Za-z0-9_.]*`)

var (
	accessStringPattern     = regexp.MustCompile(`"(?:\\.|[^"\\])*"`)
	accessIdentifierPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

// ValidateAccessExpression 校验表达式在 P0 精简集内：
//
//   - 禁止 @collection 与 @request.body；
//   - @request.* 只允许 auth.id 与 auth.role；
//   - 长度上限 2048，且不得含分号 / NUL；
//   - create 只能引用主体（没有文档字段可比）。
func ValidateAccessExpression(expr string, op AccessOp) error {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return nil
	}
	if len(trimmed) > 2048 || strings.ContainsRune(trimmed, 0) || strings.Contains(trimmed, ";") {
		return fmt.Errorf("%w: invalid expression", ErrAccessRuleInvalid)
	}
	if accessBannedPattern.MatchString(trimmed) {
		return fmt.Errorf("%w: @collection and @request.body are not allowed", ErrAccessRuleInvalid)
	}
	for _, match := range accessRequestPattern.FindAllString(trimmed, -1) {
		switch match {
		case "@request.auth.id", "@request.auth.role":
		default:
			return fmt.Errorf("%w: binding %q is not allowed", ErrAccessRuleInvalid, match)
		}
	}
	if op == AccessOpCreate {
		if !accessSubjectPattern.MatchString(trimmed) {
			return fmt.Errorf("%w: create expression must reference @request.auth", ErrAccessRuleInvalid)
		}
		replaced := strings.NewReplacer(AccessBindingID, "authID", AccessBindingRole, "authRole").Replace(trimmed)
		replaced = accessStringPattern.ReplaceAllString(replaced, `""`)
		for _, identifier := range accessIdentifierPattern.FindAllString(replaced, -1) {
			switch identifier {
			case "authID", "authRole", "true", "false", "null":
			default:
				return fmt.Errorf("%w: document fields are not allowed in create expression", ErrAccessRuleInvalid)
			}
		}
	}
	return nil
}

// UsesSubject 表示该操作的表达式引用了 @request.auth.*。
// 未声明表达式时返回 false。
func (e AccessRuleExpressions) UsesSubject(op AccessOp) bool {
	expr, ok := e[op]
	return ok && accessSubjectPattern.MatchString(expr)
}

// UsesAuthID 表示该操作的表达式引用了 @request.auth.id，因而构成 owner 限制。
func (e AccessRuleExpressions) UsesAuthID(op AccessOp) bool {
	expr, ok := e[op]
	return ok && strings.Contains(expr, AccessBindingID)
}

// AccessSubject 是行级表达式的求值主体（只读绑定）。
type AccessSubject struct {
	// ID 是主体稳定标识（@request.auth.id）：user:<id> / key:<id> / enduser:<id>。
	ID string
	// Role 是角色枚举（@request.auth.role）：项目角色 / apikey / enduser。
	Role string
}

// Present 表示主体是否可解析。
func (s AccessSubject) Present() bool { return s.ID != "" || s.Role != "" }

// OwnerExpression 返回 owner 模式等价的表达式（控制台只读预览用）。
// ownerField 取集合配置值；create / update / delete 在 owner_read 下不附加行级限制。
func OwnerExpression(mode AccessMode, ownerField string, op AccessOp) (string, bool) {
	if ownerField == "" {
		ownerField = DefaultOwnerField
	}
	switch mode {
	case AccessOwnerWrite:
		return ownerField + " = @request.auth.id", true
	case AccessOwnerRead:
		if op == AccessOpList || op == AccessOpView {
			return ownerField + " = @request.auth.id", true
		}
		return "", false
	default:
		return "", false
	}
}

// SortedExpressionOps 返回全部操作的等价表达式映射（固定顺序；Restricted=false 表示不附加限制）。
type OwnerExpressionPreview struct {
	Op         AccessOp
	Expression string
	Restricted bool
}

func SortedExpressionOps(mode AccessMode, ownerField string) []OwnerExpressionPreview {
	out := make([]OwnerExpressionPreview, 0, len(AccessOps))
	for _, op := range AccessOps {
		expr, ok := OwnerExpression(mode, ownerField, op)
		out = append(out, OwnerExpressionPreview{Op: op, Expression: expr, Restricted: ok})
	}
	return out
}
