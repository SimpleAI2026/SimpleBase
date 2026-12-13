//go:build ignore

package main

// 商品筛选参数校验与解析：价格区间与最低评分。
type FilterInput struct {
	MinPrice string `json:"min_price"`
	MaxPrice string `json:"max_price"`
	Rating   string `json:"rating"`
}

type FilterResult struct {
	MinMinor int64   `json:"min_minor"`
	MaxMinor int64   `json:"max_minor"`
	MinRating float64 `json:"min_rating"`
	Error    string  `json:"error,omitempty"`
}

// Parse 把查询参数解析为查询条件；空串视为不限制，非法值返回 error。
func Parse(in FilterInput) FilterResult {
	var r FilterResult
	if in.MinPrice != "" {
		v, ok := parseMinor(in.MinPrice)
		if !ok {
			r.Error = "min_price 必须是非负数字（单位元）"
			return r
		}
		r.MinMinor = v
	}
	if in.MaxPrice != "" {
		v, ok := parseMinor(in.MaxPrice)
		if !ok {
			r.Error = "max_price 必须是非负数字（单位元）"
			return r
		}
		r.MaxMinor = v
	}
	if r.MaxMinor > 0 && r.MinMinor > r.MaxMinor {
		r.Error = "min_price 不能大于 max_price"
		return r
	}
	if in.Rating != "" {
		switch in.Rating {
		case "4":
			r.MinRating = 4
		case "4.5", "4.50":
			r.MinRating = 4.5
		case "4.8", "4.80":
			r.MinRating = 4.8
		default:
			r.Error = "rating 只支持 4 / 4.5 / 4.8"
			return r
		}
	}
	return r
}

// parseMinor 把「元」解析为「分」的整数；只接受最多两位小数的非负数。
func parseMinor(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	intPart := int64(0)
	frac := int64(0)
	fracDigits := 0
	seenDot := false
	for _, ch := range s {
		if ch == '.' {
			if seenDot {
				return 0, false
			}
			seenDot = true
			continue
		}
		if ch < '0' || ch > '9' {
			return 0, false
		}
		digit := int64(ch - '0')
		if seenDot {
			if fracDigits >= 2 {
				// 超过两位小数直接视为非法，避免隐式四舍五入。
				return 0, false
			}
			frac = frac*10 + digit
			fracDigits++
			continue
		}
		intPart = intPart*10 + digit
	}
	for ; fracDigits < 2; fracDigits++ {
		frac *= 10
	}
	return intPart*100 + frac, true
}
