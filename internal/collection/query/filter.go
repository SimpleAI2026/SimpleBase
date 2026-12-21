// 文件说明：filter.go — 集合 filter 语法（比较 / 逻辑 / 数组 / 空值）到 SQL 的编译
//
// 用法
//
//	CompileFilter(raw string, schema *collection.Collection, dialect godatabase.Dialect) (sql string, args []any, err error)
//	CompileFilterWith(raw, schema, dialect, resolve)   // resolve 接管字段解析（SQL 表出图的真实列）
//
// 调用架构
//
//	[上游] internal/api（集合查询 / 聚合 / 导入导出、SQL 表聚合）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/collection/query/filter.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase（方言）, internal/collection（字段与校验错误）
//	[同包] aggregate.go, env.go
//
// 主要符号
//
//	type filterToken struct {…}
//	type filterParser struct {…}
//	CompileFilter(raw string, schema *collection.Collection, dialect godatabase.Dialect) (string, []any, error)
//	CompileFilterWith(raw string, schema *collection.Collection, dialect godatabase.Dialect, resolve func(name string) (collection.Field, string, error)) (string, []any, error)
//	... 另有 11 个顶层符号
//
// 归属（internal-ddd-hexagonal-implementation-plan §5.1）：这是集合的领域规则，但依赖 SQL 方言，
// 所以放在 collection/query 子包而不是让 collection 引入方言之外的依赖。错误为 *collection.ValidationError
// （code=invalid_filter），文案与迁移前逐字一致。

package query

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/collection"
)

type filterToken struct {
	kind string
	text string
}

type tokenStream struct {
	tokens []filterToken
	pos    int
}

func (s *tokenStream) parseOr(termFn func() (string, error)) (string, error) {
	left, err := s.parseAnd(termFn)
	if err != nil {
		return "", err
	}
	for s.take("||") {
		right, err := s.parseAnd(termFn)
		if err != nil {
			return "", err
		}
		left = "(" + left + " OR " + right + ")"
	}
	return left, nil
}

func (s *tokenStream) parseAnd(termFn func() (string, error)) (string, error) {
	left, err := termFn()
	if err != nil {
		return "", err
	}
	for s.take("&&") {
		right, err := termFn()
		if err != nil {
			return "", err
		}
		left = "(" + left + " AND " + right + ")"
	}
	return left, nil
}

func (s *tokenStream) take(kind string) bool {
	if s.pos < len(s.tokens) && s.tokens[s.pos].kind == kind {
		s.pos++
		return true
	}
	return false
}

func (s *tokenStream) expect(kind string) (filterToken, error) {
	if s.pos >= len(s.tokens) || s.tokens[s.pos].kind != kind {
		return filterToken{}, invalidFilter(fmt.Sprintf("expected %s", kind))
	}
	token := s.tokens[s.pos]
	s.pos++
	return token, nil
}

func (s *tokenStream) parseValue(unmarshal func(string, *any) error) (any, error) {
	if s.take("null") {
		return nil, nil
	}
	if s.take("true") {
		return true, nil
	}
	if s.take("false") {
		return false, nil
	}
	token, err := s.expect("value")
	if err != nil {
		return nil, err
	}
	var value any
	if err := unmarshal(token.text, &value); err != nil {
		return nil, invalidFilter("invalid value")
	}
	return value, nil
}

func jsonExtractFieldSQL(dialect godatabase.Dialect, fieldName, fieldType string) string {
	path := "$." + fieldName
	switch fieldType {
	case "number":
		return dialect.JSONExtractNumber(path)
	case "bool":
		return dialect.JSONExtractBool(path)
	case "date":
		return dialect.CastTimestamp(dialect.JSONExtractText(path))
	default:
		return dialect.JSONExtractText(path)
	}
}

type filterParser struct {
	tokenStream
	schema  *collection.Collection
	dialect godatabase.Dialect
	args    []any
	// resolve 非空时接管字段解析（SQL 表的真实列）；为空走集合 schema + 内置列。
	resolve func(name string) (collection.Field, string, error)
}

func CompileFilter(raw string, schema *collection.Collection, dialect godatabase.Dialect) (string, []any, error) {
	return CompileFilterWith(raw, schema, dialect, nil)
}

