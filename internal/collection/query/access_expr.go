// 文件说明：access_expr.go — 行级表达式到 SQL 的编译（add-row-rules-remote-databases-and-vectors）
//
// 用法
//
//	cond, err := query.CompileAccessExpression(expr, subject, schema, dialect)
//	// cond.SQL 可直接作为 WHERE 条件；cond.Args 为参数
//
// 调用架构
//
//	[上游] internal/api/datahttp（集合文档列表 / 按 id / 聚合 / 导出）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/collection/query/access_expr.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase（方言）、internal/collection（规则与校验错误）
//	[同包] filter.go（复用词法）
//
// 主要符号
//
//	type AccessExpressionSQL struct{…}
//	CompileAccessExpression
package query

import (
	"strconv"
	"strings"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/collection"
)

// AccessExpressionSQL 是编译后的行级表达式。
type AccessExpressionSQL struct {
	SQL  string
	Args []any
}

// CompileAccessExpression 把行级表达式编译为 SQL 条件。
//
// 语法与集合过滤语言同构（比较 / && / || / 括号 / in / null 检查），
// @request.auth.id 与 @request.auth.role 作为参数绑定，不做字符串拼接。
// 表达式无法解析、引用未登记字段或主体缺失时返回错误（调用方 fail-closed）。
func CompileAccessExpression(expr string, subject collection.AccessSubject, schema *collection.Collection, dialect godatabase.Dialect) (AccessExpressionSQL, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return AccessExpressionSQL{}, nil
	}
	if !subject.Present() {
		return AccessExpressionSQL{}, accessExprError("auth subject is unavailable")
	}
	// @request.auth.* 不符合过滤词法的字段名规则，先替换为合法占位标识符再解析。
	replaced := strings.ReplaceAll(trimmed, collection.AccessBindingID, accessBindingIDToken)
	replaced = strings.ReplaceAll(replaced, collection.AccessBindingRole, accessBindingRoleToken)
	tokens, err := lexFilter(replaced)
	if err != nil {
		return AccessExpressionSQL{}, err
	}
	p := &accessExprParser{tokens: tokens, schema: schema, dialect: dialect, subject: subject}
	sql, err := p.parseOr()
	if err != nil {
		return AccessExpressionSQL{}, err
	}
	if p.pos != len(p.tokens) {
		return AccessExpressionSQL{}, accessExprError("unexpected token")
	}
	return AccessExpressionSQL{SQL: sql, Args: p.args}, nil
}

// accessBindingIDToken / accessBindingRoleToken 是主体绑定在词法阶段的占位标识符。
const (
	accessBindingIDToken   = "sbAccessAuthId"
	accessBindingRoleToken = "sbAccessAuthRole"
)

func accessExprError(message string) error {
	return &collection.ValidationError{Code: "invalid_filter", Message: message}
}

// accessExprParser 是行级表达式的递归下降解析器。
type accessExprParser struct {
	tokens  []filterToken
	pos     int
	schema  *collection.Collection
	dialect godatabase.Dialect
	subject collection.AccessSubject
	args    []any
}

func (p *accessExprParser) parseOr() (string, error) {
	left, err := p.parseAnd()
	if err != nil {
		return "", err
	}
	for p.take("||") {
		right, err := p.parseAnd()
		if err != nil {
			return "", err
		}
		left = "(" + left + " OR " + right + ")"
	}
	return left, nil
}

func (p *accessExprParser) parseAnd() (string, error) {
	left, err := p.parseTerm()
	if err != nil {
		return "", err
	}
	for p.take("&&") {
		right, err := p.parseTerm()
		if err != nil {
			return "", err
		}
		left = "(" + left + " AND " + right + ")"
	}
	return left, nil
}

