# 支付、回调与额度安全

改充值/回调/补单/兑换码/订阅/额度缓存前必读。保留资金与验签不变量，不维护商户个人信息、订单号、已开支付方式数量或某天汇率余额。

## 通道启用与公网回调

- 支付合规确认、对应支付方式开关、所需配置完整、PayMethods声明缺一不可；设置未同步前不能误判通道故障。
- 配置以当前option与同步周期核对，不能以历史“已经开通”说明今天必可支付。设置改动需授权，不在诊断里输出私钥/商户密钥。
- 异步通知才是到账触发点；浏览器同步return不证明入账。退款/拒付的额度回收是独立业务功能，当前只处理成功通知不能承诺已覆盖它。
- 收银台用真实浏览器验证，服务端裸GET可能被支付宝FISHING_RISK拦，不等于商户配置错。真实付款测试先获授权，不拿归档中的小额例子当授权。

## 支付宝RSA2的两个方向

- 应用私钥签本站请求，支付宝公钥验支付宝响应/通知；二者本来不是同一密钥对，不能按“不配对”误判。
- **通知验签使用原始表单字段**，不把解析后结构体重序列化当签名源；omitempty可能删掉 `voucher_detail_list=[]` 这样的真实字段。
- 通知口径rsaCheckV1：排sign和sign_type、跳过空值、key排序、k=v拼接、RSA2；请求签名则保留sign_type。两个方向不能共用错误过滤表。
- app_id必须存在且严格等于当前应用；缺失/串应用/金额不符均拒绝并保留明确日志，不“非空时才校验”。
- 不能用本应用私钥自签一个假通知证明生产支付宝验签可用；那不是支付宝签名。离线单测可用受控密钥/固定真实协议fixture，但不能替代生产配置链证据。
- 只读 `alipay.trade.query` 查询不存在的订单可核对交易权限/响应签名而不建付款单；这也仍须遵守当前任务的授权边界，不自动执行。

## 入账必须原子、幂等

1. GORM v2行锁使用 `clause.Locking{Strength:"UPDATE"}`；旧 `gorm:query_option` 不生效。SQLite不支持同样的行锁，需依赖相应事务/CAS，不假装方言行为一致。
2. 状态流转用 `WHERE status=pending` 等条件更新，只有 RowsAffected==1 的那个事务加额度；合法签名可被重放，不靠验签防重复入账。
3. “订单置成功”与“增加额度”在**同一事务**，失败整体回滚，不能出现订单success却未充值且无法补单。
4. 真正加额度后同步Redis额度缓存；裸SQL只改数据库会使显示/后续计算读旧余额。
5. 已成功订单幂等回success；失败/过期等异常终态收到成功通知要明确人工介入，不能静默改成功或吞掉资金异常。
6. 管理员补单幂等分支没有真加额度时不写假成功日志；同样适用于兑换码、订阅和邀请额度转移的并发安全。

## 出账：钱包预扣必须条件更新（2026-11-26 修）

入账要原子，**扣账同样要原子**。钱包预扣曾经是「读余额 → 判断 → `UPDATE quota = quota - X`」三步，
进程内无锁、SQL 无条件，并发提交（视频任务一次并 9 条很常见）时每个请求都读到同一个旧余额、
全部通过校验，余额被扣成负数。单测在美国入口 `PreConsumeBilling` 复现过 8 并发 8 成功、余额 -3800。

现行口径（不要再改回无条件写法）：

1. 扣款一律用 `model.DecreaseUserQuotaConditional`（`UPDATE ... WHERE quota >= ?`），
   `RowsAffected==0` = 余额不够，映射成 `ErrInsufficientWalletQuota` → **403**，不能当 500。
2. 条件更新**必须同步落库**，不能进 `addNewRecord` 批量队列：批量落库会推迟 DB 写入，
   并发窗口里大家看到的还是旧值，等于没加条件。
3. 结算补扣（任务已交付、事后算差）用 `model.ChargeUserQuotaWithArrears`：能扣多少扣多少，
   余下算欠费并打 `[billing] 钱包欠费` 日志，**不允许**产生负余额。
4. 反向的退款改成同步落库（`IncreaseUserQuota(..., true)`），否则退款还在批量队列里时重提，
   条件扣减会用旧 DB 余额误判「额度不足」，产生假 403。
