// 文件说明：ports.go — Agent 协作应用服务消费的窄端口（消费方定义；*systemdb.Store 隐式满足）
//
// 用法
//
//	type RunStore interface {…}         // run 行与消息
//	type ApprovalStore interface {…}    // 审批队列
//	type ThreadStore interface {…}      // 会话、工作区与协作行
//	type CollabStore interface {…}      // 轮次 / 任务 / 事件（群引擎仓储适配器的全部依赖）
//	type TagStore / AgentCatalog / GroupCronStore / Quota / Audit interface {…}
//	type SystemStore interface {…}      // 仅供电线使用的联合接口（NewServiceWithStore）
//	type Ports struct {…}               // NewService 的显式端口集合
//
// 调用架构
//
//	[上游] internal/app（装配时注入 *systemdb.Store / usage.Service / audit.Service）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/ports.go
//	         │ 依赖
//	         ▼
//	[下游] internal/systemdb（仅行类型与方法签名）, internal/audit
//	[同包] service.go
//
// 主要符号
//
//	type Ports struct {…}
//	type RunStore interface {…}
//	type ApprovalStore interface {…}
//	type ThreadStore interface {…}
//	... 另有 8 个顶层符号
//
// 约定（internal-ddd-hexagonal-implementation-plan §3.2，样板同 cronjob.Store / functionrun.Runner）：
// 接口在消费方定义，签名直接使用 systemdb 行类型，app 注入实现；不复制 DTO、不建万能仓储、
// 不把 *sql.DB / lease 泄露为契约。方法清单由 P0 的 grep 脚本核对（`store\.[A-Z]\w*\(` 于迁出文件）。
// 轮次 / 任务的状态迁移只经 gocloudagent/group 引擎 → 本包的 group_store.go，应用服务不另写状态机。

package agentrun

import (
	"context"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/audit"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
	"github.com/linkxzhou/SimpleBase/internal/usage"
)

// Ports 是 NewService 需要的全部外部依赖；存储端口通常由同一个 *systemdb.Store 满足。
type Ports struct {
	Runs      RunStore
	Approvals ApprovalStore
	Threads   ThreadStore
	Collab    CollabStore
	Tags      TagStore
	Agents    AgentCatalog
	Cron      GroupCronStore
	// Quota 为 nil 表示不检查配额；Audit 为 nil 表示不记审计。
	Quota Quota
	Audit Audit
	// Usage 为 nil 表示不记账；Traces 为 nil 表示不写合成 trace。
	Usage  UsageRecorder
	Traces TraceRecorder
}

// RunStore 是 run 行与会话消息的仓储。
type RunStore interface {
	CreateAgentRun(ctx context.Context, r systemdb.AgentRun) (systemdb.AgentRun, error)
	GetAgentRun(ctx context.Context, projectID, id string) (systemdb.AgentRun, error)
	UpdateAgentRunStatus(ctx context.Context, projectID, id, status, errMsg string, started, finished *time.Time) error
	UpdateAgentRunMetrics(ctx context.Context, projectID, id string, r systemdb.AgentRun) error
	ListAgentRuns(ctx context.Context, projectID, threadID string, limit int) ([]systemdb.AgentRun, error)
	// 全局运行流与集群统计（门户 / 运行监控 / 助手详情）。
	ListAgentRunsFiltered(ctx context.Context, projectID string, f systemdb.AgentRunFilter) ([]systemdb.AgentRun, error)
	CountAgentRunsFiltered(ctx context.Context, projectID string, f systemdb.AgentRunFilter) (int, error)
	AgentRunStatsFor(ctx context.Context, projectID, agentID string, since time.Time) (systemdb.AgentRunStats, error)
	AgentRunUsageByAgent(ctx context.Context, projectID string, since time.Time) ([]systemdb.AgentRunUsage, error)
	// 单助手概览（耗时直方图 / 来源占比 / 模型用量）与实时队列。
	AgentRunDurationBuckets(ctx context.Context, projectID, agentID string, since time.Time) ([]systemdb.AgentRunDurationBucket, error)
	AgentRunSourceCounts(ctx context.Context, projectID, agentID string, since time.Time) ([]systemdb.AgentRunSourceCount, error)
	AgentRunModelUsage(ctx context.Context, projectID, agentID string, since time.Time) ([]systemdb.AgentRunModelUsage, error)
	ListActiveAgentRuns(ctx context.Context, projectID string) ([]systemdb.AgentRun, error)
	// ListQueuedAgentRuns 列出全部项目里仍在排队的 run（启动收敛用）。
	ListQueuedAgentRuns(ctx context.Context) ([]systemdb.AgentRun, error)
	AppendAgentMessage(ctx context.Context, msg systemdb.AgentMessage) (systemdb.AgentMessage, error)
	ListAgentMessages(ctx context.Context, projectID, threadID string, limit int) ([]systemdb.AgentMessage, error)
	RecordAgentToolSpans(projectID, traceID, toolCardsJSON string) error
}

