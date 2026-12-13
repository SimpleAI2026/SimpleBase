//go:build ignore

package main

import (
	"time"
)

// 时间线合并：关注的人的帖子优先，互动量加权，同分按 ID 保证稳定顺序。
type Post struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id"`
	Likes     int64  `json:"likes"`
	Replies   int64  `json:"replies"`
	CreatedAt string `json:"created_at"`
}

type MergeInput struct {
	Posts     []Post  `json:"posts"`
	Following []string `json:"following"`
	Limit     int     `json:"limit"`
}

type Merged struct {
	ID    string `json:"id"`
	Score int64  `json:"score"`
	Rank  int    `json:"rank"`
}

type MergeResult struct {
	Items []Merged `json:"items"`
}

// Merge 关注的作者 +30 分，互动每 10 个赞 +1（上限 20），24 小时内 +12；不 import sort。
func Merge(in MergeInput) MergeResult {
	following := map[string]bool{}
	for _, id := range in.Following {
		following[id] = true
	}
	now := time.Now().UTC()
	seen := map[string]bool{}
	items := make([]Merged, 0, len(in.Posts))
	for _, post := range in.Posts {
		if post.ID == "" || seen[post.ID] {
			continue
		}
		seen[post.ID] = true
		score := int64(0)
		if following[post.UserID] {
			score += 30
		}
		bonus := post.Likes / 10
		if bonus > 20 {
			bonus = 20
		}
		score += bonus
		score += post.Replies * 2
		if t, err := time.Parse(time.RFC3339, post.CreatedAt); err == nil && now.Sub(t) < 24*time.Hour {
			score += 12
		}
		items = append(items, Merged{ID: post.ID, Score: score})
	}
	// 选择排序：feed 页一次最多几十条，避免引入 sort 包。
	for i := 0; i < len(items); i++ {
		best := i
		for j := i + 1; j < len(items); j++ {
			if items[j].Score > items[best].Score || (items[j].Score == items[best].Score && items[j].ID < items[best].ID) {
				best = j
			}
		}
		items[i], items[best] = items[best], items[i]
		items[i].Rank = i + 1
	}
	limit := in.Limit
	if limit <= 0 || limit > len(items) {
		limit = len(items)
	}
	return MergeResult{Items: items[:limit]}
}

type TickInput struct {
	Day string `json:"day"`
}

type DayWindow struct {
	Day   string `json:"day"`
	Label string `json:"label"`
}

// Tick 返回热榜统计窗口：默认统计 UTC 前一天。
func Tick(in TickInput) DayWindow {
	day := in.Day
	if day == "" {
		day = time.Now().UTC().Add(-24 * time.Hour).Format("2006-01-02")
	}
	return DayWindow{Day: day, Label: "统计 " + day + " 的帖子互动并生成热榜"}
}
