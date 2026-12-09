// 文件说明：fieldtypes_test.go — internal/collection 的单元测试（TestValidateDocument、TestMergePatch 等）
//
// 用法
//
//	go test ./internal/collection -run 'TestValidateDocument|TestMergePatch|TestValidationError'
//
// 调用架构
//
//	[上游] internal/api, internal/app, internal/collection/query
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/collection/fieldtypes_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] events.go, fieldtypes.go, model.go, pick.go, pick_test.go 等 7 个
//
// 主要符号
//
//	TestValidateDocument(t *testing.T)
//	TestMergePatch(t *testing.T)
//	TestValidationError(t *testing.T)

package collection

import (
	"errors"
	"math"
	"testing"
)

func TestValidateDocument(t *testing.T) {
	max := 5.0
	schema := &Collection{Fields: []Field{
		{Name: "title", Type: "text", Required: true, Options: FieldOptions{Max: &max}},
		{Name: "state", Type: "select", Options: FieldOptions{Values: []string{"open", "closed"}}},
	}}
	if _, err := ValidateDocument(schema, map[string]any{"title": "too long", "state": "bad"}, true); err == nil || err.Code != "field_too_long" {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := ValidateDocument(schema, map[string]any{"title": "ok", "extra": 1}, true); err == nil || err.Code != "unknown_field" {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, err := ValidateDocument(schema, map[string]any{"title": "ok", "state": "open"}, true); err != nil || got["title"] != "ok" {
		t.Fatalf("valid document rejected: %v", err)
	}
}

func TestMergePatch(t *testing.T) {
	got := MergePatch(map[string]any{"a": 1.0, "nested": map[string]any{"x": 1.0}}, map[string]any{"a": nil, "nested": map[string]any{"y": 2.0}})
	if _, ok := got["a"]; ok || got["nested"].(map[string]any)["x"] != 1.0 {
		t.Fatalf("unexpected patch: %#v", got)
	}
}

func TestValidationError(t *testing.T) {
	var target *ValidationError
	if !errors.As(&ValidationError{Code: "x"}, &target) {
		t.Fatal("error type mismatch")
	}
}

func TestVectorFieldValidation(t *testing.T) {
	field := Field{Name: "embedding", Type: "vector", Options: FieldOptions{Dimensions: 3}}
	if err := ValidateSchema(Collection{Name: "notes", Fields: []Field{field}}); err != nil {
		t.Fatal(err)
	}
	for _, dimensions := range []int{0, -1, MaxVectorDimensions + 1} {
		invalid := field
		invalid.Options.Dimensions = dimensions
		if err := ValidateSchema(Collection{Name: "notes", Fields: []Field{invalid}}); err == nil {
			t.Fatalf("dimensions=%d must be rejected", dimensions)
		}
	}
	if _, validation := ValidateDocument(&Collection{Name: "notes", Fields: []Field{field}}, map[string]any{
		"embedding": []any{0.1, 0.2, 0.3},
	}, true); validation != nil {
		t.Fatalf("valid vector rejected: %v", validation)
	}
	for _, test := range []struct {
		value any
		code  string
	}{
		{value: []any{0.1, 0.2}, code: "vector_dimension_mismatch"},
		{value: []any{0.1, "bad", 0.3}, code: "field_type_mismatch"},
		{value: []any{0.1, math.NaN(), 0.3}, code: "field_type_mismatch"},
		{value: []any{0.1, math.Inf(1), 0.3}, code: "field_type_mismatch"},
		{value: "0.1,0.2,0.3", code: "field_type_mismatch"},
	} {
		if validation := ValidateField(field, test.value); validation == nil || validation.Code != test.code {
			t.Fatalf("value=%v: want %s, got %v", test.value, test.code, validation)
		}
	}
}
