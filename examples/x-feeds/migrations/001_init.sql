-- X 信息流示例：用户、帖子、互动、关注与话题的最小可用表结构。
-- DuckLake 不支持主键/唯一索引，唯一性由业务写入逻辑（幂等键、先查后写）保证。
CREATE TABLE IF NOT EXISTS users (id VARCHAR, handle VARCHAR, name VARCHAR, avatar_key VARCHAR, bio VARCHAR, followers_count BIGINT, following_count BIGINT, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS posts (id VARCHAR, user_id VARCHAR, text VARCHAR, media_keys VARCHAR, reply_to VARCHAR, repost_of VARCHAR, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS likes (post_id VARCHAR, user_id VARCHAR, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS follows (follower_id VARCHAR, followee_id VARCHAR, created_at VARCHAR);

CREATE TABLE IF NOT EXISTS hashtags (name VARCHAR, post_id VARCHAR);