// CompileFilterWith 与 CompileFilter 同一套语法与校验；resolve 非空时由它把字段名解析成 SQL 表达式。
func CompileFilterWith(raw string, schema *collection.Collection, dialect godatabase.Dialect, resolve func(name string) (collection.Field, string, error)) (string, []any, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil, nil
	}
	if len(raw) > 2048 || strings.ContainsRune(raw, 0) || strings.Contains(raw, ";") {
		return "", nil, invalidFilter("invalid filter")
	}
	tokens, err := lexFilter(raw)
	if err != nil {
		return "", nil, err
	}
	p := &filterParser{tokenStream: tokenStream{tokens: tokens}, schema: schema, dialect: dialect, resolve: resolve}
	sql, err := p.parseOr(p.parseTerm)
	if err != nil {
		return "", nil, err
	}
	if p.pos != len(p.tokens) {
		return "", nil, invalidFilter("unexpected token")
	}
	return sql, p.args, nil
}

func invalidFilter(message string) error {
	return &collection.ValidationError{Code: "invalid_filter", Message: message}
}

func lexFilter(raw string) ([]filterToken, error) {
	var out []filterToken
	for i := 0; i < len(raw); {
		r := rune(raw[i])
		if unicode.IsSpace(r) {
			i++
			continue
		}
		if strings.ContainsRune("(),[]", r) {
			out = append(out, filterToken{kind: string(r), text: string(r)})
			i++
			continue
		}
		if raw[i] == '"' {
			j := i + 1
			escaped := false
			for ; j < len(raw); j++ {
				if raw[j] == '"' && !escaped {
					break
				}
				if raw[j] == '\\' && !escaped {
					escaped = true
				} else {
					escaped = false
				}
			}
			if j >= len(raw) {
				return nil, invalidFilter("unterminated string")
			}
			out = append(out, filterToken{kind: "value", text: raw[i : j+1]})
			i = j + 1
			continue
		}
		if strings.ContainsRune("=!<>~", r) {
			j := i + 1
			if j < len(raw) && strings.ContainsRune("=~", rune(raw[j])) {
				j++
			}
			op := raw[i:j]
			switch op {
			case "=", "!=", ">", ">=", "<", "<=", "~", "!~":
			default:
				return nil, invalidFilter("invalid operator")
			}
			out = append(out, filterToken{kind: "op", text: op})
			i = j
			continue
		}
		j := i
		for j < len(raw) && !unicode.IsSpace(rune(raw[j])) && !strings.ContainsRune("(),[]=!<>~", rune(raw[j])) {
			j++
		}
		word := raw[i:j]
		if word == "" {
			return nil, invalidFilter("invalid token")
		}
		switch word {
		case "&&", "||", "in", "is", "not", "null", "true", "false":
			out = append(out, filterToken{kind: word, text: word})
		default:
			if _, err := strconv.ParseFloat(word, 64); err == nil {
				out = append(out, filterToken{kind: "value", text: word})
			} else if collection.FieldNamePattern.MatchString(word) {
				out = append(out, filterToken{kind: "field", text: word})
			} else {
				return nil, invalidFilter("invalid token")
			}
		}
		i = j
	}
	return out, nil
}

