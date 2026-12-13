-- 微信聊天示例种子：用户、会话、成员、消息、好友申请与朋友圈。
-- 全部 INSERT ... SELECT ... WHERE NOT EXISTS，重复执行不产生重复行。
INSERT INTO users SELECT 'u-me', '我', 'wechat/avatars/u-me.svg', 'online', '2026-11-08T08:00:00Z', '2026-10-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-me');
INSERT INTO users SELECT 'u-mom', '妈妈', 'wechat/avatars/u-mom.svg', 'online', '2026-11-08T07:30:00Z', '2026-10-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-mom');
INSERT INTO users SELECT 'u-zhang', '张伟', 'wechat/avatars/u-zhang.svg', 'online', '2026-11-08T07:50:00Z', '2026-10-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-zhang');
INSERT INTO users SELECT 'u-li', '李娜', 'wechat/avatars/u-li.svg', 'offline', '2026-11-07T22:00:00Z', '2026-10-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-li');
INSERT INTO users SELECT 'u-wang', '王强', 'wechat/avatars/u-wang.svg', 'offline', '2026-11-06T19:00:00Z', '2026-10-01T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM users WHERE id = 'u-wang');

INSERT INTO conversations SELECT 'c-peer-mom', 'peer', '', '', 'u-mom', '2026-10-02T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE id = 'c-peer-mom');
INSERT INTO conversations SELECT 'c-peer-zhang', 'peer', '', '', 'u-zhang', '2026-10-03T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE id = 'c-peer-zhang');
INSERT INTO conversations SELECT 'c-group-family', 'group', '相亲相爱一家人', 'wechat/avatars/c-family.svg', 'u-mom', '2026-10-04T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE id = 'c-group-family');
INSERT INTO conversations SELECT 'c-group-work', 'group', '项目协作群', 'wechat/avatars/c-work.svg', 'u-zhang', '2026-10-05T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE id = 'c-group-work');

INSERT INTO conversation_members SELECT 'c-peer-mom', 'u-me', '', FALSE, '2026-10-02T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-peer-mom' AND user_id = 'u-me');
INSERT INTO conversation_members SELECT 'c-peer-mom', 'u-mom', '', FALSE, '2026-10-02T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-peer-mom' AND user_id = 'u-mom');
INSERT INTO conversation_members SELECT 'c-peer-zhang', 'u-me', '', FALSE, '2026-10-03T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-peer-zhang' AND user_id = 'u-me');
INSERT INTO conversation_members SELECT 'c-peer-zhang', 'u-zhang', '', FALSE, '2026-10-03T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-peer-zhang' AND user_id = 'u-zhang');
INSERT INTO conversation_members SELECT 'c-group-family', 'u-me', '', TRUE, '2026-10-04T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-group-family' AND user_id = 'u-me');
INSERT INTO conversation_members SELECT 'c-group-family', 'u-mom', '', FALSE, '2026-10-04T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-group-family' AND user_id = 'u-mom');
INSERT INTO conversation_members SELECT 'c-group-family', 'u-li', '', FALSE, '2026-10-04T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-group-family' AND user_id = 'u-li');
INSERT INTO conversation_members SELECT 'c-group-work', 'u-me', '', FALSE, '2026-10-05T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-group-work' AND user_id = 'u-me');
INSERT INTO conversation_members SELECT 'c-group-work', 'u-zhang', '', FALSE, '2026-10-05T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-group-work' AND user_id = 'u-zhang');
INSERT INTO conversation_members SELECT 'c-group-work', 'u-wang', '', FALSE, '2026-10-05T00:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM conversation_members WHERE conversation_id = 'c-group-work' AND user_id = 'u-wang');

INSERT INTO messages SELECT 'm-0001', 'c-peer-mom', 'u-mom', 'text', '周末回家吃饭吗？', '', '', '2026-11-07T09:00:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0001');
INSERT INTO messages SELECT 'm-0002', 'c-peer-mom', 'u-me', 'text', '回的，周六中午到。', '', '', '2026-11-07T09:05:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0002');
INSERT INTO messages SELECT 'm-0003', 'c-peer-mom', 'u-mom', 'text', '给你炖了排骨。', '', 'm-0002', '2026-11-07T09:10:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0003');
INSERT INTO messages SELECT 'm-0004', 'c-peer-zhang', 'u-zhang', 'text', '设计稿看完了吗？', '', '', '2026-11-07T14:00:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0004');
INSERT INTO messages SELECT 'm-0005', 'c-peer-zhang', 'u-me', 'text', '看完了，晚上给反馈。', '', '', '2026-11-07T14:30:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0005');
INSERT INTO messages SELECT 'm-0006', 'c-group-family', 'u-mom', 'text', '周六都回来吃饭。', '', '', '2026-11-06T18:00:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0006');
INSERT INTO messages SELECT 'm-0007', 'c-group-family', 'u-li', 'text', '我带水果回去。', '', '', '2026-11-06T18:20:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0007');
INSERT INTO messages SELECT 'm-0008', 'c-group-work', 'u-zhang', 'text', '明早十点评审，别迟到。', '', '', '2026-11-07T16:00:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0008');
INSERT INTO messages SELECT 'm-0009', 'c-group-work', 'u-wang', 'text', '收到。', '', '', '2026-11-07T16:05:00Z', FALSE WHERE NOT EXISTS (SELECT 1 FROM messages WHERE id = 'm-0009');

INSERT INTO friend_requests SELECT 'fr-0001', 'u-wang', 'u-me', 'pending', '2026-11-07T15:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM friend_requests WHERE id = 'fr-0001');

INSERT INTO moments SELECT 'mo-0001', 'u-mom', '周末的排骨汤', 'wechat/avatars/u-mom.svg', '2026-11-05T11:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM moments WHERE id = 'mo-0001');
INSERT INTO moments SELECT 'mo-0002', 'u-li', '新买的跑鞋，十公里打卡', 'wechat/avatars/u-li.svg', '2026-11-06T06:30:00Z' WHERE NOT EXISTS (SELECT 1 FROM moments WHERE id = 'mo-0002');
INSERT INTO moment_likes SELECT 'mo-0001', 'u-me', '2026-11-05T12:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM moment_likes WHERE moment_id = 'mo-0001' AND user_id = 'u-me');
INSERT INTO moment_likes SELECT 'mo-0002', 'u-me', '2026-11-06T08:00:00Z' WHERE NOT EXISTS (SELECT 1 FROM moment_likes WHERE moment_id = 'mo-0002' AND user_id = 'u-me');
