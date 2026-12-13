-- 微信聊天示例：用户、会话、成员、消息与朋友圈的最小可用表结构。
-- DuckLake 不支持主键/唯一索引，唯一性由业务写入逻辑（幂等键、先查后写）保证。
CREATE TABLE IF NOT EXISTS users (id VARCHAR, name VARCHAR, avatar_key VARCHAR, status VARCHAR, last_seen_at VARCHAR, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS conversations (id VARCHAR, kind VARCHAR, title VARCHAR, avatar_key VARCHAR, owner_id VARCHAR, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS conversation_members (conversation_id VARCHAR, user_id VARCHAR, last_read_message_id VARCHAR, muted BOOLEAN, joined_at VARCHAR);

CREATE TABLE IF NOT EXISTS messages (id VARCHAR, conversation_id VARCHAR, sender_id VARCHAR, kind VARCHAR, content VARCHAR, media_key VARCHAR, reply_to VARCHAR, created_at VARCHAR, revoked BOOLEAN);

CREATE TABLE IF NOT EXISTS friend_requests (id VARCHAR, from_user VARCHAR, to_user VARCHAR, status VARCHAR, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS moments (id VARCHAR, user_id VARCHAR, content VARCHAR, image_key VARCHAR, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS moment_likes (moment_id VARCHAR, user_id VARCHAR, created_at VARCHAR);