5. 对照：订阅预扣本来就安全（`PreConsumeUserSubscription` 用事务 + `SELECT ... FOR UPDATE`），
   钱包路径当年就是漏了这层。

回归：`service/preconsume_atomicity_test.go`（并发只放行 `floor(余额/单价)` 条、结算不产生负余额、退款可用）。
里层不要退回随机/循环压测——用屏障固定「全部先读到同一余额」的最坏交错才是确定性用例。

## 金额与成功响应

- 金额十进制只算一次，统一Round(2)到分；下发字符串、存库值、回调比较复用同一结果，不能float格式化和decimal各算一次。
- 二进制/十进制混合舍入在第三位为5时曾差0.01，导致已付款不入账；回归至少覆盖该边界与分组折扣，不靠随机大循环宣称安全。
- 所有网关回调**先提交入账，再回success**；异常/入账失败回fail让网关重试，不提前确认丢失重试机会。
- 只读同步return与异步notify分开，日志/订单状态/真实额度三方核对，不以跳转页面当付款证明。

## 回调限流与代理信任

- 回调用独立 PaymentNotifyRateLimit，不能直接套用户敏感操作的低阈值，避免高峰429掉合法付款。
- 阈值、时长、开关读当前配置，不固定记录某次生产流量。
- 来源IP只信实际nginx/可信代理，不能默认信任任意XFF；网络变化同步TRUSTED_PROXIES，不配全网段或全信任。
- 支付改动需同时验证正常到账、签名/金额/app_id拒绝、合法重放、并发幂等、异常终态与缓存一致性。测试mock或隔离库；生产付款/改余额不是默认验证步骤。

## 商品/套餐类订单（非充值）

充值订单与套餐/商品订单通常是两张表、两套回调，但**验签、金额比对、CAS 幂等口径必须一致**，不能因为“不是充值”就放松。

- 验签只能证明报文来自网关，**不能证明金额正确**：签名通过后仍要把回调金额与订单金额按同一份“舍入到分”的值比对，不符即拒绝。只验签不比对金额，等于允许用极小金额购买高价套餐。
- 支付方式**名字相同不代表收款通道相同**：聚合网关的通道名（如 alipay）与官方直连同名时，下单路由必须按“官方直连已开通且命中该方式”显式判定，并让前端按返回的 `pay_mode` 区分「表单 POST」与「整页跳转」两种拉起方式；两种都走表单会把收银台页面 POST 坏。
- 拉起支付失败必须把订单置为失败态，否则它永远停在 pending，页面永远等不到发货。
- 前端轮询只在存在 pending 订单时进行；长时间未确认要**降频但不停止**（异步通知可能迟到，停了轮询等于放弃这一单）；提示「支付成功」只针对本次会话中新变为成功的订单，历史成功订单不能每次刷新都弹一次。
- 商品交付（密钥/权益）由订单状态派生：未支付或已过期一律不下发，判定口径要与支付回调写回的状态一致。
- **管理端只读视图**（`GET /api/vpn/admin/orders`，2026-11-09）：套餐订单与充值额度是两套账，`vpn_orders` 的 `success` 收入**不会**加用户 quota、不会写 `top_ups`、不进邀请返佣，所以用户列表的额度列和充值记录里看不到这笔钱。管理端列表与汇总只消费既有订单状态，响应 DTO 明确排除 `node_key`，金额用 decimal 汇总后下发字符串；「今日」边界按服务器本地时区。这里**不允许**顺手加补单/退款/改状态入口——那属于资金写路径，需另行评审。
- **一单一凭据**（2026-11-10）：新订单在创建事务里同时落 `sub_token` 与 `vpn_credentials` 行（独立 UUID，`name=v<id>`），页面只给订阅地址，不再下发可随意转发的明文 vless。`GetVpnMyKey` 按 `sub_token` 是否为空分流：历史订单继续返回库里的 `node_key`（两位既有付费用户不受影响），新订单返回 `mode=subscription`。**不要**把新订单改回共享 `vpnNodeKey`，也不要让管理端接口吐出 UUID/订阅令牌——泄露即等同于把套餐送人。
- **共享判定只认节点侧真实连接 IP**（`model.CountVpnCredentialIPs(credId, "node", now)`）：订阅拉取 IP 只留痕不参与阈值，否则「手机拉订阅 + 电脑连接」两个本人 IP 就会被误封。阈值 `VpnMaxDistinctIPs=3` 是 24h 内不同源 IP 数，超限置 `frozen`；节点侧下一轮清单里该 UUID 消失即无法认证，用户点「重置密钥」换新 UUID 即可恢复，订阅地址不变。
- **凭据状态不等于订单状态**：`frozen/revoked` 只影响节点接入，不改 `vpn_orders.status`，也不触发任何资金动作。发版时若把两者混写，会出现「已付款却显示未付款」或反向的假到账。
- 节点侧落地逻辑在 `deploy/vpn-node-agent/`（只替换 `^v\d+$` 用户，老共享 UUID 无 `name` 因而永不被碰）；任何节点配置变更必须先过 `sing-box check` 再重启，重启后核对全部入站端口，异常自动回滚。

