\echo == ModelPrice 里 wan 系全部键 ==
SELECT jsonb_object_agg(k, v) FROM (
  SELECT j.e_key AS k, j.e_val AS v FROM options o,
         jsonb_each_text(o.value::jsonb) AS j(e_key, e_val)
  WHERE o.key='ModelPrice'
) t WHERE k ILIKE '%wan%' OR k ILIKE '%px%';
\echo == ModelRatio 里 wan 系与 default ==
SELECT jsonb_object_agg(k, v) FROM (
  SELECT j.e_key AS k, j.e_val AS v FROM options o,
         jsonb_each_text(o.value::jsonb) AS j(e_key, e_val)
  WHERE o.key='ModelRatio'
) t WHERE k ILIKE '%wan%' OR k='default' OR k ILIKE '%px%';
\echo == px 消费样例 ==
SELECT id, model_name, quota, task_duration, left(coalesce(other,''),300)
FROM logs WHERE type=2 AND model_name='wan3.0-video-px' ORDER BY id DESC LIMIT 3;