// ApprovalStore 是工具审批队列。
type ApprovalStore interface {
	CreateAgentApproval(ctx context.Context, a systemdb.AgentApproval) (systemdb.AgentApproval, error)
	GetPendingAgentApproval(ctx context.Context, projectID, runID, callID string) (systemdb.AgentApproval, error)
	ResolveAgentApproval(ctx context.Context, projectID, id, status, resolvedBy string) error
	CancelRunApprovals(ctx context.Context, projectID, runID string) error
}

// ThreadStore 是会话、工作区与协作行的仓储。
type ThreadStore interface {
	GetAgentThread(ctx context.Context, projectID, id string) (systemdb.AgentThread, error)
	CreateAgentThread(ctx context.Context, t systemdb.AgentThread) (systemdb.AgentThread, error)
	CreateAgentThreadWithWorkspace(ctx context.Context, t systemdb.AgentThread, ws systemdb.AgentThreadWorkspace) (systemdb.AgentThread, error)
	ArchiveAgentThread(ctx context.Context, projectID, id string) error
	GetAgentThreadWorkspace(ctx context.Context, projectID, threadID string) (systemdb.AgentThreadWorkspace, error)
	GetAgentThreadCollab(ctx context.Context, projectID, threadID string) (systemdb.AgentThreadCollab, error)
	CreateAgentThreadCollab(ctx context.Context, c systemdb.AgentThreadCollab) (systemdb.AgentThreadCollab, error)
}

// CollabStore 是群引擎仓储适配器（group_store.go）与会话轮次相关用例的全部依赖。
// HTTP 快照只读用到的方法（ListAgentTurns / LastAgentTurnSeq / ListHumanAgentTasks …）不在此列，入口自带读端口。
type CollabStore interface {
	CollabSchemaReady(ctx context.Context) error
	CreateAgentTurn(ctx context.Context, t systemdb.AgentTurn) (systemdb.AgentTurn, bool, error)
	GetAgentTurn(ctx context.Context, projectID, turnID string) (systemdb.AgentTurn, error)
	UpdateAgentTurnStatus(ctx context.Context, projectID, turnID, status, routeJSON, errCode string, expectedVersion int64) error
	// UpdateAgentTurnResult 只改 route_json（任务结果），不递增轮次版本。
	UpdateAgentTurnResult(ctx context.Context, projectID, turnID, routeJSON string) error
	ClearAgentTurnError(ctx context.Context, projectID, turnID string) error
	ClaimAgentTurn(ctx context.Context, projectID, threadID, turnID string) error
	ReleaseAgentTurn(ctx context.Context, projectID, threadID, turnID string) error
	ListRunningAgentTurns(ctx context.Context, cutoff time.Time) ([]systemdb.AgentTurn, error)
	LastAgentTurnSeq(ctx context.Context, projectID, turnID string) (int64, error)
	ListAgentTasks(ctx context.Context, projectID, turnID string) ([]systemdb.AgentTask, error)
	ReplaceAgentTasks(ctx context.Context, projectID, turnID string, tasks []systemdb.AgentTask) error
	GetAgentTask(ctx context.Context, projectID, taskID string) (systemdb.AgentTask, error)
	UpdateAgentTask(ctx context.Context, t systemdb.AgentTask, expectedVersion int64) (systemdb.AgentTask, error)
	AppendAgentTaskRun(ctx context.Context, r systemdb.AgentTaskRun) error
	AppendAgentMessageMeta(ctx context.Context, m systemdb.AgentMessageMeta) error
	AppendAgentTurnEventAtomic(ctx context.Context, ev systemdb.AgentTurnEvent) (systemdb.AgentTurnEvent, error)
	ListAgentTurnEvents(ctx context.Context, projectID, turnID string, after int64, limit int) ([]systemdb.AgentTurnEvent, error)
}

// TagStore 是工作台标签的读取（预置群的默认值回退在 tags.go）。
type TagStore interface {
	GetAgentTagRow(ctx context.Context, projectID, id string) (systemdb.AgentTag, error)
}

// AgentCatalog 是助手目录。
type AgentCatalog interface {
	GetCloudAgent(ctx context.Context, projectID, id string) (systemdb.CloudAgent, error)
	ListCloudAgents(ctx context.Context, projectID string) ([]systemdb.CloudAgent, error)
	SeedDefaultCloudAgentsWithCapabilities(ctx context.Context, projectID string, sandboxAvailable, skillsCLI bool) error
}

