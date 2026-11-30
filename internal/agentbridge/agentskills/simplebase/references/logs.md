# logs
<!-- allow: log -->
<!-- readonly: log search,log stats -->

命令：`log search|stats`。检索或统计当前项目的结构化日志。

## search

```
simplebase log search --q "timeout" --level error --since 1h --limit 50
```

可选 flag：`--q`（关键词）、`--level`（`error`/`warn`/`info`/`debug`）、`--since`（时间下界，支持 `30m`、`1h` 等时长或 RFC3339 时间）、`--limit`（默认 100，上限 500，超限回落到 100）。返回 `{"events":[...]}`，每条含时间、级别、logger、消息、`request_id`。

- 先用较窄的 `--level` 与 `--limit` 查，再按 `request_id` 用 `--q` 追同一请求的日志。
- 日志里的密钥与令牌已脱敏；不要尝试还原，也不要向用户转述疑似凭据的内容。
- 没命中返回空 `events`，如实说明，不要编造日志。

## stats

```
simplebase log stats --group-by level --since 24h
```

可选 flag：`--group-by`（`level`/`hour`/`path`，默认 `level`）、`--since`、`--until`（均支持时长或 RFC3339 时间）。不传时间时由服务端使用默认窗口。返回 `{"items":[{"key":"error","count":3}]}`。

- 用户问“有多少错误”“按级别/小时/路径统计”时用 `log stats`，不要猜其他命令名。
- 统计结果只来自本次工具返回；空 `items` 表示窗口内没有匹配日志。

## 保留期

`log retention get|set` 不对助手开放，后端返回 `forbidden`。用户要查看或调整保留天数，请其在控制台「日志」页操作（设置需要 `project:admin`）。
