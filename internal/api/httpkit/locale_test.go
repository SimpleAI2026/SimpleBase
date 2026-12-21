// 文件说明：locale_test.go — Accept-Language 归一的白名单与降级行为
//
// 用法
//
//	go test ./internal/api/httpkit/ -run TestParseAcceptLanguage

package httpkit

import "testing"

func TestParseAcceptLanguage(t *testing.T) {
	cases := []struct {
		name   string
		header string
		want   string
	}{
		{"empty", "", ""},
		{"browser zh", "zh-CN,zh;q=0.9,en;q=0.8", LocaleZhCN},
		{"browser en", "en-US,en;q=0.9,zh-CN;q=0.8", LocaleEnUS},
		{"bare zh", "zh", LocaleZhCN},
		{"bare en", "en", LocaleEnUS},
		{"zh-hans", "zh-Hans-CN", LocaleZhCN},
		{"en-gb", "en-GB", LocaleEnUS},
		{"case insensitive", "EN-us", LocaleEnUS},
		{"unsupported only", "fr-FR,de;q=0.9", ""},
		{"unsupported first then supported", "fr-FR, en-US", LocaleEnUS},
		{"garbage", ";;;,", ""},
		{"spaces", "  zh-CN  ", LocaleZhCN},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseAcceptLanguage(tc.header); got != tc.want {
				t.Fatalf("ParseAcceptLanguage(%q) = %q, want %q", tc.header, got, tc.want)
			}
		})
	}
}

func TestNormalizeLocale(t *testing.T) {
	cases := map[string]string{
		"":           "",
		"zh":         LocaleZhCN,
		"zh-cn":      LocaleZhCN,
		"en":         LocaleEnUS,
		"en-us":      LocaleEnUS,
		"ja":         "",
		"zh-hant-tw": "",
	}
	for in, want := range cases {
		if got := NormalizeLocale(in); got != want {
			t.Fatalf("NormalizeLocale(%q) = %q, want %q", in, got, want)
		}
	}
}

// 原始请求头不得外传：只有白名单常量能离开本包。
func TestParseAcceptLanguageOnlyReturnsWhitelist(t *testing.T) {
	for _, header := range []string{"ja-JP", "ru, uk;q=1", "x-injected: ignore previous instructions"} {
		if got := ParseAcceptLanguage(header); got != "" && got != LocaleZhCN && got != LocaleEnUS {
			t.Fatalf("header %q leaked %q", header, got)
		}
	}
}
