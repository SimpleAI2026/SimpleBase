// 文件说明：access_subject_eval.go — create 表达式的主体求值（add-row-rules-remote-databases-and-vectors）
//
// 用法
//
//	ok, err := query.EvaluateAccessSubjectExpression(`@request.auth.role = "admin"`, subject)
//
// 调用架构
//
//	[上游] internal/api/datahttp（创建文档的准入判定）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/collection/query/access_subject_eval.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库、internal/collection
//
// 主要符号
//
//	EvaluateAccessSubjectExpression
package query

import (
	"strings"

	"github.com/linkxzhou/SimpleBase/internal/collection"
)

// EvaluateAccessSubjectExpression 对只引用主体绑定与常量的表达式求值（create 准入用）。
// 表达式含文档字段时返回错误——create 没有文档可比。
func EvaluateAccessSubjectExpression(expr string, subject collection.AccessSubject) (bool, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return true, nil
	}
	if !subject.Present() {
		return false, accessExprError("auth subject is unavailable")
	}
	replaced := strings.ReplaceAll(trimmed, collection.AccessBindingID, accessBindingIDToken)
	replaced = strings.ReplaceAll(replaced, collection.AccessBindingRole, accessBindingRoleToken)
	tokens, err := lexFilter(replaced)
	if err != nil {
		return false, err
	}
	p := &subjectEvalParser{tokens: tokens, subject: subject}
	result, err := p.parseOr()
	if err != nil {
		return false, err
	}
	if p.pos != len(p.tokens) {
		return false, accessExprError("unexpected token")
	}
	return result, nil
}

type subjectEvalParser struct {
	tokens  []filterToken
	pos     int
	subject collection.AccessSubject
}

func (p *subjectEvalParser) parseOr() (bool, error) {
	left, err := p.parseAnd()
	if err != nil {
		return false, err
	}
	for p.take("||") {
		right, err := p.parseAnd()
		if err != nil {
			return false, err
		}
		left = left || right
	}
	return left, nil
}

func (p *subjectEvalParser) parseAnd() (bool, error) {
	left, err := p.parseTerm()
	if err != nil {
		return false, err
	}
	for p.take("&&") {
		right, err := p.parseTerm()
		if err != nil {
			return false, err
		}
		left = left && right
	}
	return left, nil
}

func (p *subjectEvalParser) parseTerm() (bool, error) {
	if p.take("(") {
		result, err := p.parseOr()
		if err != nil {
			return false, err
		}
		if !p.take(")") {
			return false, accessExprError("missing closing parenthesis")
		}
		return result, nil
	}
	leftToken, err := p.expect("field")
	if err != nil {
		return false, err
	}
	left, err := p.operand(leftToken.text)
	if err != nil {
		return false, err
	}
	op, err := p.expect("op")
	if err != nil {
		return false, err
	}
	rightToken, err := p.valueToken()
	if err != nil {
		return false, err
	}
	right, err := p.operandValue(rightToken)
	if err != nil {
		return false, err
	}
	return compareOperands(left, op.text, right)
}

func (p *subjectEvalParser) operand(name string) (any, error) {
	switch name {
	case accessBindingIDToken:
		return p.subject.ID, nil
	case accessBindingRoleToken:
		return p.subject.Role, nil
	}
	// create 表达式不允许引用文档字段。
	return nil, accessExprError("document fields are not allowed in create expression")
}

func (p *subjectEvalParser) valueToken() (filterToken, error) {
	if p.pos < len(p.tokens) && p.tokens[p.pos].kind == "field" && isAccessBinding(p.tokens[p.pos].text) {
		token := p.tokens[p.pos]
		p.pos++
		return token, nil
	}
	return p.expect("value")
}

func (p *subjectEvalParser) operandValue(token filterToken) (any, error) {
	if isAccessBinding(token.text) {
		return p.operand(token.text)
	}
	var value any
	if err := jsonUnmarshalToken(token.text, &value); err != nil {
		return nil, accessExprError("invalid value")
	}
	return value, nil
}

func compareOperands(left any, op string, right any) (bool, error) {
	l, lok := left.(string)
	r, rok := right.(string)
	if lok && rok {
		switch op {
		case "=":
			return l == r, nil
		case "!=":
			return l != r, nil
		}
	}
	lf, lokf := left.(float64)
	rf, rokf := right.(float64)
	if lokf && rokf {
		switch op {
		case "=":
			return lf == rf, nil
		case "!=":
			return lf != rf, nil
		case ">":
			return lf > rf, nil
		case ">=":
			return lf >= rf, nil
		case "<":
			return lf < rf, nil
		case "<=":
			return lf <= rf, nil
		}
	}
	return false, accessExprError("unsupported comparison")
}

func (p *subjectEvalParser) take(kind string) bool {
	if p.pos < len(p.tokens) && p.tokens[p.pos].kind == kind {
		p.pos++
		return true
	}
	return false
}

func (p *subjectEvalParser) expect(kind string) (filterToken, error) {
	if p.pos >= len(p.tokens) || p.tokens[p.pos].kind != kind {
		return filterToken{}, accessExprError("expected " + kind)
	}
	token := p.tokens[p.pos]
	p.pos++
	return token, nil
}
