-- 京东示例增强：品牌墙。
-- 不给 products / daily_stats 追加列：迁移先于种子执行，追加列会让既有 INSERT ... SELECT 的列数不匹配。
-- 品牌与商品的关联放独立表，既有种子与已部署环境都不受影响。
CREATE TABLE IF NOT EXISTS brands (id VARCHAR, name VARCHAR, sort_order BIGINT);

CREATE TABLE IF NOT EXISTS product_brands (product_id VARCHAR, brand_id VARCHAR);