## 微信支付官方直连（API v3 Native 扫码，2026-12-02 接入）

PC 网站收款只有 Native 一种形态（H5 要手机浏览器、JSAPI 要微信内置环境），所以走
`POST /v3/pay/transactions/native` 拿 `code_url`，前端渲染二维码，用户手机微信扫码。

- **配置项**（options，与支付宝同属凭据型直连，走 legacy option key 而非 `payment_setting.*`）：
  `WechatPayEnabled` / `WechatPayAppID` / `WechatPayMchID` / `WechatPayAPIv3Key` /
  `WechatPaySerialNo` / `WechatPayPrivateKey` / `WechatPayPlatformPublicKey` / `WechatPayNotifyURL`。
  `isWechatPayTopUpEnabled()` 要求合规已确认 + 上述凭据齐全 + **APIv3 密钥正好 32 字节**；
  少一项就不向前端暴露支付方式（不是运行期才报错）。
- **支付方式标识是 `wechat`，不是 `wxpay`**。`wxpay` 是易支付网关的渠道名，两者回调地址、
  入账函数、对账口径全不同；混用会让对账分不清资金来源。
- **签名串是五行**：`METHOD\nURL(含query)\n时间戳\n随机串\nbody\n`，body 为空时最后一行也是空的
  但要保留换行。写成四行或漏末尾换行 → 微信侧 401。
- **验签只用原始字节**：`Wechatpay-Timestamp\nWechatpay-Nonce\nbody\n`，公钥取自
  `WechatPayPlatformPublicKey`（微信支付公钥 `PUB_KEY_ID_*` 或平台证书均接受）；不得先反序列化
  再序列化当签名源。时间戳偏差超 5 分钟直接拒（防重放的第一层，最终仍靠 CAS 幂等）。
- **回调**：`POST /api/user/wechat/notify`，只处理 `TRANSACTION.SUCCESS`，其它事件回 SUCCESS 停止重投。
  解密用 `AEAD_AES_256_GCM`（key=APIv3 密钥、nonce/AAD 取 `resource` 字段）。解密后必须校验
  `mchid`/`appid` 与本站配置一致 —— 验签通过只证明报文来自微信，不证明是本站商户。
- **金额比对**：下单时 `amount.total` 用 `payMoney.Round(2) * 100`，回调拿 `amount.total`（分）
  与同一个四舍五入结果比，不符即拒绝并保持 pending（钱收了不入账也比按错价入账好）。
- **入账**：`model.RechargeWechat` 与 `RechargeAlipay` 同构 —— 行锁 + `MarkTopUpPaidOnce` 条件更新
  + 同事务加额度 + 同步额度缓存 + 记账日志；重复回调只回幂等，不写假成功日志。
- **前端轮询是兜底不是入账点**：`POST /api/user/wechat/query` 在本地订单仍 pending 时主动向微信
  查单（查单响应同样验签），查到 SUCCESS 走**同一个**入账函数，谁先到谁入账。
- 已知边界：扫码后用户不付款的订单停在 pending 无超时关单（微信侧 Native 订单 2 小时自然失效，
  本站不做关单动作；长期可加定时关单，但要对齐「关单与到账并发」的竞态）。

## 汇付斗拱「统一收银台」直连（2026-12-11 接入，替换充值页的支付宝直连）

汇付是聚合收银台：一次接入，微信/支付宝/云闪付都在斗拱收银台里由用户自选。
本站走的还是「跳转收银台 → 异步通知入账」这套结构，与支付宝直连同构。