func (p *filterParser) parseTerm() (string, error) {
	if p.take("(") {
		expr, err := p.parseOr(p.parseTerm)
		if err != nil {
			return "", err
		}
		if !p.take(")") {
			return "", invalidFilter("missing closing parenthesis")
		}
		return "(" + expr + ")", nil
	}
	field, err := p.expect("field")
	if err != nil {
		return "", err
	}
	f, expr, err := p.field(field.text)
	if err != nil {
		return "", err
	}
	if p.take("is") {
		not := p.take("not")
		if !p.take("null") {
			return "", invalidFilter("expected null")
		}
		if not {
			return expr + " IS NOT NULL", nil
		}
		return expr + " IS NULL", nil
	}
	op, err := p.expect("op")
	if err != nil && p.take("in") {
		op = filterToken{kind: "op", text: "in"}
		err = nil
	}
	if err != nil {
		return "", err
	}
	if op.text == "in" {
		values, err := p.array()
		if err != nil || len(values) == 0 || len(values) > 32 {
			return "", invalidFilter("in requires 1..32 values")
		}
		args := make([]any, len(values))
		placeholders := make([]string, len(values))
		for i, value := range values {
			arg, err := filterArg(f, value)
			if err != nil {
				return "", err
			}
			args[i], placeholders[i] = arg, p.placeholder(f)
		}
		p.args = append(p.args, args...)
		return expr + " IN (" + strings.Join(placeholders, ",") + ")", nil
	}
	value, err := p.value()
	if err != nil {
		return "", err
	}
	if value == nil {
		if op.text == "=" {
			return expr + " IS NULL", nil
		}
		if op.text == "!=" {
			return expr + " IS NOT NULL", nil
		}
	}
	if (op.text == "~" || op.text == "!~") && (f.Type == "number" || f.Type == "bool" || f.Type == "date" || f.Type == "json") {
		return "", invalidFilter("contains requires text field")
	}
	if f.Type == "json" {
		return "", invalidFilter("json fields only support null checks")
	}
	arg, err := filterArg(f, value)
	if err != nil {
		return "", err
	}
	p.args = append(p.args, arg)
	if op.text == "~" || op.text == "!~" {
		s, ok := arg.(string)
		if !ok {
			return "", invalidFilter("contains requires string")
		}
		s = strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(s)
		p.args[len(p.args)-1] = "%" + s + "%"
		negate := ""
		if op.text == "!~" {
			negate = "NOT "
		}
		return expr + " " + negate + "LIKE ? ESCAPE '\\'", nil
	}
	return expr + " " + op.text + " " + p.placeholder(f), nil
}

// placeholder 返回参数占位符。date 字段的参数要与列侧表达式走同一种时间规整，
// 否则 SQLite 上会变成 'YYYY-MM-DD HH:MM:SS' 与 RFC3339 文本的逐字符比较。
func (p *filterParser) placeholder(f collection.Field) string {
	if f.Type == "date" {
		return p.dialect.TimestampParam()
	}
	return "?"
}

func (p *filterParser) field(name string) (collection.Field, string, error) {
	if p.resolve != nil {
		return p.resolve(name)
	}
	// 内置列：时间范围筛选与聚合下钻的前提。不依赖 schema 登记，所以放在 schema==nil 判断之前。
	switch name {
	case "id":
		return collection.Field{Name: name, Type: "text"}, "id", nil
	case "created_at":
		return collection.Field{Name: name, Type: "date"}, p.dialect.CastTimestamp("created_at"), nil
	case "updated_at":
		// 历史行 updated_at 可能为 NULL，与列表接口的 COALESCE(updated_at, created_at) 同口径。
		return collection.Field{Name: name, Type: "date"}, p.dialect.CastTimestamp("COALESCE(updated_at, created_at)"), nil
	}
	if p.schema == nil {
		return collection.Field{}, "", &collection.ValidationError{Code: "schema_not_registered", Field: name, Message: "schema required for filter"}
	}
	for _, f := range p.schema.Fields {
		if f.Name == name {
			if f.Type == "vector" {
				return collection.Field{}, "", &collection.ValidationError{Code: "invalid_filter", Field: name, Message: "vector fields only support similarity search"}
			}
			return f, jsonExtractFieldSQL(p.dialect, name, f.Type), nil
		}
	}
	return collection.Field{}, "", &collection.ValidationError{Code: "unknown_field", Field: name, Message: "field is not registered"}
}

func filterArg(f collection.Field, value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	switch f.Type {
	case "number":
		if _, ok := value.(float64); !ok {
			return nil, invalidFilter("number value required")
		}
	case "bool":
		if _, ok := value.(bool); !ok {
			return nil, invalidFilter("boolean value required")
		}
	case "date":
		s, ok := value.(string)
		if !ok {
			return nil, invalidFilter("date string required")
		}
		return s, nil
	default:
		if _, ok := value.(string); !ok {
			return nil, invalidFilter("string value required")
		}
	}
	return value, nil
}

func (p *filterParser) value() (any, error) {
	return p.parseValue(func(text string, out *any) error { return json.Unmarshal([]byte(text), out) })
}

func (p *filterParser) array() ([]any, error) {
	if !p.take("[") {
		return nil, invalidFilter("expected array")
	}
	var values []any
	if p.take("]") {
		return values, nil
	}
	for {
		value, err := p.value()
		if err != nil {
			return nil, err
		}
		values = append(values, value)
		if p.take("]") {
			return values, nil
		}
		if !p.take(",") {
			return nil, invalidFilter("expected comma")
		}
	}
}
