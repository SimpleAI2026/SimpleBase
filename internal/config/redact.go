// 文件说明：redact.go — 配置脱敏视图：Config.Redacted 输出可安全落日志 / 控制台的 map
//
// 用法
//
//	Redacted（包内使用，由同包 handler / 路由装配调用）
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/api, bench/perfbench 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/config/redact.go
//	         │
//	         ▼
//	[下游] 同包配置类型与归一化方法
//	[同包] backup.go, config.go, defaults.go, env.go, http_boundary.go, yaml.go
//
// 主要符号
//
//	func (c Config) Redacted() map[string]any
//	redactedFields(v reflect.Value) map[string]any
//	redactedValue(v reflect.Value, nonempty bool) any
//	redactedStorage(c Config) map[string]any

package config

import (
	"reflect"
	"strings"
	"time"
)

var redactDurationType = reflect.TypeOf(time.Duration(0))

// Redacted 返回用于启动日志的安全视图。绝不包含密钥/DSN。
// 输出字段由配置类型上的 redact tag 声明：未标注的字段不输出，
// 标注 nonempty 的字符串只输出布尔值，Duration 统一转字符串。
func (c Config) Redacted() map[string]any {
	out := redactedFields(reflect.ValueOf(c))
	out["storage"] = redactedStorage(c)
	if sb, ok := out["sandbox"].(map[string]any); ok {
		sb["backend"] = c.Sandbox.EffectiveBackend()
	}
	return out
}

// redactedFields 遍历结构体字段，按 redact tag 生成脱敏 map。
// tag 形式：key、key,nonempty（字符串只输出非空布尔）、^prefix（子字段摊平到父 map）。
func redactedFields(v reflect.Value) map[string]any {
	out := map[string]any{}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		tag, ok := sf.Tag.Lookup("redact")
		if !ok || tag == "" {
			continue
		}
		opts := strings.Split(tag, ",")
		key := opts[0]
		val := redactedValue(v.Field(i), len(opts) > 1 && opts[1] == "nonempty")
		if strings.HasPrefix(key, "^") {
			prefix := strings.TrimPrefix(key, "^")
			sub, _ := val.(map[string]any)
			for k, sv := range sub {
				out[prefix+k] = sv
			}
			continue
		}
		out[key] = val
	}
	return out
}

// redactedValue 按值类型转换：Duration→字符串、结构体/map 递归、字符串按 nonempty 取布尔。
func redactedValue(v reflect.Value, nonempty bool) any {
	if v.Type() == redactDurationType {
		return v.Interface().(time.Duration).String()
	}
	switch v.Kind() {
	case reflect.Struct:
		return redactedFields(v)
	case reflect.Map:
		m := make(map[string]any, v.Len())
		if v.Type().Key().Kind() == reflect.String {
			iter := v.MapRange()
			for iter.Next() {
				elem := reflect.New(v.Type().Elem()).Elem()
				elem.Set(iter.Value())
				m[iter.Key().String()] = redactedValue(elem, false)
			}
		}
		return m
	case reflect.String:
		if nonempty {
			return v.String() != ""
		}
		return v.String()
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return redactedValue(v.Elem(), nonempty)
	default:
		if v.CanInterface() {
			return v.Interface()
		}
		return nil
	}
}

func redactedStorage(c Config) map[string]any {
	return map[string]any{
		"database":           c.effectiveStorage(c.Storage.Database),
		"files":              c.effectiveStorage(c.Storage.Files),
		"data_dir":           c.Storage.DataDir,
		"database_is_remote": c.IsDBRemote(),
		"files_is_remote":    c.IsFilesRemote(),
	}
}
