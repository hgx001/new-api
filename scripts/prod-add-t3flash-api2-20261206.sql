-- 2026-12-06 新机（api2.heibaidao.cn）补上架 T3-seedance-2.5-flash
-- 用户当日批准：「补上架（models + ch34 abilities）」
--
-- 背景：老机 ch33（MegaAI）挂着 T3-seedance-2.5-flash + T5-seedance-2.5；
-- 新机 ch34（MegaAI）只有母本 T3-seedance-2.5 / T1 / T5，flash 既没登记 models，
-- 也没 abilities，更没有按次价 —— T3/T5 改派开关在新机对 flash 请求是死路
--（条件不满足时会留在原链路，而原链路无渠道 → 客户 503）。
--
-- 口径与老机一致：
--   * models 行照老机 id=118 那一行抄（描述/标签/端点/vendor 6 字节跳动/status 1，
--     id 由 models_id_seq 生成，不抄 118——新机 118 已被 T1-seedance-2.5-720 占用）
--   * abilities 照新机 T5 那行（default / ch34 / enabled / priority 0 / weight 0 / tag null）
--   * 按次价 0.6575342465753424 与老机 ModelPrice 完全同值（¥4.80/次），
--     走 admin 接口改 options（DB 直改不会刷内存缓存，见执行记录）
--
-- 回滚：
--   DELETE FROM abilities WHERE model='T3-seedance-2.5-flash' AND channel_id=34;
--   DELETE FROM models WHERE model_name='T3-seedance-2.5-flash';
--   UPDATE channels SET models = 'seedance-2.0-fast-m5,seedance-2.0-m5,T3-seedance-2.5,T1-seedance-2.5-720,T5-seedance-2.5' WHERE id=34;
--   -- options.ModelPrice 去掉 "T3-seedance-2.5-flash" 那条（走 admin 接口）
BEGIN;

-- 备份（只备即将被改的表；models/abilities 全量快照，channels 只备 ch34 的 models 字段）
CREATE TABLE IF NOT EXISTS bak_20261206_t3flash_models    AS SELECT * FROM models;
CREATE TABLE IF NOT EXISTS bak_20261206_t3flash_abilities AS SELECT * FROM abilities;
CREATE TABLE IF NOT EXISTS bak_20261206_t3flash_channels  AS SELECT id, models FROM channels WHERE id = 34;

-- 1) 渠道公开模型清单
UPDATE channels
   SET models = models || ',T3-seedance-2.5-flash'
 WHERE id = 34
   AND models NOT LIKE '%T3-seedance-2.5-flash%';

-- 2) 模型目录行（照老机 id=118 抄，id/created_time/updated_time 用本机值）
INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status,
                    sync_official, created_time, updated_time, name_rule, sort_weight)
SELECT r.model_name, r.description, r.icon, r.tags, r.vendor_id, r.endpoints, r.status,
       r.sync_official,
       EXTRACT(EPOCH FROM now())::bigint, EXTRACT(EPOCH FROM now())::bigint,
       r.name_rule, r.sort_weight
  FROM json_populate_record(NULL::models, $json${
    "model_name": "T3-seedance-2.5-flash",
    "description": "Seedance 2.5 视频生成。时长 4–30 秒（整数秒，默认 5 秒），分辨率 720p，画面比例支持 21:9 / 16:9 / 4:3 / 1:1 / 3:4 / 9:16，最多 10 张参考图 / 5 个参考视频 / 5 段参考音频（素材须公网 http(s) 可访问），按次计费 ¥4.80/次。",
    "icon": "",
    "tags": "video",
    "vendor_id": 6,
    "endpoints": "[\"openai-video\"]",
    "status": 1,
    "sync_official": 1,
    "name_rule": 0,
    "sort_weight": 3
  }$json$) AS r
 WHERE NOT EXISTS (SELECT 1 FROM models WHERE model_name = 'T3-seedance-2.5-flash');

-- 3) 路由（abilities）：default × ch34（MegaAI）
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'T3-seedance-2.5-flash', 34, true, 0, 0, NULL
 WHERE NOT EXISTS (
   SELECT 1 FROM abilities
    WHERE "group" = 'default' AND model = 'T3-seedance-2.5-flash' AND channel_id = 34
 );

COMMIT;

-- 核对
SELECT id, model_name, status, vendor_id, endpoints FROM models WHERE model_name = 'T3-seedance-2.5-flash';
SELECT "group", model, channel_id, enabled, priority, weight FROM abilities WHERE model = 'T3-seedance-2.5-flash';
SELECT id, models FROM channels WHERE id = 34;