- **接口**：`POST https://api.huifu.com/v2/trade/hosting/payment/preorder`（H5/PC 预下单，
  `pre_order_type=1`），返回 `data.jump_url` 即收银台地址。文档：
  https://paas.huifu.com/open/doc/api/#/cpjs/api_cpjs_hosting
- **配置项**（options，与支付宝/微信同属凭据型直连，走 legacy option key）：
  `HuifuEnabled` / `HuifuSysID`（商户号）/ `HuifuProductID`（产品号）/ `HuifuProjectID`（收银台项目号）/
  `HuifuPrivateKey`（商户私钥）/ `HuifuPublicKey`（汇付平台公钥）/ `HuifuNotifyURL` / `HuifuReturnURL`。
  `isHuifuTopUpEnabled()` 要求合规已确认 + 上述凭据齐全；少一项就不向前端暴露支付方式。
- **加签规则**（https://paas.huifu.com/open/doc/guide/#/api_v2jqyq）：只对 `body.data` 加签；
  data 顶层参数名按 **ASCII 升序**（区分大小写）排序后序列化成**紧凑 JSON**；嵌套对象
  （`hosting_data` 等）本身是 JSON 字符串，不参与内部排序；算法 **SHA256WithRSA（PKCS1v15）**，
  私钥接受 base64(PKCS8)/base64(PKCS1)/PEM，公钥接受 base64(X509)/base64(PKCS1)/PEM。
  协议细节由 `controller/topup_huifu_test.go` 钉死（排序、斜杠/中文不转义、验签、篡改必失败）。
- ⚠️ **同步返参要排序后再验签，异步返参不排序**：异步通知必须用**收到的原始数据文本**验签。
  重新 map 化再序列化会因为空白/键序差异验签失败 —— 表现是「钱扣了、额度不加」。
  回调解析在 `huifuExtractCallbackPayload`：JSON 报文取 `resp_data`/`data` 的原始片段，表单报文取同名字段值。
  ⚠️ **支付交易类异步通知的字段名是 `resp_data`，不是 `data`**（`data` 只用于商户配置类通知）——
  2026-12-11 首次真实付款就栽在这里：回调被当成「缺少 data 字段」丢弃，订单一直 pending。
- **ACK 必须是动态的**：业务处理成功后回 `RECV_ORD_ID_<req_seq_id>`，不是固定 `success`；
  验签/金额/入账失败回 `fail`，让汇付继续重试。
- **订单闸门与回调闸门是两件事**（2026-12-11 修）：`isHuifuTopUpEnabled()` 管「能否新下单」
  （合规 + 开关 + 全部凭据）；回调只要求 `HuifuPublicKey` 存在（`isHuifuNotifyProcessable()`），
  否则关掉汇付或重配私钥的那一刻，已付款订单的通知会被拒，只能人工补单。
- **商户号必须严格匹配**（`huifuValidateNotifyMerchant`）：验签只证明报文来自汇付，
  不证明是打给本站的钱。通知里 `huifu_id` 或 `sys_id` 必须有一个非空且等于 `HuifuSysID`，
  缺失即拒；本站商户号未配置时也拒（属于配置错误，宁可让网关重试也不猜。
- **下单失败的两种语义**：明确被拒（业务码非成功 / HTTP 4xx，`errHuifuRejected`）才把本地订单
  置 failed；超时、5xx、响应解析失败都是「结果未知」，订单保持 pending 等查单或通知，
  因为上游可能已受理。
- **主动查单兜底**（`POST /api/user/huifu/query`）：本地订单仍 pending 时向
  `v2/trade/hosting/payment/queryorderinfo` 查原交易（`org_req_date` + `org_req_seq_id`），
  响应同样要排序验签；查到 `trans_stat=S` 就走 **同一个** `RechargeHuifu`（与异步通知谁先到谁入账）。
  前端在跳转收银台前把 trade_no 存进 sessionStorage，回跳进钱包页时调一次。
  查单失败/仍处理中一律回 `pending`，不能当付款证据。
- **回调**：`POST /api/user/huifu/notify`。只有 `resp_code=00000000` 且 `trans_stat=S` 才入账；
  还要校验通知里的 `huifu_id` 与本站商户号一致、金额与订单金额（同一份 Round(2) 值）一致。
  汇付在未收到成功应答时会**梯度重试**通知（可能持续数小时），所以入账必须幂等。
