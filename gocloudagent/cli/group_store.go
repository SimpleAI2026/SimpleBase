// 文件说明：group_store.go — group.Store 的本地文件实现（groups/<name>/state.json）
//
// 用法
//
//	store, err := openGroupStore(groupStatePath(env, name))
//	engine, err := group.NewEngine(planner, runner, store, members)
//
// 调用架构
//
//	[上游] gocloudagent/cli（group_cmd.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/group_store.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/group（Store 端口）、gocloudagent/plan
//	[同包] group_cmd.go, group_config.go
//
// 主要符号
//
//	type fileGroupStore struct{…}
//	func openGroupStore(path string) (*fileGroupStore, error)
//
// 单进程单写：所有方法在同一把锁下读改写；迁移以 from 为前置条件，
// 非法迁移返回 group.ErrIllegalTransition，不静默覆盖终态。

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// groupStoreMaxEvents 是单轮保留的事件上限（超出丢最旧）。
const groupStoreMaxEvents = 1000

// storedTurn 是一个轮次及其任务与事件。
type storedTurn struct {
	Turn      group.Turn    `json:"turn"`
	ErrorCode string        `json:"error_code,omitempty"`
	Tasks     []group.Task  `json:"tasks"`
	Events    []group.Event `json:"events"`
}

// groupState 是整份状态文件的内容。
type groupState struct {
	Turns  map[string]*storedTurn `json:"turns"`
	Claims map[string]string      `json:"claims"`
}

// fileGroupStore 是 group.Store 的本地文件实现。
type fileGroupStore struct {
	path string
	mu   sync.Mutex
	st   groupState
}

// 保证实现 group.Store 端口。
var _ group.Store = (*fileGroupStore)(nil)

// openGroupStore 打开状态文件；不存在时初始化空状态并落盘。
func openGroupStore(path string) (*fileGroupStore, error) {
	s := &fileGroupStore{path: path, st: groupState{Turns: map[string]*storedTurn{}, Claims: map[string]string{}}}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, s.saveLocked()
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.st); err != nil {
		return nil, err
	}
	if s.st.Turns == nil {
		s.st.Turns = map[string]*storedTurn{}
	}
	// 进程重启：内存里的执行循环已不存在，占用位随之失效。
	s.st.Claims = map[string]string{}
	return s, nil
}

