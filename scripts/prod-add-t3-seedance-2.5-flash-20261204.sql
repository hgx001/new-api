-- 2026-12-04 接入 MegaAI 的 T3-seedance-2.5-flash（老机 api.heibaidao.cn）
-- 价格与 T3-seedance-2.5 完全一致：ModelPrice = 0.6575342465753424 USD ≈ ¥4.80/次
-- 幂等：已存在的行不会重复插入；重复执行只会在四项都齐全时什么都不改。

\pset pager off
\echo '=== 改前状态 ==='
select (select count(*) from models where model_name = 'T3-seedance-2.5-flash') as model_rows,
       (select count(*) from abilities where model = 'T3-seedance-2.5-flash') as ability_rows,
       (select position('T3-seedance-2.5-flash' in models) from channels where id = 33) as pos_in_channel,
       (select position('T3-seedance-2.5-flash' in value) from options where key = 'ModelPrice') as pos_in_price;

-- 备份：模型行、路由行、渠道清单、定价 JSON
drop table if exists bak_20261204_t3flash;
create table bak_20261204_t3flash (src text, payload text);
insert into bak_20261204_t3flash
  select 'models', coalesce(json_agg(row_to_json(m))::text, '[]')
  from models m where m.model_name in ('T3-seedance-2.5', 'T3-seedance-2.5-flash');
insert into bak_20261204_t3flash
  select 'abilities', coalesce(json_agg(row_to_json(a))::text, '[]')
  from abilities a where a.model in ('T3-seedance-2.5', 'T3-seedance-2.5-flash');
insert into bak_20261204_t3flash
  select 'channel_33', coalesce(json_agg(row_to_json(c))::text, '[]')
  from (select id, models from channels where id = 33) c;
insert into bak_20261204_t3flash
  select 'ModelPrice', value from options where key = 'ModelPrice';

begin;

-- 1) 模型记录：厂家/标签/排序全部照抄 T3-seedance-2.5，只换名字与描述
insert into models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, created_time, updated_time, name_rule, sort_weight)
select 'T3-seedance-2.5-flash',
       'Seedance 2.5 Flash 视频生成。时长 4–30 秒（整数秒，默认 5 秒），分辨率 720p，画面比例支持 21:9 / 16:9 / 4:3 / 1:1 / 3:4 / 9:16，最多 10 张参考图 / 5 个参考视频 / 5 段参考音频（素材须公网 http(s) 可访问），按次计费 ¥4.80/次。',
       icon, tags, vendor_id, endpoints, 1, sync_official,
       extract(epoch from now())::bigint, extract(epoch from now())::bigint, name_rule, sort_weight
from models
where model_name = 'T3-seedance-2.5'
  and not exists (select 1 from models where model_name = 'T3-seedance-2.5-flash');

-- 2) 路由：同分组、同渠道 33、同优先级权重
insert into abilities ("group", model, channel_id, enabled, priority, weight, tag)
select a."group", 'T3-seedance-2.5-flash', a.channel_id, true, a.priority, a.weight, a.tag
from abilities a
where a.model = 'T3-seedance-2.5'
  and not exists (
    select 1 from abilities b
    where b.model = 'T3-seedance-2.5-flash'
      and b."group" = a."group"
      and b.channel_id = a.channel_id
  );

-- 3) 渠道模型清单（ch33 MegaAI）
update channels
set models = models || ',T3-seedance-2.5-flash'
where id = 33
  and position('T3-seedance-2.5-flash' in models) = 0;

-- 4) 定价：与 T3-seedance-2.5 同值（按次 ¥4.80）
update options
set value = left(value, length(value) - 1) || ',"T3-seedance-2.5-flash":0.6575342465753424}'
where key = 'ModelPrice'
  and right(value, 1) = '}'
  and position('T3-seedance-2.5-flash' in value) = 0;

commit;

\echo '=== 改后状态 ==='
select m.id, m.model_name, m.status, m.tags, m.vendor_id, m.sort_weight, m.description
from models m where m.model_name in ('T3-seedance-2.5', 'T3-seedance-2.5-flash') order by m.model_name;
select a."group", a.model, a.channel_id, a.enabled, a.priority, a.weight
from abilities a where a.model in ('T3-seedance-2.5', 'T3-seedance-2.5-flash') order by a.model;
select id, models from channels where id = 33;
select (value::jsonb ->> 'T3-seedance-2.5') as t3_price,
       (value::jsonb ->> 'T3-seedance-2.5-flash') as flash_price
from options where key = 'ModelPrice';
select src, length(payload) as bytes from bak_20261204_t3flash order by src;

-- ── 审查补充（2026-12-04 19:5x，生产已执行）─────────────────────────────
-- 初版描述是照母本口径简写的，漏了 flash 自己的上游能力：素材上限 10/5/5、
-- 画幅 6 种（母本 T3 只有 3 种，但 flash 上游写明支持 21:9 等全比例）。
-- 客户按母本的「30 张图」传素材会被拒单，按描述以为只有 3 种画幅也用不到
-- 上游其实支持的档位，所以把客户可见文案改准。
update models
   set description = 'Seedance 2.5 Flash 视频生成。时长 4–30 秒（整数秒，默认 5 秒），分辨率 720p，画面比例支持 21:9 / 16:9 / 4:3 / 1:1 / 3:4 / 9:16，最多 10 张参考图 / 5 个参考视频 / 5 段参考音频（素材须公网 http(s) 可访问），按次计费 ¥4.80/次。'
 where model_name = 'T3-seedance-2.5-flash';