- **入账**：`model.RechargeHuifu` 与 `RechargeAlipay` / `RechargeWechat` 同构 —— 行锁 +
  `MarkTopUpPaidOnce` 条件更新 + 同事务加额度 + 同步额度缓存 + 记账日志；
  重复回调只回幂等，不写假成功日志。
- **额度缓存必须同步写且不能造残缺 key**（`model.SyncUserQuotaCacheDelta`）：
  事务提交后用 Lua 脚本「key 不存在就跳过，存在才 HINCRBY 并保留 TTL」。
  旧实现「读 TTL → pipeline HINCRBY+EXPIRE」在 key 过期窗口会重建一个**只含 Quota** 的哈希
  （Group/Status 读成零值），另用 gopool 异步写入失败时只记日志，用户会一直看到旧余额。
  增量失败则直接删整份缓存，让读路径回源数据库。
- **前端拉起方式**：汇付是**整页跳转**（`window.location.assign(jump_url)`），不是易支付那种表单 POST。
  跳转前校验必须是 https 且 host 属于 `*.huifu.com`；写成表单 POST 会把收银台页面 POST 坏。
- **上线顺序**：凭据没配齐前**不要**把 `huifu` 写进 `PayMethods` —— 前台会展示一个点了就报
  「支付方式不存在」的按钮。要切充值页的收款通道时，把 `PayMethods` 里的 `alipay` 换成 `huifu`
  （两台库的 options 各自一份，要各改一遍）。
  `GetTopUpInfo` 只在 `PayMethods` **为空**时才自动补支付宝直连：显式配置就是充值页唯一权威。
- ⚠️ **别用连续小额真调做联调**：汇付风控会对 0.1 / 0.01 这类小额高频下单直接封号；
  联调只做一次正常金额的真实付款。
- 支付宝直连的代码**保留**（服务器购买、VPN 订阅两条业务线仍复用它的回调），
  本轮只是把它从充值页的 `PayMethods` 里摘掉。

## 自有品牌收银台（2026-12-12 接入，取代汇付托管的收银台页面）

汇付的收银台页面（`api.huifu.com/hostingh5/...`）由汇付托管，商户**改不了它的样式** ——
logo/品牌色只能在斗拱控制台改，布局动不了。想要「自己说了算」的收银台，只能由本站自己渲染界面。

- **结构**：`/api/user/pay` 下单后不再跳汇付页面，而是返回**本站**收银台地址
  `/pay/huifu?trade_no=<>&pre_order_id=<>`（后端 `huifuCashierPageURL`）。
  前端整页跳转过去，该页自己渲染金额、倒计时、订单票券、二维码。
- **二维码内容**：仍是汇付收银台地址，但由本站拼（`huifuCashierQRContent`）：
  `https://api.huifu.com/hostingh5/?source=pc&order_id=&jump_id=&huifu_id=&req_date=&c=`，
  参数与汇付官方 PC 收银台内部拼法一致。
  ⚠️ **必须从预下单返回的 `jump_url` 派生参数，不能只挑几个自己拼**：
  汇付官方地址里除 `jump_id/huifu_id/c` 外还带 `bank_switch=Y`，漏掉它汇付页面会拼成
  `bank_switch=undefined`（实测可见）。派生时**只取参数、origin 仍用写死的汇付地址** ——
  防止外部地址混进二维码。
  `c`（部署标识）从 `jump_url` 原样取，**不自己拼**（拼错会让汇付走错环境）。
- ⚠️ **微信不能用「服务端直接拿二维码」**：汇付托管支付的微信通道只有 `T_JSAPI`（JSAPI），
  JSAPI 必须带用户 openId，而 openId 只在微信客户端内才有 —— 实测服务端调
  `hostingpay/hosting/hostingpay` 建 `T_JSAPI` 支付返回「openId和subOpenId不能都为空」。
  所以微信扫码必须走「URL 二维码」：扫一扫打开汇付地址 → 微信客户端内带 openId → 完成 JSAPI。
  这与汇付官方收银台的行为完全一致（它内部也是拼这个 URL 再转二维码）。
  支付宝（`A_NATIVE`）服务端可拿到真二维码（`qr.alipay.com/...`），但同一笔预下单
  **只能绑一个支付方式**（第二次返回「您在支付宝已存在订单」），切换方式需重新预下单。
