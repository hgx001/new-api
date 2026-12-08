-- 2026-12-08 补上架对外壳 T3-seedance-2.5-特惠（老机 ch33 / 新机 ch34，通用）
--
-- 用户当日口径：「T3-seedance-2.5-特惠 我把这个模型名称改了」
--
-- 背景：代码侧 2026-12-05 已完成改名（提交 3e0a05021）：
--   * megabyaiUpstreamModels 显式映射 特惠 → T3-seedance-2.5-flash
--     （上游没有「特惠」这个商品名，不配映射会 404）
--   * 能力表登记 特惠：720p 单档、4–30 秒、素材 10/5/5（与 flash 完全一致）
--   * constant.TaskPerCallModels 登记 特惠 → 按次一口价，不乘秒数
--   * model/pricing.go 广场白名单放行 特惠
-- 但**生产数据面从未上架**：两台机的 models / abilities / ModelPrice 里
-- 都没有这个名字 → 客户调 T3-seedance-2.5-特惠 会被 new-api 直接拒
-- （"无可用渠道"），代码再完备也调不通。
--
-- 口径：
--   * 能力、素材上限、时长、分辨率与 flash 完全相同（同一个上游档）
--   * 按次价与 flash 同值：0.6575342465753424 USD = ¥4.80/次
--   * 老机 MegaAI 渠道 = 33，新机 = 34；本脚本不硬编码渠道号，
--     按「谁已经挂了 T3-seedance-2.5-flash 就跟着挂特惠」自动定位。
--
-- 幂等：重复执行不产生重复行；models/abilities 已存在则跳过。
--
-- ⚠️ 定价不在本脚本内：ModelPrice 走 admin 接口 PUT /api/option/（进程内有缓存，
--    直改 DB 要重启才生效）。见 prod-price-t3-tehui-20261208.py。

\pset pager off
\echo '=== 改前状态 ==='
select (select count(*) from models where model_name = 'T3-seedance-2.5-特惠') as model_rows,
       (select count(*) from abilities where model = 'T3-seedance-2.5-特惠') as ability_rows,
       (select count(*) from abilities where model = 'T3-seedance-2.5-flash') as flash_ability_rows;

-- 备份：只备将要改的行的相关内容
drop table if exists bak_20261208_t3tehui;
create table bak_20261208_t3tehui (src text, payload text);
insert into bak_20261208_t3tehui
  select 'models', coalesce(json_agg(row_to_json(m))::text, '[]')
  from models m where m.model_name = 'T3-seedance-2.5-flash';
insert into bak_20261208_t3tehui
  select 'abilities', coalesce(json_agg(row_to_json(a))::text, '[]')
  from abilities a where a.model = 'T3-seedance-2.5-flash';
insert into bak_20261208_t3tehui
  select 'channels', coalesce(json_agg(row_to_json(c))::text, '[]')
  from (select id, models from channels
        where id in (select distinct channel_id from abilities where model = 'T3-seedance-2.5-flash')) c;

begin;

-- 1) 模型目录行：照抄同机 flash 行，只换名字与描述
--    描述里**不写 flash**：广场描述是客户直接可见文案，不走日志出口的
--    RedactUserLogFlash 脱敏链，写出 flash 等于直接告诉客户真实档位。
insert into models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, created_time, updated_time, name_rule, sort_weight)
select 'T3-seedance-2.5-特惠',
       'Seedance 2.5 特惠视频生成。时长 4–30 秒（整数秒，默认 5 秒），分辨率 720p，画面比例支持 21:9 / 16:9 / 4:3 / 1:1 / 3:4 / 9:16，最多 10 张参考图 / 5 个参考视频 / 5 段参考音频（素材须公网 http(s) 可访问），按次计费 ¥4.80/次。',
       icon, tags, vendor_id, endpoints, status, sync_official,
       extract(epoch from now())::bigint, extract(epoch from now())::bigint,
       name_rule, sort_weight
from models
where model_name = 'T3-seedance-2.5-flash'
  and not exists (select 1 from models where model_name = 'T3-seedance-2.5-特惠');

-- 2) 路由（abilities）：与 flash 完全同组、同渠道、同优先级权重
insert into abilities ("group", model, channel_id, enabled, priority, weight, tag)
select a."group", 'T3-seedance-2.5-特惠', a.channel_id, a.enabled, a.priority, a.weight, a.tag
from abilities a
where a.model = 'T3-seedance-2.5-flash'
  and not exists (
    select 1 from abilities b
    where b.model = 'T3-seedance-2.5-特惠'
      and b."group" = a."group"
      and b.channel_id = a.channel_id
  );

-- 3) 渠道公开模型清单：跟着 flash 所在渠道加
update channels c
set models = c.models || ',T3-seedance-2.5-特惠'
where exists (select 1 from abilities a
              where a.channel_id = c.id
                and a.model = 'T3-seedance-2.5-flash')
  and position('T3-seedance-2.5-特惠' in c.models) = 0;

commit;

\echo '=== 改后状态 ==='
select id, model_name, status, vendor_id, tags, endpoints, sort_weight
from models where model_name like 'T3-seedance-2.5%' order by model_name;
select a."group", a.model, a.channel_id, a.enabled, a.priority, a.weight
from abilities a where a.model like 'T3-seedance-2.5%' order by a.model, a.channel_id;
select id, models from channels
where id in (select distinct channel_id from abilities where model like 'T3-seedance-2.5%');
select src, length(payload) as bytes from bak_20261208_t3tehui order by src;

-- 回滚：
--   DELETE FROM abilities WHERE model = 'T3-seedance-2.5-特惠';
--   DELETE FROM models   WHERE model_name = 'T3-seedance-2.5-特惠';
--   UPDATE channels SET models = regexp_replace(models, ',?T3-seedance-2\.5-特惠', '', 'g')
--    WHERE position('T3-seedance-2.5-特惠' in models) > 0;
--   -- options.ModelPrice 去掉 "T3-seedance-2.5-特惠" 那条（走 admin 接口）
