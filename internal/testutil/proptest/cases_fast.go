//go:build !proptest_deep

// 文件说明：cases_fast.go — 默认属性测试规模
// 用法：默认 go test 每模型 200 例；深套件使用 -tags=proptest_deep。
package proptest

const DefaultCases = 200
