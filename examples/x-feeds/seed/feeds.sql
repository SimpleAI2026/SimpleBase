-- X 信息流示例种子：用户、帖子、点赞、关注与话题。
-- 全部 INSERT ... SELECT ... WHERE NOT EXISTS，重复执行不产生重复行。
INSERT INTO users SELECT 'u-me', 'me', '我', 'x-feeds/avatars/u-me.svg', '在 SimpleBase 上造东西', 128, 96, '2026-09-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-me');
INSERT INTO users SELECT 'u-zhang', 'zhang_dev', '张伟', 'x-feeds/avatars/u-zhang.svg', '全栈工程师，写 Go 和 Vue', 2400, 310, '2026-08-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-zhang');
INSERT INTO users SELECT 'u-li', 'lina_runs', '李娜', 'x-feeds/avatars/u-li.svg', '跑者 · 摄影爱好者', 9800, 420, '2026-07-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-li');
INSERT INTO users SELECT 'u-wang', 'wang_ops', '王强', 'x-feeds/avatars/u-wang.svg', 'SRE，关注稳定性与可观测性', 660, 210, '2026-06-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-wang');

INSERT INTO posts SELECT 'p-0001', 'u-zhang', '用 DuckLake 做了个订单分析，单表十亿行聚合秒出。', '', '', '', '2026-11-07T10:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM posts WHERE id = 'p-0001');
INSERT INTO posts SELECT 'p-0002', 'u-li', '晨跑十公里打卡，配速 5:20。', '', '', '', '2026-11-07T06:30:00Z' WHERE NOT EXISTS (SELECT 1 FROM posts WHERE id = 'p-0002');
INSERT INTO posts SELECT 'p-0003', 'u-wang', '把定时任务全迁到一个 DuckLake 库后，运维脚本少了 300 行。', '', '', '', '2026-11-06T21:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM posts WHERE id = 'p-0003');
INSERT INTO posts SELECT 'p-0004', 'u-me', '开始把 side project 迁到 SimpleBase，KV 和 SQL 终于在一个库里了。', '', '', '', '2026-11-05T09:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM posts WHERE id = 'p-0004');
INSERT INTO posts SELECT 'p-0005', 'u-zhang', '分享一个云函数小技巧：算价逻辑放函数里，BFF 只负责取数。', '', 'p-0004', '', '2026-11-05T12:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM posts WHERE id = 'p-0005');
INSERT INTO posts SELECT 'p-0006', 'u-li', '新鞋开箱，明天试个长距离。', '', '', '', '2026-11-04T11:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM posts WHERE id = 'p-0006');

INSERT INTO likes SELECT 'p-0001', 'u-me', '2026-11-07T10:30:00Z' WHERE NOT EXISTS (SELECT 1 FROM likes WHERE post_id = 'p-0001' AND user_id = 'u-me');
INSERT INTO likes SELECT 'p-0002', 'u-me', '2026-11-07T07:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM likes WHERE post_id = 'p-0002' AND user_id = 'u-me');
INSERT INTO likes SELECT 'p-0004', 'u-zhang', '2026-11-05T09:30:00Z' WHERE NOT EXISTS (SELECT 1 FROM likes WHERE post_id = 'p-0004' AND user_id = 'u-zhang');
INSERT INTO likes SELECT 'p-0005', 'u-li', '2026-11-05T13:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM likes WHERE post_id = 'p-0005' AND user_id = 'u-li');

INSERT INTO follows SELECT 'u-me', 'u-zhang', '2026-09-02T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM follows WHERE follower_id = 'u-me' AND followee_id = 'u-zhang');
INSERT INTO follows SELECT 'u-me', 'u-li', '2026-09-03T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM follows WHERE follower_id = 'u-me' AND followee_id = 'u-li');
INSERT INTO follows SELECT 'u-me', 'u-wang', '2026-09-04T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM follows WHERE follower_id = 'u-me' AND followee_id = 'u-wang');

INSERT INTO hashtags SELECT 'AI', 'p-0001' WHERE NOT EXISTS (SELECT 1 FROM hashtags WHERE name = 'AI' AND post_id = 'p-0001');
INSERT INTO hashtags SELECT '开源', 'p-0003' WHERE NOT EXISTS (SELECT 1 FROM hashtags WHERE name = '开源' AND post_id = 'p-0003');
INSERT INTO hashtags SELECT '独立开发', 'p-0004' WHERE NOT EXISTS (SELECT 1 FROM hashtags WHERE name = '独立开发' AND post_id = 'p-0004');
INSERT INTO hashtags SELECT '独立开发', 'p-0005' WHERE NOT EXISTS (SELECT 1 FROM hashtags WHERE name = '独立开发' AND post_id = 'p-0005');