func (p *accessExprParser) parseTerm() (string, error) {
	if p.take("(") {
		expr, err := p.parseOr()
		if err != nil {
			return "", err
		}
		if !p.take(")") {
			return "", accessExprError("missing closing parenthesis")
		}
		return "(" + expr + ")", nil
	}
	fieldToken, err := p.expect("field")
	if err != nil {
		return "", err
	}
	// 左侧可以是文档字段，也可以是主体绑定（如 @request.auth.role = "admin"）。
	leftSQL, err := p.leftOperandSQL(fieldToken.text)
	if err != nil {
		return "", err
	}
	if p.take("is") {
		not := p.take("not")
		if !p.take("null") {
			return "", accessExprError("expected null")
		}
		if not {
			return leftSQL + " IS NOT NULL", nil
		}
		return leftSQL + " IS NULL", nil
	}
	op, err := p.expect("op")
	if err != nil {
		return "", err
	}
	switch op.text {
	case "=", "!=", ">", ">=", "<", "<=":
	default:
		return "", accessExprError("unsupported operator in access expression")
	}
	// 右侧：主体绑定、常量或 null。
	if p.pos < len(p.tokens) && p.tokens[p.pos].kind == "field" && isAccessBinding(p.tokens[p.pos].text) {
		binding := p.tokens[p.pos].text
		p.pos++
		value := p.bindingValue(binding)
		if value == "" {
			return "", accessExprError("auth binding is unavailable")
		}
		p.args = append(p.args, value)
		return leftSQL + " " + op.text + " ?", nil
	}
	value, err := p.value()
	if err != nil {
		return "", err
	}
	if value == nil {
		if op.text == "=" {
			return leftSQL + " IS NULL", nil
		}
		if op.text == "!=" {
			return leftSQL + " IS NOT NULL", nil
		}
		return "", accessExprError("null requires = or !=")
	}
	arg, err := filterArg(p.documentField(fieldToken.text), value)
	if err != nil {
		return "", err
	}
	p.args = append(p.args, arg)
	return leftSQL + " " + op.text + " ?", nil
}

// leftOperandSQL 返回比较左侧的 SQL：主体绑定为参数占位，文档字段为 JSON 路径表达式。
// 主体绑定作左侧时参数顺序要按出现顺序追加（先左后右）。
func (p *accessExprParser) leftOperandSQL(name string) (string, error) {
	if isAccessBinding(name) {
		value := p.bindingValue(name)
		if value == "" {
			return "", accessExprError("auth binding is unavailable")
		}
		p.args = append(p.args, value)
		return "?", nil
	}
	return p.documentFieldSQL(name)
}

func (p *accessExprParser) documentField(name string) collection.Field {
	if p.schema == nil {
		return collection.Field{Name: name, Type: "text"}
	}
	for _, f := range p.schema.Fields {
		if f.Name == name {
			return f
		}
	}
	return collection.Field{Name: name, Type: "text"}
}

func (p *accessExprParser) documentFieldSQL(name string) (string, error) {
	if p.schema == nil {
		return "", &collection.ValidationError{Code: "schema_not_registered", Field: name, Message: "schema required for access expression"}
	}
	for _, f := range p.schema.Fields {
		if f.Name != name {
			continue
		}
		path := "$." + name
		switch f.Type {
		case "number":
			return p.dialect.JSONExtractNumber(path), nil
		case "bool":
			return p.dialect.JSONExtractBool(path), nil
		case "date":
			return p.dialect.CastTimestamp(p.dialect.JSONExtractText(path)), nil
		default:
			return p.dialect.JSONExtractText(path), nil
		}
	}
	return "", &collection.ValidationError{Code: "unknown_field", Field: name, Message: "field is not registered"}
}

func (p *accessExprParser) bindingValue(name string) string {
	if name == accessBindingIDToken {
		return p.subject.ID
	}
	return p.subject.Role
}

func (p *accessExprParser) value() (any, error) {
	if p.take("null") {
		return nil, nil
	}
	if p.take("true") {
		return true, nil
	}
	if p.take("false") {
		return false, nil
	}
	token, err := p.expect("value")
	if err != nil {
		return nil, err
	}
	var value any
	if err := jsonUnmarshalToken(token.text, &value); err != nil {
		return nil, accessExprError("invalid value")
	}
	return value, nil
}

func (p *accessExprParser) take(kind string) bool {
	if p.pos < len(p.tokens) && p.tokens[p.pos].kind == kind {
		p.pos++
		return true
	}
	return false
}

func (p *accessExprParser) expect(kind string) (filterToken, error) {
	if p.pos >= len(p.tokens) || p.tokens[p.pos].kind != kind {
		return filterToken{}, accessExprError("expected " + kind)
	}
	token := p.tokens[p.pos]
	p.pos++
	return token, nil
}

func isAccessBinding(name string) bool {
	return name == accessBindingIDToken || name == accessBindingRoleToken
}

// jsonUnmarshalToken 解析字面量 token；字符串按 JSON 解码以处理转义。
func jsonUnmarshalToken(text string, out *any) error {
	if strings.HasPrefix(text, `"`) {
		s, err := strconv.Unquote(text)
		if err != nil {
			return err
		}
		*out = s
		return nil
	}
	if f, err := strconv.ParseFloat(text, 64); err == nil {
		*out = f
		return nil
	}
	return strconv.ErrSyntax
}
