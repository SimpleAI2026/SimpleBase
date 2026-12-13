// 文件说明：schema.go — 由输入结构体生成 JSON Schema（工具参数描述）
//
// 用法
//
//	tool := newMCPTool("readonly_sql", "…", true, func(ctx context.Context, in readonlySQLInput) (string, error) { … })
//
// 调用架构
//
//	[上游] internal/agentbridge/tools.go, tools_sandbox.go, skilltool.go
//	         │ 经 newMCPTool 间接调用
//	         ▼
//	[本文件] internal/agentbridge/schema.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库（reflect / encoding/json）
//	[同包] mcptool.go
//
// 主要符号
//
//	func schemaFor(v any) json.RawMessage
//	func schemaOfType(t reflect.Type) map[string]any
//	func descriptionFromTag(tag string) string
//
// 约定：字段名取 json tag；带 omitempty 的字段不进 required；
// jsonschema:"description=…" 提供字段说明。类型映射只覆盖工具入参实际用到的
// string / 整数 / 浮点 / bool / 切片 / 嵌套结构体，未知类型退化为空 schema。

package agentbridge

import (
	"encoding/json"
	"reflect"
	"strings"
)

// emptyObjectSchema 是无参数工具的回退 schema。
var emptyObjectSchema = json.RawMessage(`{"type":"object","properties":{}}`)

// schemaFor 返回 v 所在结构体类型的 JSON Schema；非结构体一律退化为空对象。
func schemaFor(v any) json.RawMessage {
	t := reflect.TypeOf(v)
	if t == nil {
		return emptyObjectSchema
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return emptyObjectSchema
	}
	body, err := json.Marshal(schemaOfType(t))
	if err != nil {
		return emptyObjectSchema
	}
	return body
}

// schemaOfType 把一个类型翻译成 JSON Schema 片段。
func schemaOfType(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": schemaOfType(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object"}
	case reflect.Struct:
		props := map[string]any{}
		var required []string
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)
			if !field.IsExported() {
				continue
			}
			tag := field.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			if name == "" {
				name = field.Name
			}
			prop := schemaOfType(field.Type)
			if desc := descriptionFromTag(field.Tag.Get("jsonschema")); desc != "" {
				prop["description"] = desc
			}
			props[name] = prop
			if !strings.Contains(opts, "omitempty") {
				required = append(required, name)
			}
		}
		out := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			out["required"] = required
		}
		return out
	default:
		return map[string]any{}
	}
}

// descriptionFromTag 解析 jsonschema:"description=…" 形式的字段说明。
func descriptionFromTag(tag string) string {
	for _, part := range strings.Split(tag, ",") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(part), "description="); ok {
			return value
		}
	}
	return ""
}