- **两条链路的边界（不可混淆）**：
  - `hostingpay/querypreorder`：**不验签**，只用于「读展示信息」（金额/倒计时/商品/商户/二维码内容）。
    它**绝不能做入账依据**。
  - `v2` 已签名接口（preorder / queryorderinfo）：唯一能改钱的两条路。
  - **入账仍然只认**已验签的异步通知（`HuifuNotify`）与已验签的主动查单（`QueryHuifuTopUp`）。
    收银台页面只负责「展示」与「轮询读状态」，前端轮询不会自己加额度。
- **归属校验**（`huifuCashierInfo`）：本地订单必须属于当前用户且 `PaymentProvider=huifu`；
  拿到汇付数据后还要核对 `req_seq_id` 与本地 `trade_no` 一致、`huifu_id` 与 `HuifuSysID` 一致 ——
  防止前端传了别人的 `pre_order_id` 套出金额/商户名。
- **展示接口不依赖 IP 白名单**：`querypreorder` 实测最小请求头即可通（`hostingpay` 的写接口才要白名单）。
- **倒计时**：用汇付给的 `time_expire` 与 `current_time` 两串相减，不依赖服务器本地时区
  （部署到不同时区也不会算错）。
- **回退**：前端跳转前校验是**站内相对路径**（`isSameSitePath`，拒绝 `//host`、`/\host` 这类
  协议相对 URL），不再跳站外。汇付 `jump_url` 仍随下单响应返回，便于排障与回退。