// GroupCronStore 是群定时任务的触发去重与绑定回写。
type GroupCronStore interface {
	ClaimCronFire(ctx context.Context, projectID, jobID, fireKey string) (bool, error)
	CompleteCronFire(ctx context.Context, projectID, jobID, fireKey, turnID, threadID string) error
	UpsertAgentGroupCron(ctx context.Context, c systemdb.AgentGroupCron) (systemdb.AgentGroupCron, error)
}

// —— 集群门户 / 全局运行流 / 单助手概览的只读 DTO 与查询辅助（用例实现见 fleet.go） ——

// RunQuery 是全局运行流的筛选条件；零值字段不参与过滤。
type RunQuery struct {
	ProjectID string
	AgentID   string
	Status    string
	Source    string
	Query     string
	Limit     int
	Offset    int
}

// RunPage 是一页运行记录与同条件总数。
type RunPage struct {
	Runs  []systemdb.AgentRun
	Total int
}

// AgentInsight 是集群门户里单个助手的窗口内画像。
type AgentInsight struct {
	AgentID          string
	Name             string
	Module           string
	IdentityMode     string
	Framework        string
	Runs             int
	Active           int
	PromptTokens     int64
	CompletionTokens int64
	CachedTokens     int64
	ReasoningTokens  int64
	AvgDurationMS    int64
}

// FleetInsights 是集群门户的窗口内汇总：4 个指标 + 按助手分布 + 实时队列。
type FleetInsights struct {
	Since       time.Time
	Stats       systemdb.AgentRunStats
	AgentCount  int
	Tokens      int64
	SuccessRate float64
	Agents      []AgentInsight
	Queue       []systemdb.AgentRun
}

// AgentOverview 是单助手详情页的概览数据。
type AgentOverview struct {
	Agent     systemdb.CloudAgent
	Stats     systemdb.AgentRunStats
	Usage     systemdb.AgentRunUsage
	Durations []systemdb.AgentRunDurationBucket
	Sources   []systemdb.AgentRunSourceCount
	Models    []systemdb.AgentRunModelUsage
}

// runFilter 把用例入参转成仓储筛选条件（去掉首尾空白，零值不参与过滤）。
func runFilter(q RunQuery) systemdb.AgentRunFilter {
	return systemdb.AgentRunFilter{
		AgentID: strings.TrimSpace(q.AgentID),
		Status:  strings.TrimSpace(q.Status),
		Source:  strings.TrimSpace(q.Source),
		Query:   strings.TrimSpace(q.Query),
		Limit:   q.Limit,
		Offset:  q.Offset,
	}
}

// usageIndex 按助手 ID 索引窗口内 token 汇总。
func usageIndex(rows []systemdb.AgentRunUsage) map[string]systemdb.AgentRunUsage {
	out := make(map[string]systemdb.AgentRunUsage, len(rows))
	for _, u := range rows {
		out[u.AgentID] = u
	}
	return out
}

// activeCountByAgent 统计实时队列里每个助手的活跃 run 数。
func activeCountByAgent(runs []systemdb.AgentRun) map[string]int {
	out := make(map[string]int, len(runs))
	for _, run := range runs {
		out[run.AgentID]++
	}
	return out
}

// usageFor 取指定助手的窗口内汇总（没有记录时返回零值）。
func usageFor(rows []systemdb.AgentRunUsage, agentID string) systemdb.AgentRunUsage {
	for _, u := range rows {
		if u.AgentID == agentID {
			return u
		}
	}
	return systemdb.AgentRunUsage{AgentID: agentID}
}

// UsageRecorder 是 run 收尾的 token 记账；*usage.Service 满足。
type UsageRecorder interface {
	RecordLLM(ctx context.Context, projectID, provider, model string, u usage.LLMUsage) error
}

// TraceRecorder 写 sys_llm_traces（direct 模式的合成行）；*systemdb.Store 满足。
type TraceRecorder interface {
	RecordLLMTrace(t systemdb.LLMTrace)
}

// Quota 是模型调用配额检查；*usage.Service 满足。
type Quota interface {
	CheckQuota(ctx context.Context, projectID, kind string) error
}

// Audit 是审计写入（只记元数据）；*audit.Service 满足。
type Audit interface {
	Record(ctx context.Context, e audit.Event) error
}

// SystemStore 是全部存储端口的联合，**只供电线**（NewServiceWithStore）把同一个仓储实现一次性填进 Ports；
// 业务代码不得持有本接口。
type SystemStore interface {
	RunStore
	ApprovalStore
	ThreadStore
	CollabStore
	TagStore
	AgentCatalog
	GroupCronStore
}

// FromStore 用同一个仓储实现填充全部存储端口（app 装配与测试共用）。
func FromStore(store SystemStore) Ports {
	return Ports{
		Runs: store, Approvals: store, Threads: store, Collab: store,
		Tags: store, Agents: store, Cron: store,
	}
}
