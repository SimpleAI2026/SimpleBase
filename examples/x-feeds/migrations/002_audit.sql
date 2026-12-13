-- 审计轨迹：对象事件与 HTTP 触发器统一落这里，页面与 CLI 可核对。
CREATE TABLE IF NOT EXISTS audit_log (id VARCHAR, source VARCHAR, kind VARCHAR, target VARCHAR, action VARCHAR, detail VARCHAR, created_at VARCHAR);
