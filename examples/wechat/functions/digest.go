//go:build ignore

package main

import (
	"time"
)

// 会话摘要：按未读数与最近活跃时间给会话排序。
type Conversation struct {
	ID           string `json:"id"`
	Unread       int64  `json:"unread"`
	LastActiveAt string `json:"last_active_at"`
}

type RankInput struct {
	Items []Conversation `json:"items"`
	Limit int            `json:"limit"`
}

type Ranked struct {
	ID    string `json:"id"`
	Score int64  `json:"score"`
	Rank  int    `json:"rank"`
}

type RankResult struct {
	Items []Ranked `json:"items"`
}

// Rank 未读权重 10，活跃度按距当前小时数衰减；同分按 ID 保证稳定顺序，不 import sort。
func Rank(in RankInput) RankResult {
	now := time.Now().UTC()
	scored := make([]Ranked, 0, len(in.Items))
	for _, item := range in.Items {
		score := item.Unread * 10
		if t, err := time.Parse(time.RFC3339, item.LastActiveAt); err == nil {
			hours := int64(now.Sub(t).Hours())
			if hours < 0 {
				hours = 0
			}
			if hours < 72 {
				score += (72 - hours) / 6
			}
		}
		scored = append(scored, Ranked{ID: item.ID, Score: score})
	}
	// 选择排序：数量小（会话列表 < 200），避免引入 sort 包。
	for i := 0; i < len(scored); i++ {
		best := i
		for j := i + 1; j < len(scored); j++ {
			if scored[j].Score > scored[best].Score || (scored[j].Score == scored[best].Score && scored[j].ID < scored[best].ID) {
				best = j
			}
		}
		scored[i], scored[best] = scored[best], scored[i]
		scored[i].Rank = i + 1
	}
	limit := in.Limit
	if limit <= 0 || limit > len(scored) {
		limit = len(scored)
	}
	return RankResult{Items: scored[:limit]}
}

type TickInput struct {
	Day string `json:"day"`
}

type DayWindow struct {
	Day   string `json:"day"`
	Label string `json:"label"`
}

// Tick 返回会话活跃度统计窗口：默认统计 UTC 前一天。
func Tick(in TickInput) DayWindow {
	day := in.Day
	if day == "" {
		day = time.Now().UTC().Add(-24 * time.Hour).Format("2006-01-02")
	}
	return DayWindow{Day: day, Label: "统计 " + day + " 的会话活跃度"}
}