// saveLocked 整份写回；调用方持有 s.mu。
func (s *fileGroupStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(&s.st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".state.*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// update 执行一次读改写并落盘。
func (s *fileGroupStore) update(write func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := write(); err != nil {
		return err
	}
	return s.saveLocked()
}

// turnLocked 取轮次；调用方持有 s.mu。
func (s *fileGroupStore) turnLocked(turnID string) *storedTurn { return s.st.Turns[turnID] }

// CreateTurn 建轮次并落首条事件；幂等键命中时返回已有轮次与 reused=true。
func (s *fileGroupStore) CreateTurn(_ context.Context, t group.Turn) (group.Turn, bool, error) {
	var reused bool
	err := s.update(func() error {
		if t.ID == "" {
			t.ID = newID()
		}
		if t.IdempotencyKey != "" {
			for _, st := range s.st.Turns {
				if st.Turn.ThreadID == t.ThreadID && st.Turn.IdempotencyKey == t.IdempotencyKey {
					t = st.Turn
					reused = true
					return nil
				}
			}
		}
		if _, dup := s.st.Turns[t.ID]; dup {
			t = s.st.Turns[t.ID].Turn
			reused = true
			return nil
		}
		if t.Status == "" {
			t.Status = group.TurnPlanning
		}
		if t.Version == 0 {
			t.Version = 1
		}
		now := time.Now().UTC()
		t.CreatedAt, t.UpdatedAt = now, now
		s.st.Turns[t.ID] = &storedTurn{Turn: t}
		return nil
	})
	return t, reused, err
}

// TransitionTurn 状态迁移；from 不匹配返回 group.ErrIllegalTransition。
func (s *fileGroupStore) TransitionTurn(_ context.Context, turnID, from, to, errorCode string) error {
	return s.update(func() error {
		st := s.turnLocked(turnID)
		if st == nil || st.Turn.Status != from {
			return group.ErrIllegalTransition
		}
		st.Turn.Status = to
		st.Turn.Version++
		st.Turn.UpdatedAt = time.Now().UTC()
		st.ErrorCode = errorCode
		return nil
	})
}

// SaveDecision 持久化决策。
func (s *fileGroupStore) SaveDecision(_ context.Context, turnID string, d plan.Decision, confirmState string) error {
	return s.update(func() error {
		st := s.turnLocked(turnID)
		if st == nil {
			return group.ErrIllegalTransition
		}
		st.Turn.Decision = d
		st.Turn.ConfirmState = confirmState
		st.Turn.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// SaveReplans 持久化已消耗的再规划次数。
func (s *fileGroupStore) SaveReplans(_ context.Context, turnID string, replans int) error {
	return s.update(func() error {
		st := s.turnLocked(turnID)
		if st == nil {
			return group.ErrIllegalTransition
		}
		st.Turn.Replans = replans
		return nil
	})
}

// LoadTurn 取轮次快照。
func (s *fileGroupStore) LoadTurn(_ context.Context, turnID string) (group.Turn, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.turnLocked(turnID)
	if st == nil {
		return group.Turn{}, false, nil
	}
	return st.Turn, true, nil
}

// CreateTasks 按决策全量重建该轮任务。
func (s *fileGroupStore) CreateTasks(_ context.Context, turnID string, tasks []group.Task) error {
	return s.update(func() error {
		st := s.turnLocked(turnID)
		if st == nil {
			return group.ErrIllegalTransition
		}
		out := make([]group.Task, 0, len(tasks))
		for _, t := range tasks {
			if t.TurnID == "" {
				t.TurnID = turnID
			}
			out = append(out, t)
		}
		st.Tasks = out
		return nil
	})
}

// mutateTask 定位并修改一个任务。
func (s *fileGroupStore) mutateTask(taskID string, mutate func(*group.Task) error) error {
	return s.update(func() error {
		for _, st := range s.st.Turns {
			for i := range st.Tasks {
				if st.Tasks[i].ID == taskID {
					return mutate(&st.Tasks[i])
				}
			}
		}
		return group.ErrIllegalTransition
	})
}

// TransitionTask 任务迁移；from 不匹配返回 group.ErrIllegalTransition。
func (s *fileGroupStore) TransitionTask(_ context.Context, taskID, from, to, result, errorCode string) error {
	return s.mutateTask(taskID, func(task *group.Task) error {
		if task.Status != from {
			return group.ErrIllegalTransition
		}
		task.Status = to
		task.Version++
		task.ErrorCode = errorCode
		if result != "" {
			task.Result = result
		}
		return nil
	})
}

// SetTaskRunID 记录子 run 关联。
func (s *fileGroupStore) SetTaskRunID(_ context.Context, taskID, runID string) error {
	return s.mutateTask(taskID, func(task *group.Task) error {
		task.RunID = runID
		return nil
	})
}

// LoadTasks 按轮次取全部任务。
func (s *fileGroupStore) LoadTasks(_ context.Context, turnID string) ([]group.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.turnLocked(turnID)
	if st == nil {
		return nil, nil
	}
	return append([]group.Task(nil), st.Tasks...), nil
}

// AppendEvent 落一条结构帧并原子分配单调 seq。
func (s *fileGroupStore) AppendEvent(_ context.Context, turnID string, e group.Event) (group.Event, error) {
	err := s.update(func() error {
		st := s.turnLocked(turnID)
		if st == nil {
			return group.ErrIllegalTransition
		}
		e.TurnID = turnID
		e.Seq = len(st.Events) + 1
		st.Events = append(st.Events, e)
		if len(st.Events) > groupStoreMaxEvents {
			st.Events = append([]group.Event(nil), st.Events[len(st.Events)-groupStoreMaxEvents:]...)
			for i := range st.Events {
				st.Events[i].Seq = i + 1
			}
			e = st.Events[len(st.Events)-1]
		}
		return nil
	})
	return e, err
}

// ListEvents 返回 after 之后的事件。
func (s *fileGroupStore) ListEvents(_ context.Context, turnID string, after int) ([]group.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.turnLocked(turnID)
	if st == nil {
		return nil, nil
	}
	out := make([]group.Event, 0, len(st.Events))
	for _, e := range st.Events {
		if e.Seq > after {
			out = append(out, e)
		}
	}
	return out, nil
}

// Claim 占用会话（同一 thread 同时只允许一个活动轮次）。
func (s *fileGroupStore) Claim(_ context.Context, threadID, turnID string) error {
	return s.update(func() error {
		if other, busy := s.st.Claims[threadID]; busy && other != turnID {
			return group.ErrTurnBusy
		}
		s.st.Claims[threadID] = turnID
		return nil
	})
}

// Release 释放会话占用。
func (s *fileGroupStore) Release(_ context.Context, threadID, turnID string) error {
	return s.update(func() error {
		if s.st.Claims[threadID] == turnID {
			delete(s.st.Claims, threadID)
		}
		return nil
	})
}

// listTurns 按条件列出轮次（时间升序）。
func (s *fileGroupStore) listTurns(include func(string) bool) ([]group.Turn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []group.Turn
	for _, st := range s.st.Turns {
		if include(st.Turn.Status) {
			out = append(out, st.Turn)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// ListUnfinishedTurns 返回非终态轮次（Converge 用）。
func (s *fileGroupStore) ListUnfinishedTurns(_ context.Context) ([]group.Turn, error) {
	return s.listTurns(func(status string) bool { return !group.TerminalTurn(status) })
}