- **轮询限流**：收银台 3 秒轮询一次支付状态，**不能用 `CriticalRateLimit`**（20 次/20 分钟，
  是给「下单/改配置」这类敏感写接口用的，用在轮询上会让用户在收银台看到 429）。
  三个只读轮询接口（`wechat/query`、`huifu/query`、`huifu/cashier/info`）统一走
  `PaymentStatusRateLimit`（40 次/分钟/**按用户 ID** 计数，换 IP 绕不过），必须挂在 TokenAuth 之后。
- **预下单过期**：汇付预下单窗口默认 10 分钟，过期后二维码扫不动。
  页面按汇付给的 `time_expire`/`current_time` 算剩余时间，归零即停止轮询并转「已过期」态；
  页面在过期后才打开（剩余时间为 0）也直接进过期态 —— 别让用户对着扫不动的二维码干等。
- **待确认订单记录**（`lib/huifu-pending.ts`）：跳转前把订单号存 sessionStorage（JSON，带时间戳），
  回跳钱包页时主动查一次单。记录**读一次即取走**且超过 30 分钟直接丢弃 ——
  预下单过期后这笔订单不可能再付款，每次进钱包页都问一遍汇付纯属浪费上游额度。
  收银台页判定过期时也会清掉该记录。兼容旧的裸字符串格式（升级期间浏览器里可能还留着）。

### 实测验收（2026-12-12）

- **页面**：两台均已上线，`/pay/huifu?trade_no=&pre_order_id=` 正常渲染
  （大号金额、倒计时、票券式订单信息、qrcode.react 二维码、轮询中/已支付/已过期/不可用四态）。
  深色/浅色主题与 390px 移动端实测无横向溢出。
- **二维码**：实测扫出的地址能打开汇付收银台，金额 ¥7.30、订单号、商品名、
  收款商户「heibaidao算力」与本站一致，微信支付与支付宝两个入口都在。
- **轮询**：实测 15 秒内 10 个请求全部 200，Redis 出现 `rateLimit:PS:user:28`
  （按用户 ID 计数，不是按 IP）。
- **跨机隔离**：新机用老机的订单号打开收银台 → 返回「订单不存在」且不泄露金额
  （两台是独立数据库）。
- **待人工补的一步**：扫本站二维码完成一次真实付款，看收银台是否自动切到「已支付」
  （入账链路本身已被 3 笔真实付款验证过，含订单 id 143 的通知 → 幂等入账 → 额度对账）。
- **遗留清理**：联调产生的 27 笔未支付测试单已全部置 `failed`（3 笔真实付款保持 `success`）；
  两台 `/tmp` 下的私钥副本、base64 私钥、探针脚本、bundle 与镜像包已删除；
  根属主的陈旧 env 快照（`/tmp/newapi-*.env`，含 SQL_DSN）也清了，只留最近两份。

## 汇付密钥轮换（2026-12-11 已实际执行一次）

两对密钥，职责不能混：

| 密钥 | 存在哪 | 泄露后果 |
|---|---|---|
| 商户私钥 `HuifuPrivateKey` | 两台库 options（本站生成，不在汇付） | 能伪造下单/查单，可能被用于关单/退款类调用 |
| 商户公钥 | 汇付控制台「开发 → 安全管理 → 密钥管理 → 系统公钥」 | 公钥本身无害 |
| 汇付平台公钥 `HuifuPublicKey` | 两台库 options（控制台下载 `6666000263717032.txt` 第 3 行） | 公钥无害；但被**替换**就能伪造“付款成功”通知 |

- **轮换顺序固定**：① 控制台换系统公钥 → ② 两台同时换 `HuifuPrivateKey`。
  ① ② 之间有几十秒窗口，新下单会因验签失败报错（「拉起汇付收银台失败」），**不会错账**；
  已付款订单入账只依赖平台公钥验签，不受商户私钥轮换影响。
- **只换一边必坏**：控制台只换公钥 → 本站请求签名验不过；本站只换私钥 → 同样验不过。
- **两台必须一起换**，否则一台能下单一台不能。
- **商户私钥只在本地 openssl 生成**，不要用在线生成器，也不要贴进聊天/工单；
  格式 base64(PKCS8)（本站解析器同时接受 PKCS1/PEM），公钥 base64(X509)。
- 自检：由私钥推导的公钥必须与控制台「系统公钥」逐字节一致；本站 `parseHuifuPrivateKey`
  / `parseHuifuPublicKey` + `huifuSign`/`huifuVerify` 的表测可以离线验证这一对。
- 2026-12-11 首次轮换记录：旧私钥备份在两台库表 `bak_20261212_huifu_privkey`；
  轮换后两台 `HuifuPrivateKey` md5 一致，且两台各下一单均能拉起收银台（未付款）。

## 真实付款验收记录（2026-12-11 最终一笔）

订单 id 143，trade_no `USR28HUIFUp5IbWYdBsK3SXDMbHCYx`，金额 ¥7.30（充值额度 1 单位）。

- 通知于 21:45:56 到达老机，`POST /api/user/huifu/notify` 返回 HTTP 200，耗时 14.9ms，**只收到 1 次**。
- 订单 `pending → success`，`complete_time=1796996756`、`amount=1`、`money=7.3`。
- 只生成 **1 条**充值日志：「汇付斗拱收银台充值成功，充值额度: ¥7.300000，支付金额：7.30」——
  证明幂等写入（重复通知不会重复加额度、不会重复写日志）。
- 额度对账完全一致：`26,052,655 - 116,832 + 500,000 = 26,435,823` = `users.quota`。
- Redis `user:28` 因 60 秒 TTL 过期后由读路径**完整重建**（7 个字段齐全，
  `Quota=26,435,823` 与数据库一致）—— 这正是「缓存只存残缺哈希」的反面验证。

## IP 白名单（2026-12-11 已配置）

汇付控制台「开发 → 安全管理 → IP白名单管理」：**不配置时接受所有 IP 调用，配置后非白名单来源的
开放平台 API 请求会被安全网关直接拒绝**。这能防「商户私钥泄露后被人在别处调用」。

- 已加两条（老机 `119.29.253.97`、新机 `114.132.252.150`），两台机实际出网 IP 用
  ifconfig.me / ipify / ipinfo.io 三个来源交叉核对过，与机房公网 IP 一致（容器经 host MASQUERADE 出网，
  出口即宿主公网 IP）。
- **加白名单的致命坑**：新增/修改 IP 同样要商户支付密码；**必须先把两台机的 IP 都加进去**，
  只加一台会让另一台的所有汇付 API 调用被网关拒绝（表现为「拉起汇付收银台失败」）。
  换服务器/换出口 IP 后必须同步更新，否则全站充值不可用。
- 白名单只管**我们 → 汇付**的方向（API 调用）。**汇付 → 我们的异步通知不被白名单管**
  （那是汇付主动打我们），所以入账不会因为白名单而丢；伪造通知仍靠验签 + 商户号校验拦。
- 白名单拦不住：控制台后台操作（改结算账户、改公钥、退款）、以及服务器被控后的调用
  （源 IP 本来就在白名单里）。这些仍要靠后台密码/二次验证/限额/对账。
