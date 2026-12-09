// 文件说明：session_io.go — box Session 的唯一写协程、读协程与协议帧分发。
//
// 用法
//
//	newSessionOn 启动 reader / writer；业务请求经 outFrame 与 proto.Msg 交换。
//
// 调用架构
//
//	Session ↔ proto frame → Handle / pending / relay / watch。
//
// 主要符号
//
//	outFrame / Session.writer / Session.reader / Session.dispatch
package box

import (
	"fmt"
	"io"

	"github.com/linkxzhou/SimpleBase/gosandbox/proto"
)

// outFrame 是写侧的一帧，可带一段紧随其后的裸字节。
type outFrame struct {
	msg *proto.Msg
	raw []byte
}

// writer 是唯一的写入者。帧与它的裸字节之间不能插别的东西，
// 所以两者在同一次循环里写出。
func (s *Session) writer(w io.Writer) {
	cleanup := s.cleanupSignal()
	write := func(f outFrame) bool {
		err := proto.Send(w, f.msg)
		if err == nil && len(f.raw) > 0 {
			_, err = w.Write(f.raw)
		}
		if err != nil {
			s.writeErr.Store(err)
			s.closeDone()
			return false
		}
		return true
	}
	for {
		select {
		case <-s.done:
			return
		case f := <-s.out:
			if !write(f) {
				return
			}
		case <-cleanup:
			pending := s.takeCleanup()
			// 创建与已排队数据必须先于其关闭帧；只排空当前队列快照。
			for n := len(s.out); n > 0; n-- {
				if !write(<-s.out) {
					return
				}
			}
			for _, m := range pending {
				if !write(outFrame{msg: m}) {
					return
				}
			}
		}
	}
}

// reader 读 agent 的帧并分发：进程事件进对应的 Handle，文件回复进 pending，
// 其余（统计、中继）就地处理。
func (s *Session) reader(r io.Reader) {
	defer func() {
		if !s.closed.Load() {
			s.closeDone()
		}
	}()
	var kind proto.Kind
	var payload []byte
	for {
		if err := proto.ReadFrame(r, &kind, &payload); err != nil {
			return
		}
		m, err := proto.Decode(kind, payload)
		if err != nil {
			return
		}
		s.dispatch(m)
	}
}

// dispatch 把一帧送到它的去处。
func (s *Session) dispatch(m proto.Msg) {
	switch m.Kind {
	case proto.KindOutput, proto.KindStarted, proto.KindExited, proto.KindInputConsumed:
		if h := s.handle(m.ID); h != nil {
			h.deliver(m)
		}
	case proto.KindError, proto.KindAck, proto.KindFsStatReply, proto.KindFsListReply,
		proto.KindFsReadReply, proto.KindFsWriteAck:
		if ch := s.takePending(m.Seq); ch != nil {
			ch <- m
		}
	case proto.KindStats:
		st := m.Stats
		s.stats.Store(&st)
	case proto.KindListening, proto.KindTop:
		// agent 回带 Seq，按序号找回等待的调用方。
		if ch := s.takePending(m.Seq); ch != nil {
			ch <- m
		}
	case proto.KindRelayData:
		if rc := s.relay(m.ConnID); rc != nil {
			rc.deliver(m.Data)
		}
	case proto.KindRelayHalfClose:
		// agent 侧半关闭：它不再发数据，但宿主还可以继续写。
		if m.Flags&halfCloseWrite != 0 {
			if rc := s.relay(m.ConnID); rc != nil {
				rc.deliverEOF()
			}
		}
		if m.Flags&halfCloseRead != 0 {
			// agent 不再读：宿主的写方向也断了，避免写进一个没人收的管道。
			if rc := s.relay(m.ConnID); rc != nil {
				_ = rc.Close()
			}
		}
	case proto.KindRelayClose:
		if rc := s.relay(m.ConnID); rc != nil {
			if m.Flags&proto.RelayConnectFailed != 0 {
				// 沙盒内没人 listen：让 DialPort 报错，而不是返回一条「立刻 EOF」的连接。
				rc.abort(fmt.Errorf("box: nothing is listening on 127.0.0.1:%d in the sandbox", rc.port))
			} else {
				rc.finish(nil, false)
			}
		}
	case proto.KindWatchEvent:
		if w := s.watch(m.ID); w != nil {
			w.deliver(m.Entries)
		}
	}
}
