// 文件说明：attach.go — gosandbox/box 中 Attach 的实现
//
// 用法
//
//	Attach(ctx context.Context, cfg Config, conn net.Conn) (*Session, error)  // 在调用方已建立的控制连接上开会话
//
// 调用架构
//
//	[上游] gosandbox/vm/applevm（虚拟机里的 agent 经 vsock 回连宿主）
//	         │
//	         ▼
//	[本文件] gosandbox/box/attach.go
//	         │ 依赖
//	         ▼
//	[同包] session.go（newSessionOn）

package box

import (
	"context"
	"errors"
	"net"
)

// Attach 在调用方已经建立好的控制连接上开会话：等 agent 的 Hello、起读写循环。
// 与 Start 不同，它不负责拉起 agent（bwrap / 虚拟机由调用方管理），因此 Close
// 只关连接，不会杀任何宿主进程；出网（pasta）也不在这里配置。
func Attach(ctx context.Context, cfg Config, conn net.Conn) (*Session, error) {
	if conn == nil {
		return nil, errors.New("box: attach needs a connection")
	}
	if cfg.Name == "" {
		return nil, errors.New("box: name is required")
	}
	if cfg.Workspace == "" {
		cfg.Workspace = "/workspace"
	}
	return newSessionOn(ctx, cfg, conn)
}
