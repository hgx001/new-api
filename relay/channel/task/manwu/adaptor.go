package manwu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

// ============================
// Constants
// ============================

const (
	// ModelName 是渠道默认模型（dola），保留导出供既有测试与文档引用。
	// 多模型路由请查 modelSpecs / SpecFor。
	ModelName      = ModelDola
	ChannelName    = "manwu"
	InputTypeImage = "reference_image"
	InputTypeVideo = "reference_video"
	// InputTypeAudio 是参考音频素材槽（2026-11-15 起 CapCut 真的下发音频）。
	//
	// 与 capcutMediaTypeAudio 同值但用途不同：后者是**入参** media 数组的 type，
	// 前者是**出参** inputs 数组的 type。两者必须一致（ArcReel / Worker 按同一个
	// 字面量分槽），故意拆成两个常量是为了不让人「改一处漏一处」。
	InputTypeAudio  = "reference_audio"
	OutputModeVideo = "video"
	OutputModeImage = "image"
	OutputModeText  = "prompt"

	// ArcReel 侧 platformId 标识（建单载荷 platformId 字段）。
	PlatformID       = "dola"
	PlatformIDGemini = "gemini"
	PlatformIDJimeng = "jimeng"
	// PlatformIDDoubao 是豆包官网（www.doubao.com）平台。**与 dola 是两个独立的
	// 执行站点**——虽然模型同为 Seedance 系，跑的官网、账号池、风控完全不同
	// （2026-10-08 用户明确区分）。Worker 侧上报 `doubao.dom` 能力接单。
	PlatformIDDoubao = "doubao"
	// PlatformIDImage 是 ArcReel 的抽象图片平台（PUBLIC_REMOTE_IMAGE_PLATFORM）：
	// 它是内部建单协议值，与对外模型名 ModelImage 分离；服务端按
	// MANWU_REMOTE_IMAGE_PROVIDER 决定实际走 gemini 还是 jimeng。
	PlatformIDImage = "manwu-image"
	// PlatformIDTongyiwan 是通义万相官网平台，走 **wan2.7 免灵感值（relax_mode）
	// 慢队列**。Worker 侧 RemoteTaskAdapter 对 tongyiwan 已硬编码
	// generateWithCredits + requireFreeMode，因此这条通路**不消耗灵感值**。
	// 对外两个模型（图生 / 编辑）共用该 platformId，靠素材类型分流 DOM 路线。
	PlatformIDTongyiwan = "tongyiwan"
	// PlatformIDPicsart 是 Picsart 官网（picsart.com）平台，走**免费无限合成档
	// Wan 3.0**（账号权益，不扣积分）。Worker 侧上报 `picsart.dom` 能力接单。
	//
	// ⚠️ 与豆包/万相不同，picsart 是**一级建单平台**（2026-10-24 老板定稿），
	// 不再靠「豆包建单 + Worker 路由」那条老路。历史所有 Picsart 出片都是
	// platformId=doubao + reroutedToPlatformId=picsart；本模型起改直派，
	// 账目/白名单/重派都按 picsart 走。
	PlatformIDPicsart = "picsart"
	// PlatformIDCapcut 是 CapCut（剪映国际版 www.capcut.com）平台。
	//
	// ⚠️ CapCut 的 AI 视频在**完整编辑器**里驱动（面板 + 时间线 + 素材区），
	// 参数口径（4–15s / 只卖 480p / 参考图 ≤9 / 不生成音频）与其它平台都不同
	// → 独立 Kind，不复用 kindDolaVideo / kindPicsartVideo。
	PlatformIDCapcut = "capcut"
	// PlatformIDElevenlabs 是 ElevenLabs（elevenlabs.io 图像和视频创作台）平台。
	//
	// 2026-11-21 上架，**只卖一档**：Seedance 2.5 Flash（``el-seedance-2.5``）。
	// 与 CapCut 是两套完全不同的官网/账号池/风控身份，公开名用 ``el-`` 前缀区分。
	PlatformIDElevenlabs = "elevenlabs"

	// PlatformIDTiktok 是 TikTok Creative Studio（Symphony，ads.tiktok.com）平台。
	//
	// ⚠️ 与 CapCut（剪映国际版）是**两个独立平台**：不同站点、不同账号池、
	// 不同风控身份，公开名也不复用 cp-* 前缀（cp-* 已被 CapCut 占用）。
	PlatformIDTiktok = "tiktok"
	// PlatformIDHiggsfield 是 Higgsfield（higgsfield.ai）平台。
	PlatformIDHiggsfield = "higgsfield"

	// baseURLDefault 为渠道未配置 BaseURL 时的兜底（ArcReel 生产地址）
	baseURLDefault = "https://arcreel.heibaidao.cn"

	submitPath = "/api/v1/remote-generation/jobs"

	defaultRatio = "16:9"
	// defaultDuration 与上游兜底口径对齐：ArcReel 对未指定/非法时长会回落 15 秒，
	// 这里缺省显式传 15，保证预扣与实际生成时长一致。
	defaultDuration = 15

	// 参考图上限按 dola 官网真机口径取 10（与 ArcReel openai 后端 manwu 分支同口径）。
	//
	// ⚠️ **豆包侧同样到 10，不要按平台分档**（2026-10-23 生产数据取证）：
	// ArcReel 生产库 `remote_generation_jobs` 里 platform_id=doubao 的任务实测带图张数
	// 分布为 0/1/2/3/4/5/6/7/9/10 张 —— 9 张有 3 条走到 `ready`（已提交官网），
	// 10 张有 2 条，其失败原因分别是「参考图上传失败：第 1/10 张 upload-error:no-accept-signal」
	// 与「豆包模型设置失败（模型核验不一致）」——**都与张数无关**；
	// 全库**没有任何一条因「参考图张数超限」失败的记录**。
	// 换言之：豆包侧放行到 10 张没有证据反对，凭猜收紧只会把合法任务拦死。
	// （另有一条不同维度的限制：豆包官网对「多参考图 + 大量角色锁定」有内容难度门槛，
	// 那由 ranjing-ai 侧 contentDifficulty.ts 识别并换号，与张数上限无关。）
	maxReferenceImages = 10
	// ElevenLabs 档的参考图上限**按模型分档**（2026-11-26 生产事故）。
	//
	// 事故：用户给 `el-seedance-2.5` 传 12 张，在公共段被全局 maxReferenceImages=10
	// 拒掉（reason=reference_images_too_many）。而 Worker
	// （cron_video_brach src/platforms/elevenlabs/params.ts ELEVENLABS_REFERENCE_CAPS）
	// 与官网口径是：
	//   seedance_2.5 / 2.5_flash / gemini_1_2_flash → images 30
	//   seedance_2.0 / 2.0_fast / 2.0_mini           → images 9
	// 不分档还会反向放开 mini 到 30 张，让 Worker/官网在预扣之后才拒单。
	//
	// ⚠️ 这是 images 单类名额；视频/音频名额（2.5 系 10/10、2.0 系 3/3）与参考图
	// 独立计数，不在本常量表达。
	elevenlabsMaxReferenceImages25     = 30
	elevenlabsMaxReferenceImages20Mini = 9

	// maxReferenceVideos 反解只认 1 个视频：ArcReel create_job 硬约束「视频反解
	// 任务必须且只能携带 1 个参考视频」，多传会被上游 400。
	maxReferenceVideos = 1
	// maxReferenceAudios 参考音频上限 1 条：官网「Add reference」的音频槽只有
	// 一个（Seedance 2.5 多模态参考），传多条上游只会取首个 → 显式拒绝，不静默丢。
	maxReferenceAudios = 1
	// maxImageCount 与 ArcReel `_remote_image_count` 的 clamp 上限一致（1..10）。
	maxImageCount     = 10
	defaultImageCount = 1
	// maxSeedreamImageCount 是**豆包系图片**（Seedream 5.0 Flash / Seedream 4.5）
	// 单独的上限，与 maxImageCount 分开。
	//
	// 真机取证（2026-11-07，CDP 9230 读豆包「图像生成」模式 actionbar）：
	//   - actionbar 只有 model / style 两个控件，另有「比例 自动」按钮；
	//   - 全页叶子节点文本扫「张 / 数量 / count」**零命中**；
	//   - dola /chat/create-image 同样零命中。
	// 官网图片**一次固定出 4 张**，且没有张数控件可以设。
	//
	// ⚠️ 为什么不沿用 1..10：上限放 10 而官网只出 4 张 → 用户按 10 张付钱、
	// 实际只拿到 4 张图，账单与交付直接错配。所以这条链路的张数上限
	// 单独收敛到官网真实能力 4；放行 1..4 时由上游截断取最后 N 张。
	//
	// Nano Banana Pro（kindImage）不受影响 —— 那是另一条链路、另一个能力集，
	// 它的上限仍是 maxImageCount。
	maxSeedreamImageCount = 4
	// maxTikTokImageCount 是 TikTok 图片（tk-seedream-4.5）的张数上限。
	// 产品口径（2026-12-29 hgx）：tk 平台生图只要 1 张、不是 4 张 —— 官网同一单
	// 虽然固定生成 4 张（请求体 num=4，无张数控件），但对外只交付 1 张，n>1 显式 400。
	maxTikTokImageCount = 1

	idempotencyKeyPrefix = "manwu-"

	normalizedRequestKey = "manwu_request"

	// CtxKeyManwuIdempotencyKey：按「客户端本次请求」缓存的幂等键。重试（同渠道
	// 或换渠道）都会重新走 ValidateRequestAndSetAction，若每次都用新 UUID，ArcReel
	// 的幂等重放就永远不命中 —— 504 这类「提交结果未知」的失败重试会重复建单、
	// 重复预扣。gen-78754689fdc325f5ce17510c 事故（2026-10-25）根因之一。
	CtxKeyManwuIdempotencyKey = "manwu_idempotency_key"

	// CtxKeyTaskSubmitIdempotent：标记本任务提交是幂等的（走 ArcReel 唯一索引 +
	// 幂等重放防重）。controller 据此对 408/504/524 这类「结果未知」放行重试，
	// 其他渠道保持原有的不重试语义。
	CtxKeyTaskSubmitIdempotent = "task_submit_idempotent"

	reasonCancelled = "任务已取消"
	// reasonEmptyResult：上游报 ready 却既没有产物 URL 也没有文本结果。判失败而不是
	// 成功——空交付必须触发退款，否则用户为「什么都没拿到」付了钱。
	reasonEmptyResult = "任务完成但上游未返回结果"
	// reasonOutputUnavailable：上游报 url_unavailable（产物 URL 校验未通过）。不能落
	// 「内容审核不通过」兜底——2026-10-08 豆包首单实证：ArcReel 校验器白名单缺失误判
	// 时，用户看到「内容审核不通过」会误以为自己提示词违规，实际是基础设施问题。
	reasonOutputUnavailable = "产物 URL 校验失败：生成结果暂不可用或已过期"
	// reasonUnknownFailure：上游报 failed 但没给任何原因。**不能用
	// taskcommon.ReasonContentModeration**——那是「无理由失败统一归内容审核」的旧口径，
	// 会把 Worker 失联/服务端回收/超时这类基础设施问题谎报成内容违规，客户拿着错的
	// 方向去改提示词，白折腾一轮。2026-10-18 用户拍板改成中性文案。
	// 文案与有赞渠道共用 taskcommon.ReasonUpstreamFailure，保证同一平台内口径一致。
	reasonUnknownFailure = taskcommon.ReasonUpstreamFailure
	// reasonDirectUploadUnsupported：全渠道都不收 multipart 文件。参考素材必须是
	// ArcReel 能回源的公网 URL（图片 URL、dola/gemini 的参考图 URL、反解的视频 URL），
	// 因此这条拒绝对四个模型都成立，不能写成只讲反解。
	reasonDirectUploadUnsupported = "暂不支持文件直传：本渠道全部模型都需要公网可访问的 http(s) 素材 URL（视频反解请传视频 URL）"
)

// 七个公开模型共用同一条 ArcReel 建单链路（POST /api/v1/remote-generation/jobs），
// 差异只在 platformId + outputMode + 参数白名单，故用一张路由表而不是多个 adaptor。
//
// 模型名口径：
//
//   - seedance-2.0：dola 官网 Seedance 2.0（远端视频，时长固定 10 秒，按次计费）
//
//   - seedance-2.5：dola 官网 Seedance 2.5（远端视频，固定 30 秒 / 720p，按次计费）
//
//   - seedance-2-5：豆包官网 Seedance 2.5 公开短名（⚠️ 2026-12-17 起 2.5 本体彻底停用，
//     请求全部改投 2.5 Flash：时长 4–30 秒、固定 720p，转发 ArcReel 前翻译成
//     doubao-seedance-2-5-flash-260628；公开名保留兼容入口、按次计费（价格取 ModelPrice：
//     2026-12-17 生产 DB 现查 ¥6.42/次，代码默认表的旧 ¥3.5/次已被 DB 覆盖））。
//     与 dola 的 seedance-2.5 同名不同站，**互不通用**
//
//   - seedance-2.0fast：豆包官网 Seedance 2.0 Fast（远端视频，4–15 秒逐秒可选，
//     **按秒 + 分辨率分档：480p ¥0.11/秒、720p ¥0.18/秒**），上游真名
//     doubao-seedance-2-0-fast-260128。
//
//     ⚠️ 2026-12-22 用户口径改名（原名 `seedance-2-0-fast` 立即停用）：
//
//   - 对外只卖 **4–15 秒**（官网本身支持 4–30；多出来的 16–30 秒**本地 400**，
//     不再静默发给官网按老价结算）；
//
//   - 分辨率只卖 **480p / 720p**（1080p 本地 400）；未指定时显式下发 480p，
//     不能留空让官网自己选高档；
//
//   - 参考素材只收图片（≤ 9 张）：豆包这条链路本来就不收参考视频/音频，
//     客户传了直接 400，不静默丢掉；
//
//   - 提交失败（确定未受理的 4xx）由 controller 兜底**再试一次**
//     `seedance-2.0-fast-m1`（MegaAI 渠道；同价同档，客户账单不变）。
//
//   - Nano Banana Pro：ArcReel 抽象图片平台（PUBLIC_REMOTE_IMAGE_PLATFORM）。服务端
//     MANWU_REMOTE_IMAGE_PROVIDER 决定实际走 gemini(nano_banana_2) 还是
//     jimeng(dreamina_image_5_0_lite)，客户端不感知，也不该猜
//
//   - gemini-web-video：Gemini 官网 Veo（远端视频，按次计费）。**故意不叫 veo-***：
//     官方 Gemini 渠道已占 veo-3.1-generate-preview 等模型名，重名会被路由到错渠道
//
//   - jimeng-video-reverse：即梦「视频反解」技能，单视频入参、提示词文本出参
const (
	ModelDola     = "seedance-2.0"
	ModelDola25   = "seedance-2.5"
	ModelDoubao25 = "seedance-2-5"
	// ⚠️ 2026-12-17 用户口径：请求豆包 2.5 的模型全部切换为 2.5 Flash（2.5 本体彻底停用），
	// modelSpecs 的 ModelDoubao25 已指向 doubaoUpstreamModel25Flash（下游实际执行 2.5 Flash）。
	ModelDoubao20Fast = "seedance-2.0fast"
	// ⚠️ 2026-12-22 改名：原公开名 `seedance-2-0-fast` **立即停用**（已从 spec 表、
	// 价表、广场白名单与生产库删除）。改名同时改了商品口径（4–15 秒、480p/720p、
	// 480p ¥0.11 / 720p ¥0.18 元每秒），不是同一批规格换了个名字：
	//   · 旧名能跑 4–30 秒、1080p；新名不行（超范围本地 400）；
	//   · 旧价不分档；新价 720p 有溢价。
	// 所以**不能**把旧名当兼容别名放行 —— 那等于用新价卖旧规格、且 1080p 照收。
	// ModelDoubao20 是豆包官网 Seedance **2.0 标准版**（2026-11-22 上架，¥0.25/秒）。
	//
	// ⚠️ 三个"2.0"不是一回事，别互相别名：
	//   ModelDola      "seedance-2.0"      —— dola 官网（按次 ¥1.0）
	//   ModelDoubao20  "seedance-2-0"      —— 豆包官网标准版（按秒 ¥0.25，本档）
	//   ModelCapcut20  "cp-seedance-2.0"   —— CapCut 官网（按秒 ¥0.15）
	//   上游真名也不同：doubao-seedance-2-0-260128。
	ModelDoubao20 = "seedance-2-0"
	// ModelDoubao20Mini 是豆包官网 Seedance **2.0 Mini**（2026-12-19 上架，¥0.06/秒）。
	//
	// 定位：`sd-seedance-2.0fast`（TikTok fast）实测排队慢，运营可用条件路由把它
	// 手动改派到本档；不带路由参数时也可直接按公开名调用。
	//
	// ⚠️ 上游真名 doubao-seedance-2-0-mini-260615：时长 4–15 秒（与 2.0 标准版同区间）、
	// 分辨率 **480p/720p 可选**（与标准版的固定 720p 不同）、参考图 ≤9 张。
	// ⚠️ 与 `sd-seedance-2.0fast` / `sd-seedance-2.0` 是三个独立商品，不做别名。
	ModelDoubao20Mini = "sd-seedance-2.0mini"
	// ModelDoubao25Flash 是豆包官网 **Seedance 2.5 Flash**（2026-11-22 上架，2026-11-23 改为**按条 ¥4.0/条**）。
	//
	// ⚠️ 与 `seedance-2-5` 只差 `-flash`，与 CapCut 的 `cp-seedance-2.5flash` 也不同物：
	//   上游真名 doubao-seedance-2-5-flash-260628，时长口径 **4–30 秒**（不是 2.5 本体的
	//   任意秒数），固定 720p。全程精确匹配，禁止 Contains 判档。
	//
	// ⚠️ 计价是**按条一口价**（用户 2026-11-23 口径：「价格改为 4 元/条」）：
	//   EstimateBilling 对本档**必须返回 nil**，任何 seconds / size 倍率都会把
	//   ¥4.0 再乘一遍。按次认定见 constant.TaskPerCallModels。
	ModelDoubao25Flash = "seedance-2-5-flash"
	// ModelCapcut20 / ModelCapcut20Fast 是 CapCut（剪映国际版）两个对外公开模型。
	//
	// ⚠️ 公开名带 `cp-` 前缀是为了与豆包 `seedance-2-0-fast` **区分**：
	//   那是豆包官网档位（4–30 秒任意秒），这里是 CapCut 官网档位
	//   （4–15 秒、只卖 480p、参考图 ≤9）。两者同名族但**不互为别名**，
	//   归一表分开登记，路由不互相命中。
	ModelCapcut25 = "cp-seedance-2.5"
	// ModelCapcut25Flash 是 CapCut（剪映国际版）的 **2.5 Flash** 档（2026-11-13 加）。
	//
	// ⚠️ 公开名 `cp-seedance-2.5flash` **包含**子串 `cp-seedance-2.5`：
	//   任何用 strings.Contains / 前缀匹配来判定「是不是 2.5 档」的写法都会把
	//   本档误判成 2.5。本包内所有按档位分支的逻辑一律走**精确匹配**
	//   （map 查表 / == 比较），见 capcutMaxDurations 与 capcut720PRatios。
	//
	// 与 ModelCapcut25 是**两个独立商品**：上游真名不同（seedance_2.5 vs
	// seedance_2.5_flash）、定价不同，**不做互为别名**。
	ModelCapcut25Flash = "cp-seedance-2.5flash"
	// ModelElevenlabs25 是 ElevenLabs 的主售档位（2026-11-21 用户口径：
	// 「只上架这个就行 别的不上架」；2026-11-22 公开名去 flash 后缀）。
	//
	// ⚠️ 公开名带 ``el-`` 前缀，与 CapCut 的 ``cp-seedance-2.5flash`` **不是别名**：
	//   不同官网、不同账号池、不同计价（CapCut 480p ¥0.15/秒，这里 ¥0.25/秒）。
	//   上游真名与公开名一致，故 modelSpec 不设 UpstreamModel（不做翻译）。
	ModelElevenlabs25 = "el-seedance-2.5"
	// ModelElevenlabs20Mini 是 ElevenLabs 第二档（2026-11-21 用户追加：
	// 「把 mini 也上架吧 定价格 flash 一样」）。
	//
	// ⚠️ 与 2.5 Flash **同价但不同物**：上游 model_id 不同
	//   （bytedance-seedance-v2-mini）、时长上界不同（mini 4–15s，flash 4–30s）。
	ModelElevenlabs20Mini = "el-seedance-2.0mini"
	// ModelElevenlabsGemini = "el-gemini-1.2flash"（Gemini Omni Flash 1.2，2026-11-21 上架）。
	//
	// ⚠️ 与 Seedance 两档**不是同一族**：上游 model_id = gemini-omni-1.2-flash，
	//   分辨率只有 360p / 720p（**没有 480p**），时长 3–15s，
	//   且**不支持** generate_audio / reference_audios / reference_videos
	//   （真机 /price 全部 422 extra_forbidden）。
	ModelElevenlabsGemini = "el-gemini-1.2flash"
	ModelCapcut20         = "cp-seedance-2.0"
	ModelCapcut20Fast     = "cp-seedance-2.0fast"
	ModelCapcut20Mini     = "cp-seedance-2.0mini"
	// ModelTikTokSymphony 是 TikTok Symphony（图生视频）的对外公开名。
	//
	// ⚠️ 公开名**不用 cp- 前缀**（那是 CapCut/剪映国际版的身份）：TikTok 是
	// 另一个站点、另一套账号池与风控身份，两个平台同名会造成归一表串台。
	// 官网模型下拉显示 "Video 1.5 Pro"，权益接口里叫 "Seedance 1.5"
	// （Worker 真机 2026-11-15 实测）。
	ModelTikTokSymphony = "tk-symphony-1.5pro"
	// ModelTiktok20Fast / ModelTiktok20 是 2026-11-22 上架的两档（定价见
	// constant/tiktok_family.go：fast ¥0.10/秒、标准 ¥0.22/秒）。
	//
	// ⚠️ 公开名用 **sd- 中性前缀**，不用 tk-/cp-/el-：模型 id 对用户可见，
	// 前缀不能透露渠道。与 1.5 Pro 的 `tk-symphony-1.5pro` 是三个独立商品
	// （官网下拉里是三个不同档位），**不做互为别名**。
	ModelTiktok20Fast = "sd-seedance-2.0fast"
	ModelTiktok20     = "sd-seedance-2.0"
	// ModelTikTokSeedream45 是 TikTok Creative Studio 图片生成（2026-12-28 上架）：
	// 官网 Image tab 的 Seedream 4.5 档。按张计费 ¥0.2/张，张数上限 4，仅文生图。
	ModelTikTokSeedream45 = "tk-seedream-4.5"

	// ModelHiggsfield25 是 2026-11-25 上架的 higgsfield Seedance 2.5（¥0.25/秒、
	// 分辨率固定 720p）。公开名单一来源在 constant/higgsfield_family.go。
	ModelHiggsfield25 = constant.Higgsfield25Model
	// tiktokUpstream20Fast / tiktokUpstream20 是发往 ArcReel 的上游模型名。
	// 必须与 1.5 Pro 的 `tiktok-symphony` **区分开** —— Worker 靠它决定在官网
	// 下拉里选哪一档；混用会导致「卖 2.0、跑 1.5 Pro」的错档交付。
	tiktokUpstream20Fast = "tiktok-seedance-2.0-fast"
	tiktokUpstream20     = "tiktok-seedance-2.0"
	// tiktokUpstreamModel 是发往 ArcReel 的上游模型名；ArcReel 侧 TikTok 按
	// **平台**记账（billing_model_id 固定 "tiktok-symphony"），所以它与公开名不同。
	tiktokUpstreamModel = "tiktok-symphony"
	// tiktokSeedreamUpstreamModel 是发往 ArcReel 的 TikTok 图片档位 id
	// （Worker 侧 src/platforms/tiktok/params.ts 的 tiktok-seedream-4-5 同口径）。
	tiktokSeedreamUpstreamModel = "tiktok-seedream-4-5"
	ModelImage                  = "Nano Banana Pro"
	ModelVideo                  = "gemini-web-video"
	ModelReverse                = "jimeng-video-reverse"
	// ModelSeedream50Flash 是**豆包官网**「图像生成」入口的默认模型
	// （2026-11-07 上架）。公开名**就是官网显示名**（用户口径：
	// 「命名就按照官网的命名用」），不做本地化改写。
	//
	// 上游真名 doubao-seedream-5-0-flash（Worker 侧白名单口径），
	// 按张计费 ¥0.2/张。
	ModelSeedream50Flash = "Seedream 5.0 Flash"
	// ModelSeedream45 是**dola 官网** /chat/create-image 的默认模型
	// （2026-11-07 上架）。公开名同样是官网显示名。
	//
	// 与 ModelSeedream50Flash 是**两个独立商品**：不同官网、不同上游、
	// 不同档位。官网显示名撞车不代表是同一个东西（Seedream 5.0 Flash
	// 与 Seedream 4.5 本就是不同版本的模型）。
	ModelSeedream45 = "Seedream 4.5"
	// 万相 wan2.7 免灵感值（2026-10-16 上架，老板定稿）：后缀用中文，
	// 与 dola/doubao 的公开名风格区分，避免和上游 dashscope 的 wan 系重名。
	ModelWan27I2V  = "wan2.7-图生"
	ModelWan27Edit = "wan2.7-编辑"
	// ModelWan3TeHui 是 Picsart 免费无限档 Wan 3.0（2026-10-24 上架，2026-10-25 改名）。
	//
	// 改名理由（老板 2026-10-25）：「无限」指**账号侧的无限合成权益**（不扣积分、
	// 不限条数），但对客户是**按次计费**，叫「无限」容易被理解成「免费无限调用」，
	// 咨询成本高。改用「特惠」——与 MegaAI 渠道的 `seedance2.5-特惠`
	// （relay/channel/task/megabyai/constants.go）同一套后缀风格。
	//
	// 与 MegaAI 渠道的 `wan-3.0`（付费满参版，按分辨率档计价）仍是**两个不同的商品**，
	// 名字只差后缀，不要合并、不要互相别名化。
	ModelWan3TeHui = "wan-3.0-特惠"
	// ModelWan3TeHuiLegacy 是改名前的公开名，**只保留可调用**、不进模型广场
	// （广场白名单见 model/pricing.go 的 isAllowedPricingModel）。
	//
	// 为什么留别名而不是硬切：本商品 2026-10-24 才上架，24 小时内可能已有接入方
	// 按旧名联调；断掉是不可逆的商务损失，而多一个 map 条目的成本几乎为零。
	// 清理条件：确认 30 天内无任何调用（`logs` 表按 model_name 统计）后，
	// 删掉本行 + modelSpecs 里对应条目 + 生产库 abilities 里的旧名即可。
	ModelWan3TeHuiLegacy = "wan-3.0-无限"
)

// 豆包官网档位真名：Worker 侧 DOM 点击目标（src/platforms/doubao/params.ts），
// 只出现在发往 ArcReel 的载荷里，不对客户端暴露。
const (
	doubaoUpstreamModel25 = "doubao-seedance-2-5-260628"
	// ⚠️ 2026-12-17 起 ModelDoubao25 的 UpstreamModel 已改指向 doubaoUpstreamModel25Flash
	// （用户口径：请求豆包 2.5 的模型全部切换为 2.5 Flash）；本常量只留给历史对照。
	doubaoUpstreamModel20Fast = "doubao-seedance-2-0-fast-260128"
	// doubaoUpstreamModel20 是 2.0 **标准版**真名，与 Fast 只差 `-fast` 后缀：
	// 归一必须精确匹配（前缀判定会把标准版错认成 Fast，客户按 0.25/秒 付费却跑低价档）。
	doubaoUpstreamModel20 = "doubao-seedance-2-0-260128"
	// doubaoUpstreamModel20Mini 是 2.0 **Mini** 真名（Worker 侧 DOUBAO_ALLOWED_MODELS
	// 与 ArcReel DOUBAO_VIDEO_MODELS 必须同时含它，否则会被归一回落成 Fast）。
	doubaoUpstreamModel20Mini = "doubao-seedance-2-0-mini-260615"
	// elevenlabsUpstreamModel25 是 ElevenLabs 主售档位的**上游名**。
	//
	// 公开名 `el-seedance-2.5` 与实际执行的档位**不是一个东西**：
	//   · 上游真名 `bytedance-seedance-v2.5-flash`（2.5 Flash，官网「2倍消耗」）；
	//   · 而 `el-seedance-2.5` 在 ArcReel/Worker 的归一表里对应 **2.5 本体**
	//     （`bytedance-seedance-v2.5`，「5倍消耗」）—— 不完全透传就等于让客户
	//     按 Flash 的价买到 5 倍消耗档，或者 ArcReel 直接 400（其别名表只收
	//     `el-seedance-2.5flash`）。
	// ⇒ 公开名「去 flash」只是商品名，翻译必须在这一层完成。
	elevenlabsUpstreamModel25 = "el-seedance-2.5flash"
	// doubaoUpstreamModel25Flash 是豆包官网 **Seedance 2.5 Flash** 真名
	// （官网档位 key `seedance_v2.5_flash`「旗舰高性价比视频 • 2倍消耗」）。
	// ⚠️ 与 2.5 只差 `-flash`：任何 Contains/前缀匹配都会串档。
	doubaoUpstreamModel25Flash = "doubao-seedance-2-5-flash-260628"
	// doubaoSeedreamUpstreamModel 是豆包官网图片档位 id（Worker 侧
	// src/platforms/doubao/params.ts 的 DOUBAO_ALLOWED_IMAGE_MODELS 同口径）。
	doubaoSeedreamUpstreamModel = "doubao-seedream-5-0-flash"
	// dolaSeedreamUpstreamModel 是 dola 官网图片档位 id（Worker 侧
	// src/platforms/dola/params.ts 的 DOLA_ALLOWED_IMAGE_MODELS 同口径）。
	dolaSeedreamUpstreamModel = "dola-seedream-4-5"
)

// picsartUpstreamModel 是 Picsart 官网 Wan 3.0 的档位 id（URL `?model=` 与内部
// payload 同名，见 cron_video_brach src/platforms/picsart/params.ts:108）。
// 公开名 `wan-3.0-特惠` 只在本表内存在，发往 ArcReel/Worker 的一律是它。
const picsartUpstreamModel = "wan-3.0-video"

// CapCut 官网档位真名（模型卡的 data-model-key，2026-11-13 只读侦察实测）。
//
// ⚠️ 对外公开名带 `cp-` 前缀（cp-seedance-2.0 / cp-seedance-2.0fast 等），
// 发往 ArcReel/Worker 的一律是这些真名。
const (
	capcutUpstreamModel25 = "seedance_2.5"
	// capcutUpstreamModel25Flash 是 2.5 Flash 档的官网档位真名（模型卡
	// data-model-key）。**不是** seedance_2.5 的变体，是另一个模型。
	capcutUpstreamModel25Flash = "seedance_2.5_flash"
	capcutUpstreamModel20      = "seedance_2.0"
	capcutUpstreamModel20Fast  = "seedance_2.0_fast"
	capcutUpstreamModel20Mini  = "seedance_2.0_mini"
)

// 任务形态：决定校验分支与建单载荷。
const (
	kindDolaVideo   = "dola_video"   // Seedance 2.0：时长固定 10 秒/比例/参考图白名单
	kindDola25Video = "dola25_video" // Seedance 2.5：固定 30 秒/720p/比例/参考图白名单
	kindDoubaoVideo = "doubao_video" // 豆包官网：时长原样透传（2.5 任意正整数/2.0 Fast 4–30）/比例七档（含 auto）/参考图
	kindVeoVideo    = "veo_video"    // 只有宽高比：官网无模型/时长/分辨率控件
	kindImage       = "image"        // 张数 + 宽高比 + 参考图
	kindReverse     = "reverse"      // 单视频入参，文本出参
	// kindSeedreamImage 是豆包系图片档位（2026-11-07 上架）：模型固定一档
	// （各平台的官网默认模型），比例八档（含「自动」），张数 1–10。
	//
	// 为什么与 kindImage 分开而不是复用：
	//   - 比例白名单**不同**（图片有 2:3 / 3:2、少了 21:9）；
	//   - 「未指定不编造」——图片比例缺省时必须留空（官网出厂「自动」），
	//     而 kindImage 沿用 Nano Banana Pro 的 16:9 缺省；
	//   - 模型是**平台决定的**（豆包 → Seedream 5.0 Flash、dola → Seedream 4.5），
	//     客户端不能指定模型。
	kindSeedreamImage = "seedream_image"
	// 万相两条 DOM 路线：上游模型同为 Wan2_7，分流全靠素材类型 ——
	// 图生带 reference_image；编辑带 reference_video（Worker 侧据
	// generationMode='edit' || !!referenceVideo 判定 isEditMode）。
	kindWanI2VVideo  = "wan_i2v_video"  // 图生：5–15 秒逐秒 / 720P-1080P / 参考图 ≤2 / 不收参考视频
	kindWanEditVideo = "wan_edit_video" // 编辑：主视频恰 1 个 / 参考图 ≤10 / 时长跟随
	// kindPicsartVideo 是 Picsart 官网 Wan 3.0（免费无限档）：固定 30 秒、
	// 分辨率 480P/720P、比例六档（含 adaptive）、参考图 ≤10、不收参考视频。
	kindPicsartVideo = "picsart_video"
	// kindCapcutVideo 是 CapCut（剪映国际版）Seedance 2.5 / 2.5 Flash /
	// 2.0 / 2.0 Fast / 2.0 Mini 五档视频：
	// 时长 4–30 秒（2.5 与 2.5 Flash）或 4–15 秒（其余档）、任意整数秒、
	// 分辨率只卖 480p / 720p、比例六档（**不含官网 "Fit" 自适应**）、
	// 参考图 ≤9 张、每次 1 张、不生成音频。
	//
	// ⚠️ 不复用 kindDolaVideo：dola 是 5–15 秒且按次，CapCut 区间与计价都不同。
	kindCapcutVideo = "capcut_video"
	// kindElevenlabsVideo 是 ElevenLabs Seedance 2.5 Flash（4–30 秒 / 480p+720p /
	// 按秒计价，720p ×2）。单独一个 kind：它的时长上界、分辨率集合、
	// 参考上限都与 CapCut 不同，复用会让两边的校验互相串。
	kindElevenlabsVideo = "elevenlabs_video"

	// kindTikTokVideo 是 TikTok Symphony（图生视频）视频：
	// 时长**只三档** 5 / 10 / 12 秒（官网原生下拉，单档 5s 是默认值）、
	// 比例**只有 9:16**（官网无比例控件，成片比例跟随参考图）、
	// 分辨率不可选（实测成片 720x1280 / 360x640）、参考图 ≤9 张、每次 1 张。
	//
	// ⚠️ 不复用 kindCapcutVideo：CapCut 是 4–30s / 六档比例 / 只卖 480p+720p，
	// 两者参数空间完全不同；静默回落会把 12s 做成 5s（用户付费档位被降级）。
	kindTikTokVideo = "tiktok_video"

	// kindHiggsfieldVideo 是 Higgsfield 视频（Seedance 2.5）：
	// 时长 4–30 秒逐秒、比例按官网白名单、**分辨率固定 720p**、
	// 参考素材支持图片/视频/音频（站点 accept 已含 video/* 与 audio/*）。
	kindHiggsfieldVideo = "higgsfield_video"

	// kindTikTokImage 是 TikTok Creative Studio 图片（tk-seedream-4.5）：
	// 只做文生图（无参考素材）、无比例/分辨率/时长控件、张数 1–4。
	// 不复用 kindSeedreamImage：豆包系允许比例（八档）与参考图，TikTok 图片两者都没有，
	// 复用会让「传了比例/参考图」的请求被静默放行。
	kindTikTokImage = "tiktok_image"
)

// 万相 wan2.7 免灵感值参数口径（与 Worker 侧 TONGYIWAN_UNLIMITED_VIDEO_PROFILE 同源：
// cron_video_brach src/platforms/tongyiwan/params.ts:101-107）。
// 时长 5–15 秒逐秒真跑（官网档位），分辨率两档；缺省 5 秒 / 720P。
const (
	wanMinDuration     = 5
	wanMaxDuration     = 15
	wanDefaultDuration = 5
	// 图生路线的参考图上限 2：万相官网通道的既有约束（RemoteTaskAdapter 同口径）。
	wanMaxI2VImages = 2
	// 编辑路线的参考图上限 10：对齐 MANWU_EDIT_VIDEO_PROFILE.maxReferenceImages。
	wanMaxEditImages = 10
	// wanUpstreamModel 是发往 ArcReel 的官网模型 id。公开名只在本表内存在，
	// Worker 侧 normalizeTongyiwanTaskOverrides 还会把它收敛成 Wan2_7（双保险）。
	wanUpstreamModel = "Wan2_7"
)

// wanAllowedResolutions 只认 720P/1080P（大小写不敏感，解析时统一转大写）。
var wanAllowedResolutions = map[string]bool{"720P": true, "1080P": true}

// ── Picsart 特惠档 Wan 3.0 口径（2026-10-24 老板定稿，2026-10-25 改名 + 统一价）──
//
// 与 Worker 侧 src/platforms/picsart/params.ts 的官网档位同源，但**收窄**：
//   - 时长固定 30 秒（官网还有 auto/5/10/15，本商品只卖 30 秒）；
//   - 分辨率只开 480P/720P（1080P 官网有，但 30 秒 1080P 出片更慢且没溢价）；
//     两档不同价：480P ¥1.50、720P ¥2.00。ModelPrice 配**最低档 480P** 的 ¥1.50，
//     这样模型广场徽标显示「¥1.50 / 请求」；720P 由 EstimateBilling 的 size 倍率
//     乘回 ¥2.00（见 picsart720PSizeRatio）。
//   - 比例六档，含官网默认的 adaptive，**没有 21:9**（Wan 3.0 官网不支持）。
//
// 非法值一律 400，不静默回落 —— 客户以为买的是 10 秒、我们交付 30 秒，
// 或者以为 1080P、实际 720P，都是错交付。
const (
	picsartFixedDuration      = 30
	picsartDefaultResolution  = "720P"
	picsartMaxReferenceImages = 10
	// picsart720PSizeRatio 是 720P 相对 480P 基准价的倍率。
	//
	// 对外价（老板 2026-10-25 定稿）：480P ¥1.50/次、720P ¥2.00/次。
	// ModelPrice 只能配一个数，且模型广场徽标直接显示它 —— 所以配**最低档**
	// 480P 的 ¥1.50，720P 用本倍率乘回 ¥2.00：
	//   1.333… = 2.00 / 1.50
	// ⚠️ 改价时 ModelPrice['wan-3.0-特惠'] 与本倍率必须同时改，否则两档价会错位
	//    （测试 TestPicsartUnlimited720PRatioMatchesPriceList 锁住了这层关系）。
	picsart720PSizeRatio = 2.0 / 1.5
)

var picsartAllowedResolutions = map[string]bool{"480P": true, "720P": true}

var picsartAllowedRatios = map[string]bool{
	"adaptive": true,
	"16:9":     true,
	"9:16":     true,
	"1:1":      true,
	"4:3":      true,
	"3:4":      true,
}

type modelSpec struct {
	PlatformID string
	OutputMode string
	Kind       string
	// UpstreamModel：发往 ArcReel 的上游模型名；空 = 与公开名一致。豆包公开短名
	// ≠ 官网档位真名，翻译在这一层做（ArcReel/Worker 两侧白名单仍是真名）。
	UpstreamModel string
}

var modelSpecs = map[string]modelSpec{
	ModelDola:          {PlatformID: PlatformID, OutputMode: OutputModeVideo, Kind: kindDolaVideo},
	ModelDola25:        {PlatformID: PlatformID, OutputMode: OutputModeVideo, Kind: kindDola25Video},
	ModelDoubao25:      {PlatformID: PlatformIDDoubao, OutputMode: OutputModeVideo, Kind: kindDoubaoVideo, UpstreamModel: doubaoUpstreamModel25Flash},
	ModelDoubao20Fast:  {PlatformID: PlatformIDDoubao, OutputMode: OutputModeVideo, Kind: kindDoubaoVideo, UpstreamModel: doubaoUpstreamModel20Fast},
	ModelDoubao20:      {PlatformID: PlatformIDDoubao, OutputMode: OutputModeVideo, Kind: kindDoubaoVideo, UpstreamModel: doubaoUpstreamModel20},
	ModelDoubao20Mini:  {PlatformID: PlatformIDDoubao, OutputMode: OutputModeVideo, Kind: kindDoubaoVideo, UpstreamModel: doubaoUpstreamModel20Mini},
	ModelDoubao25Flash: {PlatformID: PlatformIDDoubao, OutputMode: OutputModeVideo, Kind: kindDoubaoVideo, UpstreamModel: doubaoUpstreamModel25Flash},
	ModelVideo:         {PlatformID: PlatformIDGemini, OutputMode: OutputModeVideo, Kind: kindVeoVideo},
	ModelImage:         {PlatformID: PlatformIDImage, OutputMode: OutputModeImage, Kind: kindImage},
	ModelReverse:       {PlatformID: PlatformIDJimeng, OutputMode: OutputModeText, Kind: kindReverse},
	// 万相两个模型共用 tongyiwan 平台，差异在 Kind（→ 校验分支 / DOM 路线）。
	ModelWan27I2V:  {PlatformID: PlatformIDTongyiwan, OutputMode: OutputModeVideo, Kind: kindWanI2VVideo},
	ModelWan27Edit: {PlatformID: PlatformIDTongyiwan, OutputMode: OutputModeVideo, Kind: kindWanEditVideo},
	// Picsart 免费无限档 Wan 3.0（2026-10-24 上架，2026-10-25 改名「特惠」）：
	// 公开名 → 官网档位 id 的翻译在这一层做，ArcReel/Worker 两侧白名单仍是官网真名。
	ModelWan3TeHui: {PlatformID: PlatformIDPicsart, OutputMode: OutputModeVideo, Kind: kindPicsartVideo, UpstreamModel: picsartUpstreamModel},
	// 改名前的公开名，同一条 spec：只保可调用，不进广场（见 ModelWan3TeHuiLegacy 注释）。
	ModelWan3TeHuiLegacy: {PlatformID: PlatformIDPicsart, OutputMode: OutputModeVideo, Kind: kindPicsartVideo, UpstreamModel: picsartUpstreamModel},
	// 豆包系图片两个模型（2026-11-07 上架）：公开名 = 官网显示名，
	// 上游模型名 = 官网档位 id（Worker 侧白名单按它归一）。
	//
	// ⚠️ 两个模型**不是别名**：平台不同（doubao / dola）、档位不同
	// （5.0 Flash / 4.5）、上游模型 id 不同。别把它们合并成一条 spec。
	ModelSeedream50Flash: {PlatformID: PlatformIDDoubao, OutputMode: OutputModeImage, Kind: kindSeedreamImage, UpstreamModel: doubaoSeedreamUpstreamModel},
	ModelSeedream45:      {PlatformID: PlatformID, OutputMode: OutputModeImage, Kind: kindSeedreamImage, UpstreamModel: dolaSeedreamUpstreamModel},
	// CapCut（剪映国际版）五个模型（2026-11-13 接入，同日扩到 5 档）：
	// 公开名 → 官网档位真名的翻译在这一层做，ArcReel/Worker 两侧白名单仍是真名。
	//
	// 计价：五档**统一按秒**（EstimateBilling 返回 seconds 倍率），720p 再乘 size 倍率。
	// ElevenLabs（2026-11-21 上架，只一档）：公开名 = 上游真名，故不设 UpstreamModel。
	// 计价：按秒（EstimateBilling 给 seconds 倍率），720p 再乘 size 倍率 2.0。
	ModelElevenlabs25:     {PlatformID: PlatformIDElevenlabs, OutputMode: OutputModeVideo, Kind: kindElevenlabsVideo, UpstreamModel: elevenlabsUpstreamModel25},
	ModelElevenlabs20Mini: {PlatformID: PlatformIDElevenlabs, OutputMode: OutputModeVideo, Kind: kindElevenlabsVideo},
	ModelElevenlabsGemini: {PlatformID: PlatformIDElevenlabs, OutputMode: OutputModeVideo, Kind: kindElevenlabsVideo},
	ModelCapcut25:         {PlatformID: PlatformIDCapcut, OutputMode: OutputModeVideo, Kind: kindCapcutVideo, UpstreamModel: capcutUpstreamModel25},
	ModelCapcut25Flash:    {PlatformID: PlatformIDCapcut, OutputMode: OutputModeVideo, Kind: kindCapcutVideo, UpstreamModel: capcutUpstreamModel25Flash},
	ModelCapcut20:         {PlatformID: PlatformIDCapcut, OutputMode: OutputModeVideo, Kind: kindCapcutVideo, UpstreamModel: capcutUpstreamModel20},
	ModelCapcut20Fast:     {PlatformID: PlatformIDCapcut, OutputMode: OutputModeVideo, Kind: kindCapcutVideo, UpstreamModel: capcutUpstreamModel20Fast},
	ModelCapcut20Mini:     {PlatformID: PlatformIDCapcut, OutputMode: OutputModeVideo, Kind: kindCapcutVideo, UpstreamModel: capcutUpstreamModel20Mini},
	ModelTikTokSymphony:   {PlatformID: PlatformIDTiktok, OutputMode: OutputModeVideo, Kind: kindTikTokVideo, UpstreamModel: tiktokUpstreamModel},
	ModelTiktok20Fast:     {PlatformID: PlatformIDTiktok, OutputMode: OutputModeVideo, Kind: kindTikTokVideo, UpstreamModel: tiktokUpstream20Fast},
	ModelTiktok20:         {PlatformID: PlatformIDTiktok, OutputMode: OutputModeVideo, Kind: kindTikTokVideo, UpstreamModel: tiktokUpstream20},
	ModelTikTokSeedream45: {PlatformID: PlatformIDTiktok, OutputMode: OutputModeImage, Kind: kindTikTokImage, UpstreamModel: tiktokSeedreamUpstreamModel},
	ModelHiggsfield25:     {PlatformID: PlatformIDHiggsfield, OutputMode: OutputModeVideo, Kind: kindHiggsfieldVideo, UpstreamModel: "seedance-2.5"},
}

// capcutOfficialToPublic 是「官网档位真名 → 对外公开名」的**反向**映射
// （与 Worker 侧 src/platforms/capcut/params.ts 的 CAPCUT_OFFICIAL_TO_PUBLIC 同口径）。
//
// 正向（公开名 → 真名）在 modelSpecs 的 UpstreamModel 字段里；这张表只管反向：
// 上游回执 / 日志里出现真名时，要能归一回公开名，不能把官网档位 id 泄给客户。
//
// ⚠️ 键是**真名**，值是**公开名**，一一对应、不可合并：2.5 Flash 的真名
// seedance_2.5_flash 与 2.5 的 seedance_2.5 是两个不同模型的 id，
// 归一时不能互相顶替。
var capcutOfficialToPublic = map[string]string{
	capcutUpstreamModel25:      ModelCapcut25,
	capcutUpstreamModel25Flash: ModelCapcut25Flash,
	capcutUpstreamModel20:      ModelCapcut20,
	capcutUpstreamModel20Fast:  ModelCapcut20Fast,
	capcutUpstreamModel20Mini:  ModelCapcut20Mini,
}

// capcutPublicNameFor 把官网档位真名归一回对外公开名；未知真名原样返回
// （不编造，也不静默变成别的档位）。
func capcutPublicNameFor(upstreamModel string) string {
	if name, ok := capcutOfficialToPublic[upstreamModel]; ok {
		return name
	}
	return upstreamModel
}

// SpecFor 返回模型路由；未知模型返回 false。调用方必须先拒绝，不能默认落到 dola
// （那会让 Veo 请求被当成 dola 提交，上游跑错平台还要用户付两次钱）。
func SpecFor(model string) (modelSpec, bool) {
	spec, ok := modelSpecs[strings.TrimSpace(model)]
	return spec, ok
}

// ModelList 返回本渠道支持的全部模型名（有序，供错误提示与 GetModelList 共用）。
func ModelList() []string {
	names := make([]string, 0, len(modelSpecs))
	for name := range modelSpecs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Seedance 2.0 系时长口径（2026-10-10 用户定稿，两端同口径；2026-10-24 曾把 dola
// 收窄为固定 10 秒，2026-10-26 按用户要求恢复为 5–15 秒区间）：
// 对外均按 **5–15 秒区间**受理，区间内任意整数秒都放行且**原样透传、不吸附**；
// 区间外（含 30s）400。缺省 15 秒。
//
//   - dola（seedance-2.0）：**任意值真跑**——区间内原样透传。依据：Worker
//     durationHack 真机实证官网后端接受任意值（7 秒提交成片 ffprobe 实测
//     7.10 秒），且 dola 不点时长 UI、目标值全靠请求体改写下发。
//   - 豆包（seedance-2-0-fast，2026-10-12 跟进）：与 dola 同口径透传——Worker
//     侧豆包 durationHack（请求体改写）兜底，非档位值跳过 UI、提交前武装
//     钩子 + 硬闸门拒单，不会静默回落错误时长。
const (
	seedance20MinDuration = 5
	seedance20MaxDuration = 15
)

// validateSeedance20Duration 校验 Seedance 2.0 系（dola / 豆包 2.0 Fast 共用）
// 单字段的 5–15 秒区间口径：区间内任意整数秒**原样透传**（任意秒真跑，不吸附），
// 区间外报错。与 ArcReel `_doubao20_duration_or_default`/`_dola20_duration_or_default`
// 及 Worker 侧 normalizeDoubaoDuration/normalizeDolaDuration 同边界。
func validateSeedance20Duration(field string, value int, model string) (int, error) {
	if value < seedance20MinDuration || value > seedance20MaxDuration {
		return 0, fmt.Errorf("%s must be between 5 and 15 for %s, got %d", field, model, value)
	}
	return value, nil
}

var allowedRatios = map[string]bool{
	"16:9": true,
	"9:16": true,
	"1:1":  true,
	"4:3":  true,
	"3:4":  true,
	"21:9": true,
}

// 豆包官网参数白名单（与 Worker 侧 cron_video_brach
// src/platforms/doubao/params.ts 同口径，2026-11-09 用户口径更新）：
//   - 时长：2.5 **任意正整数秒原样透传、不设上限**（new-api 传多少秒就下发
//     多少秒，禁止吸附/回落改写）；2.5 Flash 与 2.0 标准版为 4–15 秒；
//     2.0 Fast 官网 4–30 秒，但**对外只卖 4–15 秒**（见 doubao20FastMaxDuration）；
//   - 比例七档，含官网出厂默认档 `auto`（「自动 · 10s」）；
//   - 比例「未指定不编造」：豆包未指定时保持官网当前状态（App 侧
//     resolveDoubaoRatioLabel 空 → null 纪律），不强补 16:9。
const (
	// doubao20FastMinDuration = 4、doubao20FastMaxDuration = 15：
	// **对外商品口径**（2026-12-22 用户口径「支持4-15秒」）。
	// 官网 Fast 本身仍支持 4–30 秒，但那 16–30 段已不再对外售卖：超范围在
	// 本层 400，绝不静默截到 15 秒交给官网（客户按 30 秒下单、拿到 15 秒片子）。
	doubao20FastMinDuration = 4
	doubao20FastMaxDuration = 15
	// doubao20MinDuration / MaxDuration：Seedance 2.0 **标准版** 只到 15 秒
	// （用户 2026-11-22 口径「这个 2.0 模型只支持 4-15 秒」）。
	// ⚠️ 与 Fast 的 4–30 是两档，不要合并常量。
	doubao20MinDuration = 4
	doubao20MaxDuration = 15
	// doubao25FlashMinDuration / MaxDuration：Seedance 2.5 Flash **4–30 秒**
	// （2026-11-23 用户口径「支持 4-30 秒」，与 2.0 Fast 同区间）。
	// ⚠️ 与 2.5 本体的「任意正整数秒」是两档，也不要与 2.0 标准版的 4–15 合并。
	doubao25FlashMinDuration = 4
	doubao25FlashMaxDuration = 30
)

// validateDoubao20FastDuration 校验豆包 2.0 Fast 的**对外**时长区间（4–15 秒）：
// 区间内任意整数秒**原样透传**，区间外报错。
// ⚠️ 与 dola 的 `validateSeedance20Duration`（5–15）刻意分开；
// 与官网的 4–30 也刻意分开（2026-12-22 起只卖 4–15，见常量注释）。
func validateDoubao20FastDuration(field string, value int, model string) (int, error) {
	if value < doubao20FastMinDuration || value > doubao20FastMaxDuration {
		return 0, fmt.Errorf("%s must be between 4 and 30 for %s, got %d", field, model, value)
	}
	return value, nil
}

var allowedDoubaoRatios = map[string]bool{
	"auto": true,
	"3:4":  true,
	"4:3":  true,
	"9:16": true,
	"16:9": true,
	"1:1":  true,
	"21:9": true,
}

// 豆包系**图片**比例白名单（2026-11-07 真机探针，与 Worker 侧
// cron_video_brach src/platforms/doubao/params.ts 的
// DOUBAO_IMAGE_ASPECT_RATIOS / src/platforms/dola/params.ts 的
// DOLA_IMAGE_ASPECT_RATIOS 同口径）。
//
// ⚠️ 与**视频**比例档位**不同**：图片多了 2:3 / 3:2、少了 21:9。
// 用视频白名单校验图片比例会误杀 2:3 / 3:2（官网确实有这两档）。
//
// 值用**官网文案**（「自动」），不是 fiber 的 'auto'：
// Worker 侧写控件时按 label/value 两侧都试，label 是官网文案。
var allowedSeedreamImageRatios = map[string]bool{
	"自动":   true,
	"9:16": true,
	"2:3":  true,
	"3:4":  true,
	"1:1":  true,
	"4:3":  true,
	"3:2":  true,
	"16:9": true,
}

// ============================
// Request / Response structures
// ============================

// clientRequest 是厂商侧请求体。seconds/duration/input_reference/images 等用
// json.RawMessage 承接，以便宽容解析数字/字符串、单值/数组等别名形态。
type clientRequest struct {
	Model       string          `json:"model"`
	Prompt      string          `json:"prompt"`
	Seconds     json.RawMessage `json:"seconds"`
	Duration    json.RawMessage `json:"duration"`
	Size        string          `json:"size"`
	Ratio       string          `json:"ratio"`
	AspectRatio string          `json:"aspect_ratio"`
	Resolution  string          `json:"resolution"`
	// Metadata 是客户端传比例的**站内已验证路径**（metadata.ratio / metadata.aspect_ratio）。
	//
	// 2026-11-10 审查发现：原来 clientRequest **没有这个字段**，
	// resolveRatio 只读 size → ratio → aspect_ratio，
	// 于是客户端用 metadata.ratio = "9:16" 时比例被**完全丢弃** → 落默认 16:9。
	// 其他 7 个适配器早已支持 metadata，只有这里漏了 —— 口径漂移的又一处证据。
	Metadata       map[string]any  `json:"metadata"`
	InputReference json.RawMessage `json:"input_reference"`
	Images         json.RawMessage `json:"images"`
	// 参考图别名字段（2026-10-22 丢图事故）：第三方客户端用的字段名五花八门，
	// 白名单只认 input_reference / images 时，别名会被**静默丢弃** → 建单不带图
	// → 官网回「参考资源 图 1（老年）当前不存在」，额度照烧。
	// 这里把常见别名一并承接（见 referenceImageFields）。
	Image           json.RawMessage `json:"image"`
	ImageURL        json.RawMessage `json:"image_url"`
	ImageURLs       json.RawMessage `json:"image_urls"`
	ReferenceImage  json.RawMessage `json:"reference_image"`
	ReferenceImages json.RawMessage `json:"reference_images"`
	InputImages     json.RawMessage `json:"input_images"`
	// camelCase 变体：Go 的 encoding/json 匹配 json tag 时**忽略大小写但不忽略下划线**
	// ——「referenceImages」匹配不上 tag「reference_images」。而 JS/TS 生态的客户端
	// 默认就发 camelCase，不单列就是又一次静默丢图（2026-10-22 丢图事故的同类变种）。
	InputReferenceCamelCase  json.RawMessage `json:"inputReference"`
	ImageURLCamelCase        json.RawMessage `json:"imageUrl"`
	ImageURLsCamelCase       json.RawMessage `json:"imageUrls"`
	ReferenceImageCamelCase  json.RawMessage `json:"referenceImage"`
	ReferenceImagesCamelCase json.RawMessage `json:"referenceImages"`
	InputImagesCamelCase     json.RawMessage `json:"inputImages"`
	Videos                   json.RawMessage `json:"videos"`
	Video                    json.RawMessage `json:"video"`
	// ── 参考音频（2026-11-14，CapCut 用户口径）──
	//
	// CapCut 官网素材口 accept 含 audio（"image/*,video/*,audio/*,.mp3,.wav"），
	// 多模态参考模式下官网能接音视频参考 —— 但**我们的交付链只处理图片**。
	//
	// 用户口径（2026-11-14 明确）：
	//   - new-api 侧**要写支持图片和音频，不支持视频**；
	//   - 收到音频参数后**静默丢掉**：参数要被接受（不能 400），
	//     但**不能下发给下游**（ArcReel / Worker 感知不到音频存在）。
	//
	// ⚠️ 为什么「静默丢」是安全的：音频参考在 CapCut 这条链路里只是**辅助参考**，
	//   官网在多模态参考模式下本来就不生成音频（面板「生成音频」开关我们显式关闭），
	//   且**按秒计价与素材无关** → 丢音频不会让交付物偏离客户预期、账单也不变。
	//   但静默丢必须配上可追溯日志（见 capcut 素材审计日志）：
	//   没有日志的静默丢与「丢图事故」同型 —— 客户以为传了、我们以为没传，事后无法对账。
	//
	// ⚠️ 为什么「视频」要显式拒而音频不拒：视频参考会影响成片的**内容**
	//（动作/主体迁移），悄悄丢掉 = 客户按带视频下单却拿到纯文生视频（错交付 + 错账）。
	Audios json.RawMessage `json:"audios"`
	Audio  json.RawMessage `json:"audio"`
	// Media 是结构化素材数组（与有赞 / 万相链路的 media 形状一致）：
	//   [{"type": "reference_image" | "reference_video" | "reference_audio", "url": "..."}]
	// ⚠️ CapCut 的参考图**不走**这个字段（走顶层别名那 14 个），
	// 但**参考视频 / 参考音频**在 media 里也必须被识别 ——
	// 客户端把音视频塞进 media 是最常见的形态。
	Media          json.RawMessage `json:"media"`
	N              json.RawMessage `json:"n"`
	Count          json.RawMessage `json:"count"`
	IdempotencyKey string          `json:"idempotency_key"`
}

// normalizedRequest 是校验通过后缓存在 gin.Context 中的规范化请求，
// 供 EstimateBilling / BuildRequestBody 复用（避免重复解析与二次校验）。
type normalizedRequest struct {
	Model      string
	Kind       string
	Prompt     string
	Duration   int
	Ratio      string
	Resolution string
	Count      int
	Images     []string
	Videos     []string
	// Audios 是参考音频 URL（2026-11-15 起不再丢弃）。
	//
	// ⚠️ 音频**不参与计费**（EstimateBilling 不读这个字段）：它只是内容参考，
	// 官网上游对 input_audio 不按秒收费。写进 EstimateBilling 就是多收钱。
	Audios         []string
	IdempotencyKey string
	// ReferenceSource 记录参考图来自哪个请求字段（可观测性）。
	//
	// 2026-10-22 丢图事故排查时最大的盲区就是「客户端到底传了什么字段名」：
	// new-api 不留存原始请求体（logs.other 只有 request_path/model_price），
	// 现场无法证明 threeFatAi 传的是 images 还是别的名字。这一行是补盲区的锚点。
	ReferenceSource string
	// ReferenceCount 是实际解析出的参考图张数（与 ReferenceSource 一起进日志）。
	ReferenceCount int
}

// submitRequest 是 ArcReel 建单载荷。视频走 videoParams、图片走 imageParams、
// 反解两者都不带（ArcReel 对 outputMode=prompt 要求 inputs 恰好 1 个参考视频）。
type submitRequest struct {
	PlatformId     string       `json:"platformId"`
	OutputMode     string       `json:"outputMode"`
	Prompt         string       `json:"prompt"`
	VideoParams    *videoParams `json:"videoParams,omitempty"`
	ImageParams    *imageParams `json:"imageParams,omitempty"`
	Inputs         []jobInput   `json:"inputs,omitempty"`
	IdempotencyKey string       `json:"idempotencyKey"`
}

type videoParams struct {
	Model      string `json:"model,omitempty"`
	Ratio      string `json:"ratio"`
	Duration   *int   `json:"duration,omitempty"`
	Resolution string `json:"resolution,omitempty"`
	// GenerationMode='edit' 让 ArcReel/Worker 明确走视频编辑链路。万相编辑模型专用；
	// 图生模型不带该字段。Worker 侧 RemoteTaskAdapter 同时按 reference_video 判定，
	// 故这是显式双保险，不是唯一开关。
	GenerationMode string `json:"generationMode,omitempty"`
}

type imageParams struct {
	// ImageModel 是官网档位 id（如 doubao-seedream-5-0-flash）。
	// 仅豆包系图片（kindSeedreamImage）使用：模型由**平台**决定，
	// Worker 侧按白名单归一成官网显示名去点控件。
	//
	// ⚠️ 键名与 ArcReel 内部键（`imageModel`）一致 —— 三仓同名，避免
	// 「发出去叫 model、收到叫 imageModel」这种静默丢参。
	// Nano Banana Pro（kindImage）不传 —— 那个模型由 ArcReel 服务端决定。
	ImageModel string `json:"imageModel,omitempty"`
	// AspectRatio 是官网比例文案（图片档位用「自动」，不是 fiber 的 'auto'）。
	// 空串 = 未指定，键本身也会被 omitempty 省略（不下发 = 不改官网当前档）。
	AspectRatio string `json:"aspectRatio,omitempty"`
	Count       int    `json:"count"`
}

type jobInput struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// submitResponse 是 ArcReel 建单响应，宽容解析 jobId / id 两种字段名。
type submitResponse struct {
	JobID  string `json:"jobId"`
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

// jobResponse 是 ArcReel 轮询响应，宽容解析 sourceUrl / source_url。
// ResultPrompt 是 outputMode=prompt（视频反解）的文本结果。
type jobResponse struct {
	JobID         string `json:"jobId"`
	Status        string `json:"status"`
	SourceURL     string `json:"sourceUrl"`
	SourceURLAlt  string `json:"source_url"`
	ResultPrompt  string `json:"resultPrompt"`
	ResultPrompt2 string `json:"result_prompt"`
	Error         string `json:"error"`
	// ErrorCode / ErrorDiagnostic：2026-10-18 ArcReel 的失败原因对内/对外拆分。
	//   Error           = 对外文案（官网拒绝类 = 官网原话原样），**给客户**；
	//   ErrorDiagnostic = Worker 上报的内部诊断原文（含 free-mode-guard / params-ok
	//                     等内部符号），**只进日志，绝不下发客户**；
	//   ErrorCode       = 稳定机器码（content_rejected / quota_exhausted / …）。
	// 老版本 ArcReel 不带后两个字段 → 空串，走既有回落，行为不变。
	ErrorCode       string `json:"errorCode"`
	ErrorDiagnostic string `json:"errorDiagnostic"`
	CreatedAt       string `json:"createdAt"`
	UpdatedAt       string `json:"updatedAt"`
}

func (r jobResponse) resultURL() string {
	return firstNonEmpty(r.SourceURL, r.SourceURLAlt)
}

func (r jobResponse) resultText() string {
	return firstNonEmpty(r.ResultPrompt, r.ResultPrompt2)
}

// ============================
// Adaptor implementation
// ============================

type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	if info == nil {
		return
	}
	a.ChannelType = info.ChannelType
	a.baseURL = info.ChannelBaseUrl
	a.apiKey = info.ApiKey
	if strings.TrimSpace(a.baseURL) == "" {
		a.baseURL = baseURLDefault
	}
}

// ValidateRequestAndSetAction 解析厂商请求，按模型形态分派校验。
// 注意：ArcReel 只接受 http(s) 参考素材 URL，不支持 multipart 文件上传，
// 因此不走 ValidateBasicTaskRequest 的共享解析（其 seconds 字段仅支持字符串形态）。
func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	// 反解的天然入参是本地 mp4，客户端很容易直接 multipart 上传。先把这种请求挡在
	// 入口给出可读原因，而不是让 JSON 解析报一个语法错误。
	if strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data") {
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("%s", reasonDirectUploadUnsupported),
			"invalid_input_reference",
			http.StatusBadRequest,
		)
	}

	var req clientRequest
	if err := common.UnmarshalBodyReusable(c, &req); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}

	// Nim 视频族已上架展示，但尚未开放：在**入口校验**阶段就拒绝，
	// 不转发到 ArcReel/Worker，因此不会预扣额度、也不会产生真实生成。
	// 定价确认后删除本分支再接入正式计价。
	if constant.IsNimFamily(req.Model) {
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("%s", constant.NimComingSoonMessage),
			"model_coming_soon",
			http.StatusBadRequest,
		)
	}
	// Oraku 视频族已上架展示，但尚未开放（理由同 Nim：真机受理/归属未标定，
	// 且除 H3 Max 外官网档位都需套餐）。入口拒绝，不转发、不预扣。
	if constant.IsOrakuFamily(req.Model) {
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("%s", constant.OrakuComingSoonMessage),
			"model_coming_soon",
			http.StatusBadRequest,
		)
	}

	spec, ok := SpecFor(req.Model)
	if !ok {
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("model must be one of %s, got %q", strings.Join(ModelList(), ", "), strings.TrimSpace(req.Model)),
			"invalid_model",
			http.StatusBadRequest,
		)
	}

	// 把请求写回 context，让 controller 的提交快照能拿到参数。
	//
	// 2026-11-10 真机验证发现的既有缺陷：manwu 走自己的
	// ValidateRequestAndSetAction（不经过 ValidateBasicTaskRequest），
	// 于是 context 里**没有 "task_request"** ——
	// controller/task_log.go 的 relaycommon.GetTaskRequest 恒返回
	// "request not found in context"，所有 manwu 任务的比例/时长/素材
	// 在快照里**全部丢失**，事后完全无法追责。
	//
	// 比例修复后如果快照仍记不到比例，等于「修好了但没法证明修好了」。
	//
	// ⚠️ 这里存的是**原始客户端请求**（未经归一化），不是 normalizedRequest ——
	// 快照要回答的是「客户端到底传了什么」，而不是「我们最终下发了什么」。
	relaycommon.StoreTaskRequest(c, info, constant.TaskActionGenerate, relaycommon.TaskSubmitReq{
		Model:       req.Model,
		Prompt:      req.Prompt,
		Size:        req.Size,
		Ratio:       req.Ratio,
		AspectRatio: req.AspectRatio,
		Resolution:  req.Resolution,
		Metadata:    req.Metadata,
		Seed:        nil,
	})

	// 幂等键口径：客户端显式传入则原样用（每次重试天然相同）；否则从 gin context
	// 取本请求缓存的 key，没有才生成新的并缓存 —— 保证重试复用同一个 key，让
	// ArcReel 的 (user_id, idempotency_key) 唯一索引 + 幂等重放真正生效。
	idemKey := req.IdempotencyKey
	if idemKey == "" {
		idemKey = c.GetString(CtxKeyManwuIdempotencyKey)
		if idemKey == "" {
			idemKey = idempotencyKeyPrefix + common.GetUUID()
		}
		c.Set(CtxKeyManwuIdempotencyKey, idemKey)
	}
	// 标记提交幂等：controller 的 shouldRetryTaskRelay 据此对 408/504/524 放行重试。
	c.Set(CtxKeyTaskSubmitIdempotent, true)

	norm := &normalizedRequest{
		Model:          strings.TrimSpace(req.Model),
		Kind:           spec.Kind,
		IdempotencyKey: idemKey,
	}

	if spec.Kind == kindReverse {
		// 反解建单允许空 prompt（ArcReel 对 outputMode=prompt 不要求 prompt）；
		// 带 prompt 也照传，当作给即梦助手的附加指令。
		norm.Prompt = strings.TrimSpace(req.Prompt)
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		videos, err := resolveVideos(req)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_input_reference", http.StatusBadRequest)
		}
		norm.Videos = videos
		c.Set(normalizedRequestKey, norm)
		info.Action = constant.TaskActionGenerate
		return nil
	}

	// 其余形态（图片 / 两路视频）prompt 必填。
	norm.Prompt = strings.TrimSpace(req.Prompt)
	if norm.Prompt == "" {
		return service.TaskErrorWrapperLocal(fmt.Errorf("prompt is required"), "invalid_request", http.StatusBadRequest)
	}

	// 豆包的比例在 kindDoubaoVideo 分支自行解析：官网含 auto 档且「未指定不编造」
	// （空 → 保持官网当前状态），与 dola「缺省补 16:9」口径不同，公共段不适用。
	// Picsart 同理：官网默认档是 adaptive（跟随输入图比例），缺省不能补成 16:9。
	// 豆包系图片（kindSeedreamImage）同理：官网图片模式出厂档是「自动」，
	// 未指定时必须留空 —— 补 16:9 等于把「用户没选」变成一次静默的参数改写。
	if spec.Kind != kindDoubaoVideo && spec.Kind != kindPicsartVideo && spec.Kind != kindSeedreamImage && spec.Kind != kindTikTokVideo && spec.Kind != kindTikTokImage && spec.Kind != kindHiggsfieldVideo {
		ratio, err := resolveRatio(req)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_ratio", http.StatusBadRequest)
		}
		norm.Ratio = ratio
	}

	// 参考图上限**按 kind 分档**：CapCut 是 30 张（用户口径 2026-11-14），
	// 其余链路沿用全局 10 张。不分档的话 11 张以上的 CapCut 请求会在**这里**
	// 被拒 —— 走不到 CapCut 分支，报错文案也指向错误的理由。
	referenceImageLimit := maxReferenceImages
	if spec.Kind == kindCapcutVideo {
		referenceImageLimit = capcutMaxReferenceImages
	}
	if spec.Kind == kindElevenlabsVideo {
		// ElevenLabs 上限按模型分档（2.5 系 30 / 2.0 mini 9），与 Worker 同口径。
		// 漏这一段 = 2.5 档的 11~30 张被全局 10 张误拒（2026-11-26 事故）。
		referenceImageLimit = elevenlabsReferenceImageLimit(req.Model)
	}
	if spec.Kind == kindDoubaoVideo && (req.Model == ModelDoubao20Mini || req.Model == ModelDoubao20Fast || req.Model == ModelDoubao20) {
		// 2.0 Mini / 2.0 Fast / **2.0 标准版** 上游参考图上限 9 张（官网 Video 档同口径）；
		// 默认 10 张会让第 10 张在 Worker/官网侧被静默丢弃。
		//
		// 两档还有第二层理由：兜底目标（seedance-2.0-fast-m1 / seedance-2.0-m1）都只收 9 张，
		// 放宽到这里等于让「豆包失败、改发 m1」的单在兜底轮必输。
		//
		// ⚠️ 2026-12-23 补上标准版：标准版自从有了 m1 兜底（581b97bda）就一直在
		// 这一档之外，10 张的单在豆包侧被静默丢图、在兜底轮又被 m1 本地 400。
		referenceImageLimit = tiktokMaxReferenceImages
	}
	if spec.Kind == kindTikTokVideo {
		// 官网 Video 档收 9 张（"maximum of 9 images"，2026-11-22 真机取证）；
		// 超出会被官网静默丢弃，用户会以为全部素材都参与了生成 → 显式拒绝。
		referenceImageLimit = tiktokMaxReferenceImages
		// 参考视频/音频也走 input_reference（客户端习惯把素材都塞这个字段）。
		// 必须在**图片解析之前**按后缀拆出去，否则 mp4 会被当成 reference_image
		// 传给下游（Worker 拿它去进图片槽 → 官网静默丢弃 / 上传失败）。
		splitTiktokAvReferences(&req)
	}
	images, referenceSource, err := resolveReferenceImagesWithLimit(req, referenceImageLimit)
	if err != nil {
		return rejectReferenceRequest(c, req.Model, err)
	}
	norm.Images = images
	// TikTok 的参考视频/音频在上面已从 input_reference 拆到 req.Videos/Audios；
	// 主路径不像编辑链路那样统一赋 norm.Videos，这里补上（否则 buildRequestBody
	// 拿到空列表 → 视频静默不上传，用户白付一次）。
	if spec.Kind == kindTikTokVideo {
		norm.Videos = rawURLList(req.Videos)
		norm.Audios = rawURLList(req.Audios)
	}
	norm.ReferenceSource = referenceSource
	norm.ReferenceCount = len(images)
	// 参考图来源必须进日志：new-api 不留存原始请求体，丢图事故排查时
	// 「客户端到底传了什么字段名」是唯一的证据（2026-10-22 事故的盲区）。
	logger.LogInfo(c, fmt.Sprintf("manwu 参考图解析：model=%s source=%s count=%d",
		norm.Model, firstNonEmpty(referenceSource, "<none>"), len(images)))

	// 提示词引用了参考图、实际却没带够 → 建单前拒（2026-10-22 丢图事故）。
	// 不拒的话，这一单会一路跑到官网，官网回「参考资源 图 1（老年）当前不存在」，
	// 额度照烧、用户白等 —— 入口拒是最便宜的一刀。
	if err := assertPromptReferenceCoverage(norm.Prompt, images); err != nil {
		return rejectReferenceRequest(c, norm.Model,
			newReferenceRejection(referenceReasonCoverage, err))
	}

	switch spec.Kind {
	case kindDolaVideo:
		duration, err := resolveDuration(req, norm.Model)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Duration = duration
	case kindDoubaoVideo:
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		// 豆包比例「未指定不编造」：公共段 resolveRatio 已把空值填成 16:9（dola
		// 口径），豆包要用原始值覆盖回去 —— 空值原样透传，让 Worker 保持官网
		// 当前状态（出厂「自动」档），而不是静默改掉用户没选的参数。
		rawRatio, rawErr := resolveRawRatio(req, doubaoRatioCandidates(), nil)
		if rawErr != nil {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("ratio must be one of auto/16:9/9:16/1:1/4:3/3:4/21:9, %w", rawErr),
				"invalid_ratio", http.StatusBadRequest,
			)
		}
		if rawRatio == "" {
			norm.Ratio = ""
		} else {
			norm.Ratio = rawRatio
		}
		// 分辨率归一成链路档位字面量（480p/720p）；空串 = 未指定，不下发键。
		norm.Resolution = normalizeDoubaoResolution(req.Resolution)
		// 2026-12-22 两档商品口径（fast / 标准）：只卖 480p / 720p（1080p 本地 400）。
		//   · 未指定 → **显式下发 480p**：留空会让官网自己选高档，
		//     我们却只按 480p 的价收（少收，而且客户不知道实际档位）；
		//   · 显式 1080p → 400，不静默降档（客户会为一个没生效的档位付费）。
		//
		// 标准版此前是「固定 720p」（2026-11-22 口径），2026-12-22 用户口径
		// 改为同样支持 480p（480p ¥0.13 / 720p ¥0.25）；旧实现显式 480p 直接 400。
		if norm.Model == ModelDoubao20Fast || norm.Model == ModelDoubao20 {
			// 2026-12-22 商品口径：只卖 480p / 720p（1080p 本地 400）。
			//   · 未指定 → **显式下发 480p**：留空会让官网自己选高档，
			//     我们却只按 480p 的价收（少收，而且客户不知道实际档位）；
			//   · 显式 1080p → 400，不静默降档（客户会为一个没生效的档位付费）。
			switch strings.ToUpper(strings.TrimSpace(req.Resolution)) {
			case "", "480", "480P":
				norm.Resolution = "480p"
			case "720", "720P":
				norm.Resolution = "720p"
			default:
				return service.TaskErrorWrapperLocal(
					fmt.Errorf("resolution must be 480p/720p for %s (fixed spec), got %q", norm.Model, req.Resolution),
					"invalid_resolution", http.StatusBadRequest,
				)
			}
			if err := rejectDoubaoStandardAvReferences(req, norm.Model); err != nil {
				return service.TaskErrorWrapperLocal(err, "invalid_input_reference", http.StatusBadRequest)
			}
		}
		if norm.Model == ModelDoubao25Flash || norm.Model == ModelDoubao25 {
			// 2.5 Flash（含 2026-12-17 起改投 2.5 Flash 的 seedance-2-5）
			// **固定 720p**（用户 2026-11-22 口径）：该档没有分辨率档位可切，官网出片就是 720p。
			//   · 未指定 → 补 720p（这是该商品的**唯一规格**，不是改编用户选择）；
			//   · 显式传了别的（480p/1080p/…）→ 400，绝不静默改成 720p 交付。
			rawResolution := strings.ToUpper(strings.TrimSpace(req.Resolution))
			switch rawResolution {
			case "", "720", "720P":
				norm.Resolution = "720p"
			default:
				return service.TaskErrorWrapperLocal(
					fmt.Errorf("resolution must be 720p for %s (fixed spec), got %q", norm.Model, req.Resolution),
					"invalid_resolution", http.StatusBadRequest,
				)
			}
		}
		duration, err := resolveDoubaoDuration(req, norm.Model)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Duration = duration
	case kindDola25Video:
		duration, err := resolveFixedDuration(req, norm.Model, 30)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		norm.Duration = duration
	case kindHiggsfieldVideo:
		// Higgsfield Seedance 2.5（2026-11-25 上架）：
		//   - 时长 4–30 秒逐秒（官网滑杆 4..30，缺省 5 秒）；
		//   - 分辨率固定 720p：未指定补 720p，显式传别的档位 400；
		//   - 比例按官网白名单透传，空值不编造（保持官网当前档）。
		duration, durErr := resolveHiggsfieldDuration(req)
		if durErr != nil {
			return service.TaskErrorWrapperLocal(durErr, "invalid_duration", http.StatusBadRequest)
		}
		norm.Duration = duration
		rawRatioHF, ratioErr := resolveRawRatio(req, doubaoRatioCandidates(), nil)
		if ratioErr != nil {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("ratio must be one of auto/16:9/9:16/1:1/4:3/3:4/21:9, %w", ratioErr),
				"invalid_ratio", http.StatusBadRequest,
			)
		}
		norm.Ratio = rawRatioHF
		if resErr := validateHiggsfieldResolution(req.Resolution); resErr != nil {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s: %w", norm.Model, resErr),
				"invalid_resolution", http.StatusBadRequest,
			)
		}
		norm.Resolution = "720p"
		// 参考视频 / 参考音频（2026-11-25）：官网「Add reference」收
		// Image, Video or Audio，Seedance 2.5 是多模态参考模型。
		// ⚠️ 必须写进 **norm**：BuildRequestBody 读的是 normalizedRequest，
		// 不写 norm 就只有图片能到 ArcReel/Worker（真机实测：带 videos/audios
		// 下单，ArcReel 侧 inputs 只有 reference_image，worker videoCount=0）。
		if hasValue(req.Videos) || hasValue(req.Video) {
			videos, vErr := resolveVideos(req)
			if vErr != nil {
				return service.TaskErrorWrapperLocal(vErr, "invalid_input_reference", http.StatusBadRequest)
			}
			if len(videos) > maxReferenceVideos {
				return service.TaskErrorWrapperLocal(
					fmt.Errorf("%s accepts at most %d reference video, got %d", norm.Model, maxReferenceVideos, len(videos)),
					"invalid_input_reference", http.StatusBadRequest,
				)
			}
			norm.Videos = videos
		}
		if hasValue(req.Audios) {
			norm.Audios = rawURLList(req.Audios)
			if len(norm.Audios) > maxReferenceAudios {
				return service.TaskErrorWrapperLocal(
					fmt.Errorf("%s accepts at most %d reference audio, got %d", norm.Model, maxReferenceAudios, len(norm.Audios)),
					"invalid_input_reference", http.StatusBadRequest,
				)
			}
		}
	case kindTikTokVideo:
		// TikTok Symphony（图生视频）：
		//   - 时长**只三档** 5 / 10 / 12 秒（官网原生下拉；单档 5s 是默认值）；
		//   - 比例**只有 9:16**（官网无比例控件，成片比例跟随参考图）；
		//   - 分辨率不可选（实测成片 720x1280 / 360x640）→ 传别的档位显式拒绝；
		//   - 参考图 ≤9 张（官网 Video 档弹层 "a maximum of 9 images"）；
		//   - 不收参考视频 / 参考音频（官网面板只有图位）。
		// 非法时长/比例/分辨率一律**显式拒绝**，不静默回落 5 秒 / 16:9。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		duration, err := resolveTikTokDuration(req, norm.Model)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Duration = duration
		norm.Ratio = tiktokRatio
	case kindElevenlabsVideo:
		// ElevenLabs（2026-11-21 上架，2026-11-23 补齐参考视频口径）：
		//   - 时长 4–30 秒整数（官网滑杆；3 秒真机 /price 报 value_error）；
		//   - 分辨率 480p / 720p；
		//   - 参考图 ≤30、视频 ≤10、音频 ≤10（2.5 系列口径，超限显式 400）；
		//   - 比例六档（不含 auto）。
		//
		// ## 参考视频的硬限制（**上游存在、本地无法探到，所以写在这里**）
		//
		// 真机 2026-11-23（Worker 侧注入黑场时碰到）：上游按**像素数**校验参考视频，
		// 超出 407,696 ~ 8,847,360 直接 400：
		//   `Pixel count must be between 407696 and 8847360. Please adjust your input and try again.`
		// 换算：
		//   · 下限 ≈ 638×638 / 720p 短边 407k → 640×640；
		//   · 上限 ≈ 4K（3840×2160=8,294,400）仍合法，8,847,360 上限对应 ~4096×2160。
		// ⇒ 客户传**小图视频**（如 480×480=230,400、360p）会被上游拒；
		//   小于 640×640 的参考视频请先用 640×640 以上的版本。
		//
		// ⚠️ 网关**不校验像素**：需要下载并解密视频才能算，放在请求路径上代价太大。
		//   这里只保证**数量**与**档位能力**在网关就拦住（能查的当场 400），
		//   像素/时长这类必须看内容原子属性的限制由上游返 400 透传。
		//
		// ⚠️ Gemini 档（el-gemini-1.2flash）不收参考视频/音频（`422 extra_forbidden`），
		//   已由 supportsElevenlabsAvRefs 在下面拦。Worker 侧也不会给它注入黑场
		//   （注入了也是白传资产）。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		duration, err := resolveElevenlabsDuration(req)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Duration = duration
		resolution, resErr := normalizeElevenlabsModelResolution(req.Resolution, norm.Model)
		if resErr != nil {
			return service.TaskErrorWrapperLocal(resErr, "invalid_resolution", http.StatusBadRequest)
		}
		norm.Resolution = resolution
		// 参考素材：图在公共段已解析；视频/音频必须在这里显式收（否则客户带视频下的单
		// 会被**静默丢掉**，而计费按带视频算）。Gemini 档上游不收音视频 → 直接 400。
		mediaEntries, mediaErr := parseCapcutMediaEntries(req.Media)
		if mediaErr != nil {
			return service.TaskErrorWrapperLocal(mediaErr, "invalid_input_reference", http.StatusBadRequest)
		}
		for _, entry := range mediaEntries {
			switch entry.Type {
			case capcutMediaTypeVideo:
				norm.Videos = append(norm.Videos, entry.URL)
			case capcutMediaTypeAudio:
				norm.Audios = append(norm.Audios, entry.URL)
			}
		}
		// metadata.media / metadata.input.media 也是素材落点。
		for _, entry := range parseCapcutMetadataMediaEntries(req.Metadata) {
			switch entry.Type {
			case capcutMediaTypeVideo:
				norm.Videos = append(norm.Videos, entry.URL)
			case capcutMediaTypeAudio:
				norm.Audios = append(norm.Audios, entry.URL)
			}
		}
		if !supportsElevenlabsAvRefs(norm.Model) && (len(norm.Videos) > 0 || len(norm.Audios) > 0) {
			return service.TaskErrorWrapperLocal(fmt.Errorf(
				"%s 不支持参考视频/参考音频（该档上游只收参考图），请去掉后重试", norm.Model),
				"invalid_input_reference", http.StatusBadRequest)
		}
	case kindCapcutVideo:
		// CapCut（剪映国际版）Seedance 2.5 / 2.5 Flash / 2.0 / 2.0 Fast / 2.0 Mini：
		//   - 时长 4–30 秒任意整数秒（2.5 与 2.5 Flash，官网 2.5 系列 4–30s）；
		//     其余档 4–15 秒（面板时长滑杆区间；自营收窄，官网 Omni reference 允许到 30s）；
		//   - 分辨率只卖 480p / 720p（1080p/4K 带 Pro 徽标 → 未定价，不卖）；
		//   - 参考图 ≤30 张（用户口径 2026-11-14，超出显式拒绝，不静默截断）；
		//   - 参考视频 ≤5 条、合计 ≤15s（2026-11-15 用户口径；参与计费）；
		//   - 参考音频 ≤5 条、合计 ≤15s（同上；**不参与计费**，探测失败放行）；
		//   - 每次 1 张、不生成音频（面板那两个开关在 Worker 侧显式关闭）。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		duration, err := resolveCapcutDuration(req, norm.Model)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Duration = duration
		resolution, resErr := normalizeCapcutResolution(req.Resolution)
		if resErr != nil {
			return service.TaskErrorWrapperLocal(resErr, "invalid_resolution", http.StatusBadRequest)
		}
		norm.Resolution = resolution
		// 参考素材归一：图片 / 视频 / 音频**全部透传**（2026-11-15 口径反转）。
		//
		// ⚠️ 这一步**必须**在参考图上限复核之前 —— 因为 media 数组里的
		// 图片也要计入张数，而 media 里的音视频必须在建单前就校验完。
		mediaImages, mediaVideos, mediaAudios, audit, matErr := resolveCapcutReferenceMaterials(req, norm.Model)
		if matErr != nil {
			// 条数超限 / 素材缺 URL / 图片超限 → 400。
			logger.LogInfo(c, audit.auditLog(norm.Model))
			return service.TaskErrorWrapperLocal(matErr, "invalid_input_reference", http.StatusBadRequest)
		}
		// 音视频：保留 URL，分别进建单载荷的 reference_video / reference_audio 槽。
		//
		// 时长探测放在这里（validate 阶段、预扣费之前）：EstimateBilling 没有
		// 错误返回值，拿不到时长就没法在计费阶段拒单 —— 只能在这里判。
		norm.Videos = append(norm.Videos, mediaVideos...)
		norm.Audios = append(norm.Audios, mediaAudios...)
		if len(norm.Videos) > 0 || len(norm.Audios) > 0 {
			client, clientErr := service.GetHttpClientWithProxy("")
			if clientErr != nil {
				return service.TaskErrorWrapperLocal(
					errors.Wrap(clientErr, "new http client failed"), "invalid_input_reference", http.StatusInternalServerError)
			}
			// 视频：参与计费 → 逐条探测 fail-loud，且做「合计 ≤15s」的总量校验。
			// 口径见设计文档 D5：限长用未取整浮点合计，计费用逐条四舍五入后相加。
			if len(norm.Videos) > 0 {
				refSeconds, probeErr := taskcommon.ProbeAndEnforceReferenceVideosTotal(
					context.Background(), norm.Videos, capcutReferenceTotalSeconds, client)
				if probeErr != nil {
					logger.LogInfo(c, audit.auditLog(norm.Model))
					return service.TaskErrorWrapperLocal(probeErr, "invalid_input_reference", http.StatusBadRequest)
				}
				c.Set(capcutRefVideoSecondsContextKey, refSeconds)
			}
			// 音频：**不计费** → 复用 refaudio.go 的宽容口径（探测失败放行），
			// 只在实测合计超限时 400。刻意不在这里另写一套 fail-loud：
			// 素材地址可能只对上游可达（IP 白名单 / 私有签名），抓不到 ≠ 超长。
			if len(norm.Audios) > 0 {
				unmeasured, audioErr := taskcommon.EnforceReferenceAudioMaxSeconds(
					context.Background(), norm.Audios, taskcommon.MaxReferenceAudioSeconds, client)
				if audioErr != nil {
					logger.LogInfo(c, audit.auditLog(norm.Model))
					return service.TaskErrorWrapperLocal(audioErr, "invalid_input_reference", http.StatusBadRequest)
				}
				if len(unmeasured) > 0 {
					// 放行也必须留痕：否则「客户传了超长 flac、上游拒单」时，
					// 网关侧看不出我们其实**没测出来**，会误判成「本地已校验通过」。
					logger.LogWarn(c, fmt.Sprintf(
						"manwu capcut 参考音频时长不可测（已放行，不计费）：model=%s count=%d urls=%s",
						norm.Model, len(unmeasured), strings.Join(unmeasured, ",")))
				}
			}
		}
		// 参考图合并：顶层别名（公共段已解析）+ media 数组里的图片。
		if len(mediaImages) > 0 {
			norm.Images = append(norm.Images, mediaImages...)
			norm.ReferenceCount = len(norm.Images)
			if norm.ReferenceSource == "" {
				norm.ReferenceSource = "media"
			} else {
				norm.ReferenceSource = norm.ReferenceSource + "+media"
			}
		}
		audit.ImageCount = norm.ReferenceCount
		if norm.ReferenceCount > capcutMaxReferenceImages {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s accepts at most %d reference images, got %d", norm.Model, capcutMaxReferenceImages, norm.ReferenceCount),
				"invalid_request", http.StatusBadRequest,
			)
		}
		// 三类素材下限（音频 ≥2s / 参考图短边 ≥300px / 参考视频短边 ≥720px）：
		// 官网对越界素材静默处理，等到 Worker 开页上传才暴露时额度已扣、页面白等。
		// 放在这里（validate 阶段、预扣费之前）：实测越界 → 400 不扣费不建单；
		// 探测失败放行（地址只对上游可达时抓不到 ≠ 越界），但必须留痕。
		boundsClient, boundsClientErr := service.GetHttpClientWithProxy("")
		if boundsClientErr != nil {
			return service.TaskErrorWrapperLocal(
				errors.Wrap(boundsClientErr, "new http client failed for media bounds"), "invalid_input_reference", http.StatusInternalServerError)
		}
		unmeasuredBounds, boundsErr := taskcommon.EnforceReferenceMediaMinBounds(
			context.Background(), norm.Images, norm.Videos, norm.Audios,
			taskcommon.ReferenceMediaMinBounds{
				AudioMinSeconds:   capcutMinReferenceAudioSeconds,
				ImageMinShortSide: capcutMinReferenceImageShortSide,
				VideoMinShortSide: capcutMinReferenceVideoShortSide,
			}, boundsClient)
		if boundsErr != nil {
			logger.LogInfo(c, audit.auditLog(norm.Model))
			return service.TaskErrorWrapperLocal(boundsErr, "invalid_input_reference", http.StatusBadRequest)
		}
		if len(unmeasuredBounds) > 0 {
			logger.LogWarn(c, fmt.Sprintf(
				"manwu capcut 参考素材下限不可测（已放行）：model=%s count=%d urls=%s",
				norm.Model, len(unmeasuredBounds), strings.Join(unmeasuredBounds, ",")))
		}
		// 参考素材处置**留痕**：三个计数就是「客户传了什么、我们保留了什么」的对账依据。
		logger.LogInfo(c, audit.auditLog(norm.Model))
		// CapCut 归一结果**逐项落日志**（2026-11-14 参数链路核对）：
		// new-api 不留存原始请求体（logs.other 只有 request_path/model_price），
		// 排查「订单要 5 秒 720p 却出了 5 秒 480p」这类问题时，
		// 网关侧唯一的证据就是「我们最终归一成什么」+「客户原始传了什么」。
		//
		// ⚠️ 必须同时记**原始值**与**归一值**：两者不一致 = 发生了改写
		// （例如客户传 1080p 被拒、传 30 秒被 2.0 档拒），
		// 只记归一值就看不出「改写发生过」。
		logger.LogInfo(c, fmt.Sprintf(
			"manwu capcut 参数归一：model=%s upstream=%s duration=%d(原始 %s) "+
				"resolution=%s(原始 %s) ratio=%s 参考图=%d 参考视频=%d 参考音频=%d",
			norm.Model,
			firstNonEmpty(spec.UpstreamModel, norm.Model),
			norm.Duration,
			firstNonEmpty(string(req.Seconds), string(req.Duration), "<none>"),
			norm.Resolution,
			firstNonEmpty(req.Resolution, "<none>"),
			firstNonEmpty(norm.Ratio, "<none>"),
			norm.ReferenceCount,
			len(norm.Videos),
			len(norm.Audios),
		))
	case kindVeoVideo:
		// Veo 官网只有宽高比控件（2026-09-22 真机验证）：模型/时长/分辨率没有可实现
		// 的控件，Worker 侧会 fail-fast 拒单。这里提前 400，别让用户白付一次预扣。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
	case kindImage:
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		count, err := resolveImageCount(req, maxImageCount)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_count", http.StatusBadRequest)
		}
		norm.Count = count
	case kindSeedreamImage:
		// 豆包系图片（2026-11-07 上架）：模型固定（平台决定，客户端不可指定）、
		// 比例八档（含「自动」）、张数 1–10、无时长/分辨率。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		// 比例「未指定不编造」：空 → 留空，不下发 aspectRatio，
		// 让 Worker 保持官网出厂的「自动」档（用户没选就别替他选）。
		rawRatio, rawErr := resolveRawRatio(req, seedreamImageRatioCandidates(), normalizeSeedreamImageRatio)
		if rawErr != nil {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("ratio must be one of 自动/9:16/2:3/3:4/1:1/4:3/3:2/16:9, %w", rawErr),
				"invalid_ratio", http.StatusBadRequest,
			)
		}
		if rawRatio != "" {
			norm.Ratio = rawRatio
		}
		count, err := resolveImageCount(req, maxSeedreamImageCount)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_count", http.StatusBadRequest)
		}
		norm.Count = count
	case kindTikTokImage:
		// TikTok 图片（2026-12-28 上架）：仅文生图、无比例/分辨率/时长、张数固定 1 张。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		// 文生图-only：任何参考素材都显式拒绝（Worker 侧链路也不支持），
		// 不能静默丢掉素材让用户按带图下单却拿到纯文生图。
		if len(images) > 0 || hasValue(req.Videos) || hasValue(req.Video) ||
			hasValue(req.Audios) || hasValue(req.Audio) || hasValue(req.Media) {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s is text-to-image only: reference images/videos/audio are not supported", norm.Model),
				"invalid_input_reference", http.StatusBadRequest,
			)
		}
		count, err := resolveImageCount(req, maxTikTokImageCount)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_count", http.StatusBadRequest)
		}
		norm.Count = count
	case kindWanI2VVideo:
		// 万相图生/文生：prompt + 参考图（≤2）→ 视频。不收参考视频（那是编辑路线）。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		if hasValue(req.Videos) || hasValue(req.Video) {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s is the image-to-video route and accepts no reference video; use %s instead", norm.Model, ModelWan27Edit),
				"invalid_input_reference", http.StatusBadRequest,
			)
		}
		// 图生路线的参考图上限比编辑路线严（2 vs 10）：官网首/尾帧 + 参考图通道的
		// 既有约束。resolveReferenceImages 只卡全局 10，这里按 kind 再收一道。
		if len(images) > wanMaxI2VImages {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s accepts at most %d reference images, got %d", norm.Model, wanMaxI2VImages, len(images)),
				"invalid_input_reference", http.StatusBadRequest,
			)
		}
		norm.Duration, err = resolveWanDuration(req)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Resolution, err = resolveWanResolution(req)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_resolution", http.StatusBadRequest)
		}
	case kindWanEditVideo:
		// 万相视频编辑：主视频恰 1 个（ArcReel/Worker 硬约束，多传只取首个 → 明确拒绝），
		// 参考图 ≤10，时长跟随主视频（5–15 逐秒）。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		videos, vErr := resolveReferenceVideos(req)
		if vErr != nil {
			return service.TaskErrorWrapperLocal(vErr, "invalid_input_reference", http.StatusBadRequest)
		}
		// 主视频单条时长 ≤15 秒：编辑链路的输出时长「跟随主视频」，主视频超长时
		// 上游要么拒、要么按超长时长跑；本地先探测，别让客户白等一轮退款。
		//
		// 只作用于**编辑**（生成）链路：kindReverse 的视频反解是「从长视频里提取
		// 提示词」，长素材是正当输入，不受这条闸门约束。
		if guardErr := checkWanEditReferenceVideoSeconds(videos); guardErr != nil {
			return service.TaskErrorWrapperLocal(guardErr, "invalid_input_reference", http.StatusBadRequest)
		}
		norm.Videos = videos
		if len(images) > wanMaxEditImages {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s accepts at most %d reference images, got %d", norm.Model, wanMaxEditImages, len(images)),
				"invalid_input_reference", http.StatusBadRequest,
			)
		}
		norm.Duration, err = resolveWanDuration(req)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Resolution, err = resolveWanResolution(req)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_resolution", http.StatusBadRequest)
		}
	case kindPicsartVideo:
		// Picsart 免费无限档 Wan 3.0（2026-10-24 老板定稿上架）：固定 30 秒、
		// 分辨率 480P/720P、比例六档（含 adaptive）、参考图 ≤10、不收参考视频。
		// 与 Worker 侧 src/platforms/picsart/params.ts 的官网档位同源但**收窄**。
		if err := rejectFields(req, spec.Kind, norm.Model); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		// Picsart 官网这条路线只吃参考图；参考视频是别的平台的素材形态，
		// 静默丢弃会让客户白付一次，入口直接拒。
		if hasValue(req.Videos) || hasValue(req.Video) {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s accepts reference images only, not reference video", norm.Model),
				"invalid_input_reference", http.StatusBadRequest,
			)
		}
		if len(images) > picsartMaxReferenceImages {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("%s accepts at most %d reference images, got %d", norm.Model, picsartMaxReferenceImages, len(images)),
				"invalid_input_reference", http.StatusBadRequest,
			)
		}
		// 固定 30 秒：客户端传 10 秒 → **400 拒绝**，不静默改成 30
		// （客户会以为拿到的是 10 秒，成片出来才发现，等于错交付）。
		duration, err := resolveFixedDuration(req, norm.Model, picsartFixedDuration)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
		norm.Duration = duration
		// 比例「未指定不编造」：空 → 不下发，让官网用它自己的 adaptive 默认档。
		rawRatio, rawErr := resolveRawRatio(req, picsartRatioCandidates(), normalizePicsartRatio)
		if rawErr != nil {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("ratio must be one of adaptive/16:9/9:16/1:1/4:3/3:4, %w", rawErr),
				"invalid_ratio", http.StatusBadRequest,
			)
		}
		if rawRatio == "" {
			norm.Ratio = ""
		} else {
			norm.Ratio = rawRatio
		}
		resolution, resErr := resolvePicsartResolution(req)
		if resErr != nil {
			return service.TaskErrorWrapperLocal(resErr, "invalid_resolution", http.StatusBadRequest)
		}
		norm.Resolution = resolution
	}

	c.Set(normalizedRequestKey, norm)
	info.Action = constant.TaskActionGenerate
	return nil
}

// EstimateBilling 只对需要「基价 × 倍率」的模型返回倍率：
// 豆包 2.0 Fast 按秒（¥0.1/秒 × 秒数）、图片按张（张数作为 n 倍率乘到 ¥0.3/张 上）、
// Picsart 特惠档按分辨率（720P 取 480P 基价的 1.333…）。
//
// 其余按次模型（豆包 2.5、dola 两档、Gemini Veo、反解）必须返回 nil，否则
// relay_task.go 会把按次价再乘一遍（¥3/次 × 30 秒 = ¥90，账实不符）。
//
// ⚠️ picsart 是**故意**返回倍率的例外：对外价是「480P ¥1.50 / 720P ¥2.00」，
// 而 ModelPrice 只能配一个数、且模型广场的徽标直接显示它。老板 2026-10-25
// 定稿：**基价配最低档 480P 的 ¥1.50**，让徽标显示「¥1.50 / 请求」；
// 720P 用 size=2.0/1.5 乘回 ¥2.00。
//   - 反过来配 720P 基价 ¥2.00 会让徽标显示 ¥2，而客户最低能买到 ¥1.50，
//     看着像涨价（这就是本次调整的起因）。
//   - 缺省分辨率在归一阶段已落 720P，所以走倍率分支，不会漏乘。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, _ *relaycommon.RelayInfo) map[string]float64 {
	if c == nil {
		return nil
	}
	req, err := getNormalizedRequest(c)
	if err != nil {
		return nil
	}
	// 图片按张计费：n 倍率乘到**单张价**上。
	// kindImage（Nano Banana Pro，¥0.3/张）与 kindSeedreamImage
	// （豆包系 Seedream，¥0.2/张）都是「按张」口径，倍率机制完全相同。
	if (req.Kind == kindImage || req.Kind == kindSeedreamImage || req.Kind == kindTikTokImage) && req.Count > 1 {
		return map[string]float64{"n": float64(req.Count)}
	}
	// 豆包三档按秒：2.0 Fast 480p ¥0.11 / 720p ¥0.18、2.0 标准版 480p ¥0.13 /
	// 720p ¥0.25（2026-12-22 起两档都分档，旧值 ¥0.10 / ¥0.25 已作废）。
	// 漏给 seconds 就会按「1 秒」收费（30 秒的片子只收 1 秒的钱）。
	//
	// ⚠️ 2.5 Flash **不在这里**：2026-11-23 起改为按条一口价 ¥4.0，
	// 给 seconds 会变成 ¥4.0 × N（30 秒的片子收 ¥120）。
	if req.Kind == kindDoubaoVideo && (req.Model == ModelDoubao20Fast || req.Model == ModelDoubao20 || req.Model == ModelDoubao20Mini) && req.Duration > 0 {
		ratios := map[string]float64{"seconds": float64(req.Duration)}
		if req.Model == ModelDoubao20Fast || req.Model == ModelDoubao20 {
			// 2026-12-22：两档都按分辨率分档（fast 480p ¥0.11 / 720p ¥0.18；
			// 标准 480p ¥0.13 / 720p ¥0.25）。ModelPrice 只写 480p 基准秒价，
			// 720p 溢价由这里乘回；改价必须两处成对改。
			ratios["size"] = doubaoStandard720PRatio(req.Model, req.Resolution)
		}
		return ratios
	}
	// 按秒的视频族：TikTok Symphony 的 sd-seedance-2.0 两档、higgsfield 的
	// sd-seedance-2.5。
	//
	// ⚠️ 2026-11-25 补：之前这两族**没有分支**，EstimateBilling 直接落到末尾
	// `return nil` → 不管时长都只扣「1 秒」的价。真机台账：
	// `sd-seedance-2.5` 从 06:04 到 10:03 的每一条都是 ¥0.25（ModelPrice 原值），
	// 4 秒的片子少收 ¥0.75、30 秒的片子少收 ¥7.25。
	//
	// 为什么以前没暴露：改派进来的单子（如 seedance2.5-特惠 → sd-seedance-2.0fast）
	// 由 `relay_task.go::applyRouteBillingSeconds` 用源模型口径补了 seconds；
	// **直连请求没有任何兜底**。
	//
	// 用能力组的按秒子集而不是手写模型名：`tk-symphony-1.5pro` 与 sd- 两档同属
	// kindTikTokVideo，但它是另一件商品（不按秒），手写 `kind` 判断会把它一起乘上秒数。
	if req.Duration > 0 && (constant.IsTiktokPerSecond(req.Model) || constant.IsHiggsfieldPerSecond(req.Model)) {
		return map[string]float64{"seconds": float64(req.Duration)}
	}
	// CapCut 五档模型**统一按秒**：ModelPrice 配 480p 基准单价（元/秒），
	// EstimateBilling 给 seconds 倍率；720p 再乘一个 size 倍率。
	//
	// ⚠️ 五档**全部**要给 seconds —— 漏了任何一档就会按「1 秒」收费，
	//   15 秒的片子只收 1 秒的钱。反过来，任何「按次」模型都不能给 seconds
	//   （会被 relay_task.go 再乘一遍，账实不符）。
	if req.Kind == kindCapcutVideo {
		ratios := map[string]float64{}
		// 参考视频按秒 1:1 同价：seconds = 生成时长 + 参考视频总秒数。
		// 上游 input_video_second 与 output_video_second 同价（wan3.0 / prime /
		// vega-lite 实测都是 1:1），白送等于每单按秒亏。
		seconds := req.Duration + capcutRefVideoSeconds(c)
		if seconds > 0 {
			ratios["seconds"] = float64(seconds)
		}
		if ratio := capcutResolutionRatio(req.Model, req.Resolution); ratio != 1 {
			ratios["size"] = ratio
		}
		if len(ratios) == 0 {
			return nil
		}
		return ratios
	}
	// ElevenLabs（只一档）：按秒计费。seconds 必须给 —— 漏了会按 1 秒收费，
	// 15 秒的片子只收 1 秒的钱；720p 再乘 size 倍率 2.0（480p ¥0.25/秒 → 720p ¥0.50/秒）。
	if req.Kind == kindElevenlabsVideo {
		ratios := map[string]float64{}
		if req.Duration > 0 {
			ratios["seconds"] = float64(req.Duration)
		}
		if ratio := elevenlabsResolutionRatio(req.Resolution); ratio != 1 {
			ratios["size"] = ratio
		}
		if len(ratios) == 0 {
			return nil
		}
		return ratios
	}
	// Picsart 特惠档：480P 是基准价（返回 nil = 不乘，¥1.50），720P 乘 1.333… → ¥2.00。
	// 改价时 ModelPrice 与本倍率必须一起改（见 picsart720PSizeRatio 注释）。
	if req.Kind == kindPicsartVideo && req.Resolution == "720P" {
		return map[string]float64{"size": picsart720PSizeRatio}
	}
	return nil
}

// BuildRequestURL constructs the upstream URL.
func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	return fmt.Sprintf("%s%s", strings.TrimRight(a.baseURL, "/"), submitPath), nil
}

// BuildRequestHeader sets required headers.
func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	return nil
}

// BuildRequestBody converts the normalized request into the ArcReel job payload.
func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	req, err := getNormalizedRequest(c)
	if err != nil {
		return nil, err
	}
	spec, ok := SpecFor(req.Model)
	if !ok {
		return nil, fmt.Errorf("unknown manwu model: %s", req.Model)
	}

	body := submitRequest{
		PlatformId:     spec.PlatformID,
		OutputMode:     spec.OutputMode,
		Prompt:         req.Prompt,
		IdempotencyKey: req.IdempotencyKey,
	}

	switch spec.Kind {
	case kindReverse:
		// inputs 恰好 1 个 reference_video；不带 videoParams/imageParams
		// （ArcReel 对 outputMode=prompt 会拒绝其它参数形态）。
		body.Inputs = []jobInput{{Type: InputTypeVideo, URL: req.Videos[0]}}
	case kindImage:
		body.ImageParams = &imageParams{AspectRatio: req.Ratio, Count: req.Count}
		body.Inputs = toInputs(InputTypeImage, req.Images)
	case kindSeedreamImage:
		// 豆包系图片：imageModel 传官网档位 id（Worker 侧白名单按它归一成
		// 官网显示名）；比例空串 = 未指定（不下发键，让官网保持出厂「自动」）。
		body.ImageParams = &imageParams{
			ImageModel:  spec.UpstreamModel,
			AspectRatio: req.Ratio,
			Count:       req.Count,
		}
		body.Inputs = toInputs(InputTypeImage, req.Images)
	case kindTikTokImage:
		// TikTok 图片：只有模型与张数；无比例/分辨率/时长控件，也不带参考素材。
		body.ImageParams = &imageParams{
			ImageModel: spec.UpstreamModel,
			Count:      req.Count,
		}
	case kindVeoVideo:
		// 只传宽高比：官网没有时长/分辨率控件，传了也会被 ArcReel 剥掉，写进去只会
		// 让人误以为我们执行了用户请求的时长。
		body.VideoParams = &videoParams{Ratio: req.Ratio}
		body.Inputs = toInputs(InputTypeImage, req.Images)
	case kindDolaVideo, kindDola25Video:
		body.VideoParams = &videoParams{Model: req.Model, Ratio: req.Ratio, Duration: &req.Duration}
		if spec.Kind == kindDola25Video {
			body.VideoParams.Resolution = "720p"
		}
		body.Inputs = toInputs(InputTypeImage, req.Images)
	case kindDoubaoVideo:
		// 豆包：model 字段传官网档位真名（公开短名在 spec.UpstreamModel 翻译，
		// ArcReel/Worker 两侧白名单再归一一次）；ratio 可为空串（未指定不编造，
		// Worker 端 resolveDoubaoRatioLabel 空 → null → 保持官网当前状态）；
		// resolution 只带 480p/1080p（已归一，空串不下发键）。
		body.VideoParams = &videoParams{
			Model:      firstNonEmpty(spec.UpstreamModel, req.Model),
			Ratio:      req.Ratio,
			Duration:   &req.Duration,
			Resolution: req.Resolution,
		}
		body.Inputs = toInputs(InputTypeImage, req.Images)
	case kindWanI2VVideo, kindWanEditVideo:
		// 万相免灵感值：model 固定官网 id Wan2_7（公开名 wan2.7-图生/编辑 只在本表内），
		// ratio/duration/resolution 透传。Worker 侧 RemoteTaskAdapter 对 tongyiwan
		// 已硬编码免灵感值 + Wan2_7 兜底，这里显式写 model 只是让 job 记录自解释。
		body.VideoParams = &videoParams{
			Model:      wanUpstreamModel,
			Ratio:      req.Ratio,
			Duration:   &req.Duration,
			Resolution: req.Resolution,
		}
		if spec.Kind == kindWanEditVideo {
			// 编辑链路双保险：Worker 侧 RemoteTaskAdapter 同时按 reference_video
			// 判定 isEditMode，这里显式带 generationMode 让 ArcReel job 记录可读。
			body.VideoParams.GenerationMode = "edit"
			// 主视频走 reference_video 素材槽，Worker 据此分流到编辑 DOM 路线。
			body.Inputs = append(body.Inputs, jobInput{Type: InputTypeVideo, URL: req.Videos[0]})
		}
		// 图生的首/尾帧与编辑的参考图都走 reference_image 槽。
		body.Inputs = append(body.Inputs, toInputs(InputTypeImage, req.Images)...)
	case kindPicsartVideo:
		// Picsart 特惠档 Wan 3.0：model 恒为官网档位 id（公开名 wan-3.0-特惠
		// 只在本表内存在，不对 ArcReel/Worker 暴露）；时长 30 秒固定、分辨率
		// 480P/720P 已在校验层归一。ratio 可为空串（未指定不编造 → Worker 端
		// 保持官网 adaptive 默认档，不硬塞 16:9）。
		body.VideoParams = &videoParams{
			Model:      firstNonEmpty(spec.UpstreamModel, picsartUpstreamModel),
			Ratio:      req.Ratio,
			Duration:   &req.Duration,
			Resolution: req.Resolution,
		}
		body.Inputs = toInputs(InputTypeImage, req.Images)
	case kindHiggsfieldVideo:
		// Higgsfield Seedance 2.5：model 传官网档位真名（seedance-2.5）；
		// 素材顺序固定 图 → 视频 → 音频（Worker 按 inputs 顺序上传并算 @ 槽位）。
		body.VideoParams = &videoParams{
			Model:      firstNonEmpty(spec.UpstreamModel, req.Model),
			Ratio:      req.Ratio,
			Duration:   &req.Duration,
			Resolution: req.Resolution,
		}
		body.Inputs = append(body.Inputs, toInputs(InputTypeImage, req.Images)...)
		body.Inputs = append(body.Inputs, toInputs(InputTypeVideo, req.Videos)...)
		body.Inputs = append(body.Inputs, toInputs(InputTypeAudio, req.Audios)...)
	case kindTikTokVideo:
		// TikTok Creative Studio（图生视频）：model 传上游官网档位真名
		// （公开名 tk-*/sd-* 在本表内翻译成 tiktok-symphony / tiktok-seedance-2.0[-fast]）。
		//
		// ⚠️ 2026-11-22 真机：这个分支**此前根本不存在** → new-api 调 TikTok 三档
		// 全部报 `unsupported 上游 request kind: tiktok_video`（1.5 Pro 也一样），
		// 模型上架了也调不通。
		//
		body.VideoParams = &videoParams{
			Model:      firstNonEmpty(spec.UpstreamModel, req.Model),
			Ratio:      req.Ratio,
			Duration:   &req.Duration,
			Resolution: req.Resolution,
		}
		// 顺序固定 图 → 视频 → 音频：Worker 按 inputs 顺序逐条上传，
		// 并按顺序算 @imageN/@videoN/@audioN 的槽位基准，顺序错了 @ 引用会指错素材
		// （与 CapCut 同口径）。
		body.Inputs = append(body.Inputs, toInputs(InputTypeImage, req.Images)...)
		body.Inputs = append(body.Inputs, toInputs(InputTypeVideo, req.Videos)...)
		body.Inputs = append(body.Inputs, toInputs(InputTypeAudio, req.Audios)...)
	case kindCapcutVideo:
		// CapCut（剪映国际版）：model 传官网档位真名（公开名 cp-* 在本表内翻译，
		// ArcReel/Worker 两侧白名单按真名归一）；ratio/duration/resolution 透传。
		body.VideoParams = &videoParams{
			Model:      firstNonEmpty(spec.UpstreamModel, req.Model),
			Ratio:      req.Ratio,
			Duration:   &req.Duration,
			Resolution: req.Resolution,
		}
		// 顺序固定 图 → 视频 → 音频（2026-11-15，设计文档 D2）：
		// Worker 按 inputs 顺序逐条上传、按顺序计算 `@imageN/@videoN/@audioN`
		// 的槽位基准，顺序错了就是串脸（本次事故的成因）。图放最前还有个
		// 额外好处：图片先落位，不会被视频解码耗时拖住确认窗口。
		body.Inputs = append(body.Inputs, toInputs(InputTypeImage, req.Images)...)
		body.Inputs = append(body.Inputs, toInputs(InputTypeVideo, req.Videos)...)
		body.Inputs = append(body.Inputs, toInputs(InputTypeAudio, req.Audios)...)
	case kindElevenlabsVideo:
		// ElevenLabs：model 传公开名（ArcReel/Worker 白名单按它归一成上游 model_id，
		// 三档各自不同：bytedance-seedance-v2.5-flash / -v2-mini / gemini-omni-1.2-flash）。
		// ratio/duration/resolution 透传；resolution 已在校验层按档位归一。
		//
		// 参考素材按档位装：Gemini 档上游对 reference_videos / reference_audios
		// 一律 422 extra_forbidden（真机 /price 验过），硬塞进去只会让整单失败。
		body.VideoParams = &videoParams{
			Model:      firstNonEmpty(spec.UpstreamModel, req.Model),
			Ratio:      req.Ratio,
			Duration:   &req.Duration,
			Resolution: req.Resolution,
		}
		// 顺序固定 图 → 视频 → 音频（与 CapCut 同口径：Worker 按 inputs 顺序逐条
		// 上传，并按顺序计算 @imageN/@videoN/@audioN 的槽位基准）。
		body.Inputs = toInputs(InputTypeImage, req.Images)
		if supportsElevenlabsAvRefs(req.Model) {
			body.Inputs = append(body.Inputs, toInputs(InputTypeVideo, req.Videos)...)
			body.Inputs = append(body.Inputs, toInputs(InputTypeAudio, req.Audios)...)
		}
	default:
		return nil, fmt.Errorf("unsupported manwu request kind: %s", spec.Kind)
	}

	data, err := common.Marshal(body)
	if err != nil {
		return nil, errors.Wrap(err, "marshal request body failed")
	}
	return bytes.NewReader(data), nil
}

// rawURLList 把 videos/audios 这类 json.RawMessage 解成 URL 列表（容错：解不开就当空）。
func rawURLList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var urls []string
	if err := common.Unmarshal(raw, &urls); err == nil {
		return urls
	}
	var objs []map[string]any
	if err := common.Unmarshal(raw, &objs); err == nil {
		out := make([]string, 0, len(objs))
		for _, o := range objs {
			if u, ok := o["url"].(string); ok && u != "" {
				out = append(out, u)
			}
		}
		return out
	}
	return nil
}

func toInputs(inputType string, urls []string) []jobInput {
	if len(urls) == 0 {
		return nil
	}
	inputs := make([]jobInput, 0, len(urls))
	for _, u := range urls {
		inputs = append(inputs, jobInput{Type: inputType, URL: u})
	}
	return inputs
}

// DoRequest delegates to common helper.
func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

// DoResponse handles upstream response, returns taskID etc.
func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *dto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}
	_ = resp.Body.Close()

	var submitResp submitResponse
	if err := common.Unmarshal(responseBody, &submitResp); err != nil {
		taskErr = service.TaskErrorWrapper(errors.Wrapf(err, "body: %s", responseBody), "unmarshal_response_body_failed", http.StatusInternalServerError)
		return
	}

	taskID = firstNonEmpty(submitResp.JobID, submitResp.ID)
	if taskID == "" {
		taskErr = service.TaskErrorWrapper(fmt.Errorf("arcreel returned empty jobId, body: %s", responseBody),
			"invalid_response", http.StatusInternalServerError)
		return
	}

	ov := dto.NewOpenAIVideo()
	ov.ID = info.PublicTaskID
	ov.TaskID = info.PublicTaskID
	ov.CreatedAt = time.Now().Unix()
	// 对外模型名：条件路由改派过时是客户请求的源模型（见 PublicModelName），
	// 直接用 OriginModelName 会当场把「你调 A、实际跑 B」告诉客户。
	ov.Model = info.PublicModelName()
	c.JSON(http.StatusOK, ov)
	// 订单号对账（2026-10-14 用户要求）：公开单号 task_xxx 与 ArcReel 上游单号
	// gen-xxx 一起落系统日志，排查时在 newapi / ArcReel / App 三方 Ctrl-F 同一个
	// id 即可对上同一笔订单，不再靠时间+提示词猜配对。
	//
	// 参考图来源字段名与张数一并落日志（2026-10-22 丢图事故的排查盲区：
	// new-api 不留存原始请求体，这一行是「客户端到底传了什么字段名」的唯一定位点）。
	referenceSource, referenceCount := "<none>", 0
	// 归一后的下发参数（用于「任务下发明细」日志）。
	normKind, normDuration, normResolution, normRatio := "<none>", "<none>", "<none>", "<none>"
	if norm, err := getNormalizedRequest(c); err == nil && norm != nil {
		referenceSource = firstNonEmpty(norm.ReferenceSource, "<none>")
		referenceCount = norm.ReferenceCount
		normKind = norm.Kind
		normDuration = strconv.Itoa(norm.Duration)
		normResolution = firstNonEmpty(norm.Resolution, "<default>")
		normRatio = firstNonEmpty(norm.Ratio, "<default>")
	}
	logger.LogInfo(c, fmt.Sprintf("manwu 任务已提交 task_id=%s upstream_job_id=%s model=%s ref_source=%s ref_count=%d",
		info.PublicTaskID, taskID, info.OriginModelName, referenceSource, referenceCount))
	// 任务下发明细落日志（2026-11-14）：任务已提交这一刻是「网关侧最终下发内容」
	// 的**唯一**留痕点（ArcReel 之后会再归一一次，Worker 侧还会再归一一次）。
	// 三段日志合起来才能回答「订单要的 5 秒 720p 是不是真的这么跑了」。
	logger.LogInfo(c, fmt.Sprintf(
		"manwu 任务下发明细 task_id=%s upstream_job_id=%s kind=%s model=%s "+
			"duration=%s resolution=%s ratio=%s 参考图=%d",
		info.PublicTaskID,
		taskID,
		normKind,
		info.OriginModelName,
		normDuration,
		normResolution,
		normRatio,
		referenceCount,
	))
	return taskID, responseBody, nil
}

// FetchTask fetch task status
func (a *TaskAdaptor) FetchTask(baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, ok := body["task_id"].(string)
	if !ok || strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("invalid task_id")
	}
	uri := fmt.Sprintf("%s%s/%s", strings.TrimRight(baseUrl, "/"), submitPath, url.PathEscape(taskID))
	req, err := http.NewRequest(http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	return client.Do(req)
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList()
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

// ParseTaskResult maps the ArcReel job status to the unified TaskInfo.
func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	var res jobResponse
	if err := common.Unmarshal(respBody, &res); err != nil {
		return nil, errors.Wrap(err, "unmarshal task result failed")
	}

	taskResult := &relaycommon.TaskInfo{Code: 0}
	status := strings.ToLower(strings.TrimSpace(res.Status))
	switch status {
	case "queued":
		taskResult.Status = model.TaskStatusQueued
		taskResult.Progress = taskcommon.ProgressQueued
	case "assigned", "accepted", "submitting", "provider_running", "provider_succeeded", "url_validating":
		taskResult.Status = model.TaskStatusInProgress
		taskResult.Progress = taskcommon.ProgressInProgress
	case "ready":
		taskResult.Progress = taskcommon.ProgressComplete
		raw := res.resultURL()
		taskResult.ResultText = res.resultText()
		switch {
		case directResultURL(raw) != "":
			// 公网直链：直接交付。
			taskResult.Status = model.TaskStatusSuccess
			taskResult.Url = directResultURL(raw)
		case strings.TrimSpace(raw) != "":
			// ArcReel 自有托管路径（非公网、需渠道密钥）：交付有效，但由
			// new-api 的 content 代理回源，这里不吐地址。
			taskResult.Status = model.TaskStatusSuccess
		case taskResult.ResultText != "":
			// 视频反解：文本即交付物，没有媒体 URL。
			taskResult.Status = model.TaskStatusSuccess
		default:
			// ready 但什么都没给：按失败收敛，让轮询阶段退款。
			taskResult.Status = model.TaskStatusFailure
			taskResult.Reason = reasonEmptyResult
		}
	case "failed", "url_unavailable":
		taskResult.Status = model.TaskStatusFailure
		taskResult.Progress = taskcommon.ProgressComplete
		if status == "url_unavailable" {
			taskResult.Reason = firstNonEmpty(res.Error, reasonOutputUnavailable)
		} else {
			// res.Error 是 ArcReel 的**对外**文案；为空时给中性兜底，
			// 不能落到「内容审核不通过」（那会把基础设施问题谎报成内容违规）。
			taskResult.Reason = firstNonEmpty(res.Error, reasonUnknownFailure)
		}
	case "cancelled":
		taskResult.Status = model.TaskStatusFailure
		taskResult.Progress = taskcommon.ProgressComplete
		// 2026-11-13：管理员手动取消时填了失败说明 → ArcReel 把它放进
		// user_message，get_job 以 "error" 返回，这里优先透传给客户；
		// 上游没给说明（老 Worker / 未填写）时仍回落「任务已取消」。
		taskResult.Reason = firstNonEmpty(res.Error, reasonCancelled)
	default:
		// "unknown" 及无法识别的状态
		taskResult.Status = model.TaskStatusUnknown
	}
	return taskResult, nil
}

// ConvertToOpenAIVideo 把轮询同步后的 task.Data（ArcReel jobResponse 原始 JSON）
// 映射成 OpenAI video 查询响应；否则客户端永远看到 queued 无法收敛。
func (a *TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	var res jobResponse
	if err := common.Unmarshal(task.Data, &res); err != nil {
		return nil, errors.Wrap(err, "unmarshal manwu task data failed")
	}

	openAIResp := dto.NewOpenAIVideo()
	openAIResp.ID = task.TaskID
	openAIResp.Model = task.Properties.OriginModelName
	openAIResp.SetProgressStr(task.Progress)
	openAIResp.CreatedAt = task.CreatedAt
	openAIResp.CompletedAt = task.UpdatedAt
	// 文本结果以落库的 PrivateData.ResultText 为准（权威副本）；task.Data 只是上游
	// 响应的快照，经脱敏/重写后可能缺字段。反解提示词很长，更不能只靠快照。
	text := strings.TrimSpace(task.PrivateData.ResultText)

	status := strings.ToLower(strings.TrimSpace(res.Status))
	switch status {
	case "ready":
		raw := strings.TrimSpace(res.resultURL())
		if text == "" {
			text = res.resultText()
		}
		switch {
		case directResultURL(raw) != "":
			openAIResp.Status = dto.VideoStatusCompleted
			openAIResp.SetMetadata("url", directResultURL(raw))
			openAIResp.SetMetadata("media_type", inferMediaType(raw))
		case raw != "":
			// 自有托管路径：回落到 content 代理地址，客户端拿到的一定能打开。
			openAIResp.Status = dto.VideoStatusCompleted
			openAIResp.SetMetadata("url", taskcommon.BuildProxyURL(task.TaskID))
			openAIResp.SetMetadata("media_type", inferMediaType(raw))
		case text != "":
			// 反解：提示词就是全部交付物。**不给 url**——写一个指向 content 代理的
			// 占位地址会诱使客户端去拉一个根本不存在的媒体文件（代理只会 502）。
			openAIResp.Status = dto.VideoStatusCompleted
			openAIResp.SetMetadata("prompt", text)
			openAIResp.SetMetadata("media_type", "text")
		default:
			openAIResp.Status = dto.VideoStatusFailed
			openAIResp.Error = &dto.OpenAIVideoError{Code: "empty_result", Message: reasonEmptyResult}
		}
	case "failed", "url_unavailable":
		// 2026-10-18 用户拍板：对外只给 res.Error（ArcReel 的 user_message，
		// 官网拒绝类就是官网原话原样），内部诊断原文只进日志。
		// 兜底**不能**再用「内容审核不通过」——上游没给原因时那是谎报归因。
		fallback := reasonUnknownFailure
		if status == "url_unavailable" {
			// url_unavailable 是基础设施侧产物校验失败，不能归因为内容审核。
			fallback = reasonOutputUnavailable
		}
		if diag := strings.TrimSpace(res.ErrorDiagnostic); diag != "" && diag != strings.TrimSpace(res.Error) {
			// 只记日志，不进响应体。errorCode 一起带上，便于按码统计。
			logger.LogDebug(context.Background(), "manwu job failed: task=%s code=%s diagnostic=%s",
				task.TaskID, res.ErrorCode, diag)
		}
		openAIResp.Status = dto.VideoStatusFailed
		openAIResp.Error = &dto.OpenAIVideoError{
			Code:    strings.ToLower(strings.TrimSpace(res.Status)),
			Message: firstNonEmpty(res.Error, fallback),
		}
	case "cancelled":
		openAIResp.Status = dto.VideoStatusFailed
		// 与 ParseTaskResult 同口径：有管理员填写的失败说明就原样交给客户，
		// 没有则回落「任务已取消」（默认行为零变化）。
		openAIResp.Error = &dto.OpenAIVideoError{Code: "cancelled", Message: firstNonEmpty(res.Error, reasonCancelled)}
	case "queued":
		openAIResp.Status = dto.VideoStatusQueued
	case "assigned", "accepted", "submitting", "provider_running", "provider_succeeded", "url_validating":
		openAIResp.Status = dto.VideoStatusInProgress
	default:
		openAIResp.Status = dto.VideoStatusUnknown
	}

	return common.Marshal(openAIResp)
}

// ============================
// helpers
// ============================

func getNormalizedRequest(c *gin.Context) (*normalizedRequest, error) {
	v, exists := c.Get(normalizedRequestKey)
	if !exists {
		return nil, fmt.Errorf("request not found in context")
	}
	req, ok := v.(*normalizedRequest)
	if !ok {
		return nil, fmt.Errorf("invalid request type in context")
	}
	return req, nil
}

// rejectFields 拒绝该任务形态不支持、且**无法诚实执行**的字段。
//
// 口径与 Worker 侧一致（RemoteTaskAdapter 对 Gemini/Veo 的 unsupported params 直接
// 拒单）：宁可入口 400，也不要「过滤后伪装成已按请求执行」——用户会为一个没跑的
// 参数付费。
func rejectFields(req clientRequest, kind, modelName string) error {
	switch kind {
	case kindDoubaoVideo:
		// 豆包链路支持 480P/720P/1080P（2026-11-09 确认）。
		// 其它档位（2K/4K/乱写的值）显式拒绝，不做静默降级 ——
		// 用户会为一个没生效的档位付费。
		resolution := strings.TrimSpace(req.Resolution)
		if resolution != "" && normalizeDoubaoResolution(resolution) == "" {
			return fmt.Errorf("%s supports only 480P/720P/1080P resolution, got %q", modelName, resolution)
		}
		// 2.0 Mini（sd-seedance-2.0mini）官网只有 480p/720p 两档：
		// 1080P 传下去会被上游降成 720p 却照 1080P 的价收 → 显式拒绝。
		if modelName == ModelDoubao20Mini && normalizeDoubaoResolution(resolution) == "1080p" {
			return fmt.Errorf("%s supports only 480P/720P resolution, got %q", modelName, resolution)
		}
	case kindDola25Video:
		resolution := strings.TrimSpace(req.Resolution)
		if resolution != "" && !strings.EqualFold(resolution, "720p") {
			return fmt.Errorf("%s is fixed at 720p", modelName)
		}
	case kindElevenlabsVideo:
		// ElevenLabs 只卖 480p / 720p。官网还能选 1080p / 4K（**未定价**），
		// 传了显式拒绝，不静默降成 720p —— 用户会为一个没生效的档位付费。
		resolution := strings.TrimSpace(req.Resolution)
		if resolution != "" {
			if _, err := normalizeElevenlabsModelResolution(resolution, modelName); err != nil {
				return fmt.Errorf("%s supports only %s resolution, got %q",
					modelName, strings.Join(elevenlabsModelResolutions(modelName), "/"), resolution)
			}
		}
	case kindCapcutVideo:
		// CapCut 只卖 480p / 720p（两档都已定价，五档模型一致）。
		// 1080p / 4K 官网虽有，但**未定价** → 显式拒绝而不是静默降到 720p，
		// 用户会为一个没生效的档位付费。
		resolution := strings.TrimSpace(req.Resolution)
		if _, err := normalizeCapcutResolution(resolution); err != nil {
			return fmt.Errorf("%s supports only 480p/720p resolution, got %q", modelName, resolution)
		}
	case kindHiggsfieldVideo:
		// Higgsfield：分辨率**固定 720p**（本商品唯一规格）。
		// 显式传别的档位 → 显式拒绝，不静默改交付规格。
		resolution := strings.TrimSpace(req.Resolution)
		if resolution != "" && !strings.EqualFold(resolution, "720p") {
			return fmt.Errorf("%s supports only 720p resolution (fixed spec), got %q", modelName, resolution)
		}
	case kindTikTokVideo:
		// TikTok Symphony：官网**没有比例控件**（成片固定 9:16，实测 720x1280 / 360x640）
		// → 传其它比例显式拒绝（不能静默当成 9:16：用户会为一个没生效的档位付费）。
		ratio := strings.TrimSpace(req.Ratio)
		if ratio == "" {
			ratio = strings.TrimSpace(req.AspectRatio)
		}
		if ratio != "" && !strings.EqualFold(ratio, tiktokRatio) {
			return fmt.Errorf("%s supports only %s ratio, got %q", modelName, tiktokRatio, ratio)
		}
		// 分辨率不可选：实测输出固定，传 480p/720p/1080p 都是没生效的档位。
		resolution := strings.TrimSpace(req.Resolution)
		if resolution != "" && !strings.EqualFold(resolution, "720p") {
			return fmt.Errorf("%s has no resolution option (output is 9:16), got %q", modelName, resolution)
		}
		// 素材上限（2026-11-22 官网 Video 档上传弹层原文）：
		//   "Upload up to 12 reference files, with a maximum of 9 images, 3 videos,
		//    and 3 audio clips. Each video or audio clip must be 2s – 15s, and the
		//    total duration cannot exceed 15s for either type."
		// 超出显式拒绝（官网会静默丢弃超出部分 → 用户以为全参与了）。
		// ⚠️ req.Videos / req.Audios 在**原始请求**里是 json.RawMessage，
		// `len()` 数的是**字节数**不是元素个数 → 必须解成 URL 列表再数
		// （真机：1 个视频被算成 19，误报「超过 3 个」）。
		declaredVideoURLs := rawURLList(req.Videos)
		declaredAudioURLs := rawURLList(req.Audios)
		if len(declaredVideoURLs) > tiktokMaxReferenceVideos {
			return fmt.Errorf("%s supports at most %d reference videos, got %d", modelName, tiktokMaxReferenceVideos, len(declaredVideoURLs))
		}
		if len(declaredAudioURLs) > tiktokMaxReferenceAudios {
			return fmt.Errorf("%s supports at most %d reference audios, got %d", modelName, tiktokMaxReferenceAudios, len(declaredAudioURLs))
		}
		// 客户端可能把 mp4 直接放进 input_reference（URL 后缀就是形态线索）：
		// 按后缀把「混在 input_reference 里的音视频」挑出来并判上限，
		// 而不是笼统拒绝（旧实现把视频一路拒死，参考视频功能等于没有）。
		extraVideos, extraAudios := 0, 0
		for _, raw := range tiktokReferenceURLs(req.InputReference) {
			ext := strings.ToLower(strings.TrimSpace(path.Ext(raw)))
			switch ext {
			case "", ".jpg", ".jpeg", ".png", ".webp", ".bmp", ".gif", ".heic", ".heif":
				// 图片（或无后缀，交给下游按 URL 处理）
			case ".mp4", ".mov", ".webm", ".m4v":
				extraVideos++
			case ".mp3", ".wav", ".m4a", ".aac", ".ogg", ".opus", ".flac", ".aiff":
				extraAudios++
			default:
				return fmt.Errorf("%s does not support reference type %q", modelName, ext)
			}
		}
		if len(declaredVideoURLs)+extraVideos > tiktokMaxReferenceVideos {
			return fmt.Errorf("%s supports at most %d reference videos (including those in input_reference)", modelName, tiktokMaxReferenceVideos)
		}
		if len(declaredAudioURLs)+extraAudios > tiktokMaxReferenceAudios {
			return fmt.Errorf("%s supports at most %d reference audios (including those in input_reference)", modelName, tiktokMaxReferenceAudios)
		}
	case kindVeoVideo:
		if hasValue(req.Seconds) {
			return fmt.Errorf("%s is fixed-duration web Veo: seconds/duration is not supported", modelName)
		}
		if hasValue(req.Duration) {
			return fmt.Errorf("%s is fixed-duration web Veo: seconds/duration is not supported", modelName)
		}
		if strings.TrimSpace(req.Resolution) != "" {
			return fmt.Errorf("%s does not support resolution", modelName)
		}
	case kindImage:
		if hasValue(req.Seconds) || hasValue(req.Duration) {
			return fmt.Errorf("%s is an image model: seconds/duration is not supported", modelName)
		}
		if strings.TrimSpace(req.Resolution) != "" {
			return fmt.Errorf("%s does not support resolution", modelName)
		}
	case kindSeedreamImage:
		// 豆包系图片：官网只有「模型 / 比例 / 张数」三个概念，
		// 时长与分辨率都没有对应控件 → 显式拒绝，别让用户以为生效了。
		if hasValue(req.Seconds) || hasValue(req.Duration) {
			return fmt.Errorf("%s is an image model: seconds/duration is not supported", modelName)
		}
		if strings.TrimSpace(req.Resolution) != "" {
			return fmt.Errorf("%s does not support resolution", modelName)
		}
	case kindTikTokImage:
		// TikTok 图片：无时长/分辨率/比例/尺寸控件（官网 Image tab 只有模型 + 固定张数）。
		if hasValue(req.Seconds) || hasValue(req.Duration) {
			return fmt.Errorf("%s is an image model: seconds/duration is not supported", modelName)
		}
		if strings.TrimSpace(req.Resolution) != "" {
			return fmt.Errorf("%s does not support resolution", modelName)
		}
		ratio := strings.TrimSpace(req.Ratio)
		if ratio == "" {
			ratio = strings.TrimSpace(req.AspectRatio)
		}
		if ratio != "" {
			return fmt.Errorf("%s has no ratio option, got %q", modelName, ratio)
		}
		if strings.TrimSpace(req.Size) != "" {
			return fmt.Errorf("%s does not support size", modelName)
		}
	case kindReverse:
		if hasValue(req.Seconds) || hasValue(req.Duration) {
			return fmt.Errorf("%s duration is fixed by the skill and is not supported", modelName)
		}
		if strings.TrimSpace(req.Size) != "" || strings.TrimSpace(req.Ratio) != "" ||
			strings.TrimSpace(req.AspectRatio) != "" {
			return fmt.Errorf("%s produces text, so size/ratio/aspect_ratio are not supported", modelName)
		}
		if strings.TrimSpace(req.Resolution) != "" {
			return fmt.Errorf("%s does not support resolution", modelName)
		}
		// 反解只收一个参考视频：任何形态的参考图字段都不该出现（别名也算，
		// 否则客户端用 image_urls 传图会被静默忽略，任务照跑、图全丢）。
		if hasAnyReferenceImage(req) {
			return fmt.Errorf("%s accepts exactly one reference video, not images", modelName)
		}
	case kindWanI2VVideo, kindWanEditVideo:
		// 万相两条路线都是视频模型：n/count 无意义（照旧按次计费，1 请求 = 1 条视频）。
		if hasValue(req.Count) || hasValue(req.N) {
			return fmt.Errorf("%s is a video model: n/count is not supported (billed per request)", modelName)
		}
	}
	return nil
}

// resolveDuration 解析 dola seedance-2.0 时长：seconds（首选，数字或数字字符串）
// → duration → 缺省 15。口径为 **5–15 秒区间任意值真跑**：
// 区间内任意整数秒原样透传（真机实证官网后端接受任意值）；缺省或 null 视为
// 未指定；字段存在但非法（格式错误或越出 5–15）直接报错——上游 ArcReel 对
// 非法值会静默回落 15，厂商侧必须显式拒绝，避免计费时长与实际生成时长脱节。
func resolveDuration(req clientRequest, model string) (int, error) {
	seconds, found, err := parseFlexibleInt(req.Seconds)
	if err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	}
	if found {
		return validateSeedance20Duration("seconds", seconds, model)
	}

	duration, found, err := parseFlexibleInt(req.Duration)
	if err != nil {
		return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
	}
	if found {
		return validateSeedance20Duration("duration", duration, model)
	}

	return defaultDuration, nil
}

// CapCut（剪映国际版）口径常量（2026-11-13 接入）。
//
// ⚠️ 真相源在 Worker 侧 cron_video_brach/src/platforms/capcut/params.ts，
//
//	两端同口径；改口径必须三仓（new-api / ArcReel / Worker）同批改。
const (
	// capcutMinDuration / capcutMaxDuration：面板时长滑杆区间（4–15s）。
	capcutMinDuration = 4
	capcutMaxDuration = 15
	// capcutMaxDuration25：Seedance 2.5 / 2.5 Flash 的滑杆上界（真机 max=30000ms，
	// 官网 2.5 系列 4–30s）。
	capcutMaxDuration25 = 30
	// capcutDefaultDuration：面板出厂默认 5 秒。
	capcutDefaultDuration = 5
	// capcutDefaultResolution：480p 是价格基准档。
	capcutDefaultResolution = "480p"
	// capcutMaxReferenceImages：参考图上限 **30 张**（2026-11-14 用户口径：
	// 「≤30张参考图、≤5音频、≤5视频」）。
	//
	// ⚠️ 从 9 放宽到 30 是**用户口径**，不是官网真机标定值 ——
	// 官网改版后参考素材的 DOM 标记变了（`data-reference-media-tag` 不再出现），
	// 零成本标定暂时做不出来。收紧口径随时可以改回，但**放宽必须显式**。
	//
	// 超出显式拒绝，不静默截断（截断 = 客户按 30 张下单，成片里少了一张约束）。
	capcutMaxReferenceImages = 30
	// capcutMaxReferenceVideos：参考视频上限 **5 个**（2026-11-15 用户口径：
	// 「音视频上限都是 5，合计不超过 15 秒」）。
	//
	// ⚠️ 条数是**两把锁里的第一把**，第二把是 D5 的「合计 ≤15 秒」
	//（taskcommon.MaxReferenceVideoSeconds）。只改这个常量而不动时长校验，
	// 等于允许 5×15s=75s 的素材进来 —— 上游必拒。
	//
	// 2026-11-14 曾是 1（Worker 载荷 referenceVideo 是单值字段）；Worker 侧
	// 改造（videoFiles 数组）与本次上限必须同批发布，否则第 2 个视频无处可放。
	capcutMaxReferenceVideos = 5
	// capcutMaxReferenceAudios：参考音频上限 **5 个**（同上，用户口径）。
	//
	// ⚠️ 与 ArcReel 的 CAPCUT_MAX_REFERENCE_AUDIOS、Worker 的
	// capcutMaxReferenceAudios **必须同值**：任一处更窄都会变成静默丢弃
	//（上游按客户下单的条数收钱，交付却少几条参考）。
	capcutMaxReferenceAudios = 5
)

// capcutReferenceTotalSeconds 是 CapCut 参考素材的**合计**时长上限（秒）。
//
// 不新增字面量：直接取 taskcommon 的统一定义，避免「这里 15、那里 20」的第二处真值。
// 视频与音频**各自**按这个数校验（口径见设计文档 D1 的「合计」澄清）：
// 视频参与计费、音频不参与，合并计量会让客户收到与账单无关的拒单理由。
const capcutReferenceTotalSeconds = taskcommon.MaxReferenceVideoSeconds

// CapCut 三类参考素材的**下限**（官网静默处理越界素材，必须在预扣费前实测拦截）。
//
// 与 Worker 端 src/platforms/capcut/params.ts 的 CAPCUT_REFERENCE_*_BOUNDS 同口径：
//   - 音频 ≥2s：2026-11-17 生产取证，1.58s / 1.79s 四单被官网静默丢弃，2.21s 起全收；
//   - 参考图短边 ≥300px：官网 image_length_out_of_range 的 limit 下界（逐档真机标定）；
//   - 参考视频短边 ≥720px：2026-11-18 三单哈希对照，640×360 失败 / 1280×720 成功。
//
// ⚠️ 改这三个数必须三仓同批（new-api 这里 + Worker params.ts + ArcReel 说明）。
// 短边口径 min(宽,高)，竖屏 720×1280 不被误杀。
const (
	capcutMinReferenceAudioSeconds   = 2
	capcutMinReferenceImageShortSide = 300
	capcutMinReferenceVideoShortSide = 720
)

// capcutRefVideoSecondsContextKey 保存 validate 阶段探测出的参考视频计费总秒数。
//
// 为什么不能到 EstimateBilling 再探测：那里没有错误返回值，探测失败时
// 只能按 0 秒算 = 白送；而且探测要下载素材，不该在计费回调里做。
// 与 erchun / hailuo 同一条取舍。
const capcutRefVideoSecondsContextKey = "manwu_capcut_ref_video_seconds"

// capcutRefVideoSeconds 读回 validate 阶段存的参考视频计费总秒数（0 = 没有）。
func capcutRefVideoSeconds(c *gin.Context) int {
	if c == nil {
		return 0
	}
	value, ok := c.Get(capcutRefVideoSecondsContextKey)
	if !ok {
		return 0
	}
	seconds, ok := value.(int)
	if !ok || seconds <= 0 {
		return 0
	}
	return seconds
}

// capcut720PRatios：720p 相对 480p 基准价的倍率（2026-11-13 定价口径）。
//
// ModelPrice 只能配一个数（480p 基准），720p 由 EstimateBilling 的 size 倍率乘回。
// ⚠️ 改价时 ModelPrice 与本表必须同时改，否则两档价会错位。
//
// ⚠️ 2.5 Flash 的倍率是 **2.0**（与 2.0 档、2.5 档一致 —— 用户口径：
// 「2.5 flash 定价和 2.0 一致，2.0 的 720p 倍率是 2」）。
var capcut720PRatios = map[string]float64{
	ModelCapcut20Mini:  1.5,
	ModelCapcut20Fast:  1.5,
	ModelCapcut20:      2.0,
	ModelCapcut25:      2.0,
	ModelCapcut25Flash: 2.0,
}

// capcutMaxDurations 是各档的滑杆上界（秒）。
//
// ⚠️ 刻意用**表驱动**而不是 `if model == ModelCapcut25`：
// 公开名 `cp-seedance-2.5flash` 包含子串 `cp-seedance-2.5`，任何
// strings.Contains / 前缀匹配的写法都会把 2.5 Flash 误判成 2.5 档
// （时长上界、分辨率倍率都跟着错）。查表 = 精确匹配，天然免疫。
//
// 2.5 与 2.5 Flash 都是 30 秒（官网 2.5 系列 4–30s）；其余档 15 秒。
var capcutMaxDurations = map[string]int{
	ModelCapcut25:      capcutMaxDuration25,
	ModelCapcut25Flash: capcutMaxDuration25,
	ModelCapcut20:      capcutMaxDuration,
	ModelCapcut20Fast:  capcutMaxDuration,
	ModelCapcut20Mini:  capcutMaxDuration,
}

// capcutMaxDurationFor 返回该模型的滑杆上界（2.5 / 2.5 Flash = 30 秒，其余 15 秒）。
//
// 查表 + 默认回落：未登记的模型按最窄档（15 秒）处理 —— 宁可少卖，
// 也不能因为一个没登记的模型名就放宽到 30 秒。
func capcutMaxDurationFor(model string) int {
	if maxDuration, ok := capcutMaxDurations[model]; ok {
		return maxDuration
	}
	return capcutMaxDuration
}

// capcutResolutionRatio 返回分辨率倍率（480p = 1）。
func capcutResolutionRatio(model, resolution string) float64 {
	if strings.ToLower(strings.TrimSpace(resolution)) != "720p" {
		return 1
	}
	if ratio, ok := capcut720PRatios[model]; ok {
		return ratio
	}
	return 1
}

// normalizeCapcutResolution 归一分辨率：480p / 720p，空 = 默认 480p。
//
// 1080p / 4K 官网虽然有（且 2.0 / 2.5 可选），但**没有定价** → 显式 400，
// 不能静默降级（客户按 1080p 下单却收到 480p = 错交付）。
func normalizeCapcutResolution(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return capcutDefaultResolution, nil
	case "480p":
		return "480p", nil
	case "720p":
		return "720p", nil
	default:
		return "", fmt.Errorf("resolution must be 480p or 720p, got %s", raw)
	}
}

// validateCapcutDuration 校验 CapCut 时长：4–15 秒（2.5 / 2.5 Flash 到 30 秒）区间内任意整数秒。
func validateCapcutDuration(field string, value int, model string) (int, error) {
	maxDuration := capcutMaxDurationFor(model)
	if value < capcutMinDuration || value > maxDuration {
		return 0, fmt.Errorf("%s must be between %d and %d for %s, got %d",
			field, capcutMinDuration, maxDuration, model, value)
	}
	return value, nil
}

// resolveCapcutDuration 解析 CapCut 时长：seconds → duration → 缺省 5。
//
// ⚠️ 区间内**原样透传**（不吸附、不回落）：官网滑杆是连续值，
//
//	回落成 5 秒等于把用户买的长片变成短片（账实不符）。
func resolveCapcutDuration(req clientRequest, model string) (int, error) {
	seconds, found, err := parseFlexibleInt(req.Seconds)
	if err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	}
	if found {
		return validateCapcutDuration("seconds", seconds, model)
	}

	duration, found, err := parseFlexibleInt(req.Duration)
	if err != nil {
		return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
	}
	if found {
		return validateCapcutDuration("duration", duration, model)
	}

	return capcutDefaultDuration, nil
}

// ── TikTok Symphony（图生视频）参数口径（Worker 真机 2026-11-15 实测）──
//
//   - 时长：官网原生下拉**只三档** 5 / 10 / 12 秒，单档 5s 是默认值；
//   - 比例：官网**无比例控件**，成片固定 9:16（实测成片 720x1280 / 360x640）；
//   - 分辨率：不可选（实测固定输出）；
//   - 参考图：≤9 张（Video 档弹层 "a maximum of 9 images"，见下方常量注释）；
//   - 计费单位：官网按 credits（5s 成片 = 5 credits，实测余额 400 → 390）。
//
// ⚠️ 非法档位一律**显式拒绝**：回落 5 秒等于把用户买的长片做成短片（账实不符）。
const (
	// tiktokMaxReferenceImages 是官网 Video 档能收的参考图上限。
	//
	// ⚠️ 2026-11-22 真机取证（官网 Video 档上传弹层原文）：
	//   "Upload up to 12 reference files, with a maximum of 9 images, 3 videos,
	//    and 3 audio clips. Each video or audio clip must be 2s – 15s, and the
	//    total duration cannot exceed 15s for either type."
	// → **9 张图**（旧值 4 读的是 Agent 档的 "Upload up to 4 images"，两档文案不同）。
	tiktokMaxReferenceImages = 9
	// tiktokMaxReferenceVideos / Audios：官网 Video 档原文 "3 videos, and 3 audio clips"。
	tiktokMaxReferenceVideos = 3
	tiktokMaxReferenceAudios = 3
	// tiktokRatio 是唯一可交付的比例（官网只出 9:16）。
	tiktokRatio = "9:16"
)

// TikTok 时长白名单（**逐模型不同**，2026-11-22 老板口径）。
//
//   - 1.5 Pro / Symphony 档：官网原生 5 / 10 / 12 秒；
//   - 2.0 系列（Fast / 标准）：4–15 秒逐秒。
//
// 与 Worker 侧同源（src/platforms/tiktok/params.ts 的
// TIKTOK_DURATION_WHITELIST_SYMPHONY / _20）。合成一张表会两头都错：
// 2.0 档被挡在 12 秒上限外，或 1.5 Pro 档被放进官网没有的秒数。
var (
	tiktokDurationWhitelistSymphony = []int{5, 10, 12}
	tiktokDurationWhitelist20       = []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
)

// tiktokDefaultDuration 是缺省时长（官网默认档，两个模型族一致）。
const tiktokDefaultDuration = 5

// tiktokDurationWhitelistFor 按模型取时长白名单。
func tiktokDurationWhitelistFor(model string) []int {
	switch strings.TrimSpace(model) {
	case ModelTiktok20Fast, ModelTiktok20:
		return tiktokDurationWhitelist20
	default:
		return tiktokDurationWhitelistSymphony
	}
}

// validateHiggsfieldResolution 校验「分辨率固定 720p」这一商品规格。
// 空值 / 720 / 720P 通过（缺省即 720p）；其余档位显式拒绝，
// **绝不静默降成 720p 交付**（用户会为一个没生效的档位付费）。
func validateHiggsfieldResolution(raw string) error {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "720", "720P":
		return nil
	}
	return fmt.Errorf("resolution must be 720p (fixed spec), got %q", raw)
}

// resolveHiggsfieldDuration 归一 Higgsfield 时长：seconds → duration → 缺省 5 秒；
// 允许区间 4–30 秒（官网滑杆 aria-valuemin=4 / aria-valuemax=30）。
// 区间外**显式拒绝**，不吸附、不回落。
func resolveHiggsfieldDuration(req clientRequest) (int, error) {
	value := 0
	found := false
	if seconds, has, err := parseFlexibleInt(req.Seconds); err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	} else if has {
		value, found = seconds, true
	}
	if !found {
		if duration, has, err := parseFlexibleInt(req.Duration); err != nil {
			return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
		} else if has {
			value, found = duration, true
		}
	}
	if !found {
		return 5, nil
	}
	if value < 4 || value > 30 {
		return 0, fmt.Errorf("duration must be between 4 and 30 seconds, got %d", value)
	}
	return value, nil
}

// resolveTikTokDuration 归一时长：seconds → duration → 缺省 5 秒；
// 白名单外**显式拒绝**（不回落、不吸附）。
func resolveTikTokDuration(req clientRequest, model string) (int, error) {
	whitelist := tiktokDurationWhitelistFor(model)
	seconds, found, err := parseFlexibleInt(req.Seconds)
	if err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	}
	if found {
		return validateTikTokDuration("seconds", seconds, whitelist)
	}
	duration, found, err := parseFlexibleInt(req.Duration)
	if err != nil {
		return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
	}
	if found {
		return validateTikTokDuration("duration", duration, whitelist)
	}
	// 缺省恒为 5 秒（官网默认档），**不能**取白名单首项 ——
	// 2.0 档白名单首项是 4 秒（范围下界），那不是「默认」。
	return tiktokDefaultDuration, nil
}

// validateTikTokDuration 校验时长是否在该模型的白名单内。
func validateTikTokDuration(field string, value int, whitelist []int) (int, error) {
	for _, d := range whitelist {
		if value == d {
			return value, nil
		}
	}
	return 0, fmt.Errorf("%s must be one of %s seconds, got %d", field, formatDurationWhitelist(whitelist), value)
}

// formatDurationWhitelist 把白名单格式化成 "4-15" / "5/10/12"。
func formatDurationWhitelist(whitelist []int) string {
	if len(whitelist) == 0 {
		return ""
	}
	if len(whitelist) > 2 && whitelist[len(whitelist)-1]-whitelist[0] == len(whitelist)-1 {
		return fmt.Sprintf("%d-%d", whitelist[0], whitelist[len(whitelist)-1])
	}
	parts := make([]string, 0, len(whitelist))
	for _, d := range whitelist {
		parts = append(parts, strconv.Itoa(d))
	}
	return strings.Join(parts, "/")
}

// splitTiktokAvReferences 把 input_reference 里的**视频/音频 URL** 拆到 req.Videos /
// req.Audios，并从 input_reference 里移除（图片解析就不再把它们当图处理）。
//
// 为什么必须在图片解析前做：resolveReferenceImagesWithLimit 只看「是不是 URL」，
// 不查后缀 → mp4 会被当成参考图一路传给 Worker，Worker 拿它进图片槽，
// 官网静默丢弃，用户白付一次（2026-11-22 放开参考视频时发现）。
func splitTiktokAvReferences(req *clientRequest) {
	urls := tiktokReferenceURLs(req.InputReference)
	if len(urls) == 0 {
		return
	}
	kept := make([]string, 0, len(urls))
	var videos, audios []string
	// 已有的 videos/audios 字段也并进来（两个入口都能用）
	var existingVideos, existingAudios []string
	if len(req.Videos) > 0 {
		_ = common.Unmarshal(req.Videos, &existingVideos)
	}
	if len(req.Audios) > 0 {
		_ = common.Unmarshal(req.Audios, &existingAudios)
	}
	videos = append(videos, existingVideos...)
	audios = append(audios, existingAudios...)
	for _, u := range urls {
		ext := strings.ToLower(strings.TrimSpace(path.Ext(strings.SplitN(u, "?", 2)[0])))
		switch ext {
		case ".mp4", ".mov", ".webm", ".m4v":
			videos = append(videos, u)
		case ".mp3", ".wav", ".m4a", ".aac", ".ogg", ".opus", ".flac", ".aiff":
			audios = append(audios, u)
		default:
			kept = append(kept, u)
		}
	}
	if len(kept) == len(urls) {
		return // 没有音视频要拆
	}
	if len(videos) > 0 {
		if encoded, err := common.Marshal(videos); err == nil {
			req.Videos = encoded
		}
	}
	if len(audios) > 0 {
		if encoded, err := common.Marshal(audios); err == nil {
			req.Audios = encoded
		}
	}
	if len(kept) == 0 {
		req.InputReference = nil
		return
	}
	if encoded, err := common.Marshal(kept); err == nil {
		req.InputReference = encoded
	}
}

// tiktokReferenceURLs 从 input_reference 原始 JSON 里取 URL 列表
// （只用于**后缀**判形态；真正的图片解析仍走共享层）。
func tiktokReferenceURLs(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var items []string
	if err := json.Unmarshal(raw, &items); err == nil {
		return items
	}
	var objs []map[string]any
	if err := json.Unmarshal(raw, &objs); err == nil {
		out := make([]string, 0, len(objs))
		for _, o := range objs {
			for _, key := range []string{"url", "image_url", "video_url"} {
				if v, ok := o[key].(string); ok && v != "" {
					out = append(out, v)
					break
				}
			}
		}
		return out
	}
	return nil
}

// ── CapCut 参考素材：图片 / 视频 / 音频全量透传 ──────────────────────
//
// 真相源与口径：
//   - 官网素材口 accept = "image/*,video/*,audio/*,.tif,.tiff,.mp3,.wav"，
//     多模态参考模式（面板第二个 tab）下官网能接音视频参考；
//   - 2026-11-14 真机标定：4 秒 mp4 上传后页面出现
//     data-reference-media-tag-type="video" 节点，6 秒内变 loaded，无报错。
//
// 口径演进（两次反转，别再改回去）：
//   - 2026-11-14：图片透传 / 音频**静默丢弃** / 视频**显式 400** → 当日放开视频、上限 1；
//   - 2026-11-15：用户口径反转为「三类都要真的进成片」→ 音频不再丢弃，视频上限 5。
//     代价与约束见 docs/design-capcut-reference-audio-video.md（D1/D4/D5）。
//
// ⚠️ 为什么不能继续「静默丢音频」：静默丢 = 客户按带音频下单却拿到没有音频
// 参考的片，与 2026-10-22 丢图事故同型（客户以为传了、我们以为没传，事后无法对账）。

// capcutMediaEntry 是 media 数组里的一个素材条目。
type capcutMediaEntry struct {
	Type string
	URL  string
}

// capcutMediaTypes 是 media 数组里本链路关心的 type 取值。
const (
	capcutMediaTypeImage = "reference_image"
	capcutMediaTypeVideo = "reference_video"
	capcutMediaTypeAudio = "reference_audio"
)

// parseCapcutMediaEntries 解析 media 数组（只取本链路关心的三种 type）。
//
// 形态兼容：
//   - [{"type": "reference_audio", "url": "..."}]
//   - [{"type": "reference_audio", "path": "..."}]（无 url）
//   - [{"type": "reference_audio", "file": {"url": "..."}}]
//
// ⚠️ 不认识的 type **静默跳过**（不报错）：media 里可能塞 first_frame /
// last_frame 这类我们不处理的类型，为它们报错会误伤客户的合法请求。
func parseCapcutMediaEntries(raw json.RawMessage) ([]capcutMediaEntry, error) {
	if !hasValue(raw) {
		return nil, nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(trimmed, "[") {
		// media 必须是数组；给别的形态（对象/字符串）不报错也不处理 ——
		// 解析失败当成「没传」，避免为形态问题拒掉客户请求。
		return nil, nil
	}
	var elements []map[string]any
	if err := common.Unmarshal(raw, &elements); err != nil {
		return nil, nil
	}
	entries := make([]capcutMediaEntry, 0, len(elements))
	for _, element := range elements {
		if element == nil {
			continue
		}
		mediaType, _ := element["type"].(string)
		mediaType = strings.TrimSpace(mediaType)
		switch mediaType {
		case capcutMediaTypeImage, capcutMediaTypeVideo, capcutMediaTypeAudio:
		default:
			continue
		}
		url := ""
		if v, ok := element["url"].(string); ok {
			url = strings.TrimSpace(v)
		}
		if url == "" {
			if file, ok := element["file"].(map[string]any); ok {
				if v, ok := file["url"].(string); ok {
					url = strings.TrimSpace(v)
				}
			}
		}
		// ⚠️ 缺 URL 的条目**保留**（URL 为空串）而不是丢弃：
		// 丢弃会让「只有 path 没有 url」的素材从计数里彻底消失，于是
		// 「客户传了 1 条音频、我们下发 0 条」既不算丢、也不报错。
		// 保留下来由 resolveCapcutReferenceMaterials 判 400（2026-11-15）。
		entries = append(entries, capcutMediaEntry{Type: mediaType, URL: url})
	}
	return entries, nil
}

// parseCapcutMetadataMediaEntries 解析 **metadata 里**的 media 数组。
//
// 有赞 / 万相链路的素材有三处落点（middleware/seedance_route.go 的
// hasUnsupportedMedia 就是按这三处扫的）：
//   - metadata.media
//   - metadata.input.media（ArcReel 的 Wan3 形状）
//
// ⚠️ 顶层 metadata.media 与 metadata.input.media 都要扫 —— 只扫一处的话，
// 客户端把参考视频塞进另一个形状就绕过了「显式拒绝」，变成静默丢。
func parseCapcutMetadataMediaEntries(metadata map[string]any) []capcutMediaEntry {
	if len(metadata) == 0 {
		return nil
	}
	entries := make([]capcutMediaEntry, 0)
	collect := func(raw any) {
		if raw == nil {
			return
		}
		encoded, err := json.Marshal(raw)
		if err != nil {
			return
		}
		parsed, err := parseCapcutMediaEntries(encoded)
		if err != nil {
			return
		}
		entries = append(entries, parsed...)
	}
	collect(metadata["media"])
	if input, ok := metadata["input"].(map[string]any); ok {
		collect(input["media"])
	}
	return entries
}

// capcutReferenceAudit 汇总一次请求里的参考素材处置结果，用于**留痕**。
//
// ⚠️ 为什么要留痕：2026-11-14 那次「静默丢音频」的全部安全感都来自这行日志
// （客户以为传了、我们以为没传，事后只能靠它证明「到底传了什么、我们保留了几个」）。
// 现在音频不再丢，但这行仍然是排查「客户说传了 3 条音频、成片只体现 2 条」的
// 第一手证据 —— 计数变了就能立刻判断是网关少收还是下游少传。
type capcutReferenceAudit struct {
	ImageCount int
	AudioCount int
	VideoCount int
	// AudioSources / VideoSources 记录来源字段，方便定位是哪个形态传进来的。
	AudioSources []string
	VideoSources []string
}

// auditLog 渲染成一行日志。
func (a capcutReferenceAudit) auditLog(model string) string {
	return fmt.Sprintf(
		"manwu capcut 参考素材审计：model=%s 参考图=%d 视频=%d(来源=%s) 音频=%d(来源=%s)",
		model, a.ImageCount, a.VideoCount,
		firstNonEmpty(strings.Join(a.VideoSources, ","), "<none>"),
		a.AudioCount,
		firstNonEmpty(strings.Join(a.AudioSources, ","), "<none>"),
	)
}

// resolveCapcutReferenceMaterials 归一 CapCut 请求里的参考素材。
//
// 返回值：
//   - images：**只含图片**的 URL 列表（进 inputs 的 reference_image 槽）；
//   - videos：**只含视频**的 URL 列表（进 inputs 的 reference_video 槽）；
//   - audios：**只含音频**的 URL 列表（进 inputs 的 reference_audio 槽）；
//   - audit：处置审计（用于日志）。
//   - err：数量超限 / 素材缺 URL 时返回错误（显式 400）。
//
// 三条处置规则（2026-11-15 用户口径，本函数是网关侧唯一裁决点）：
//
//	图片 → 透传（上限 30 张）；
//	视频 → 透传（上限 5 条 + 合计 ≤15s，时长在调用方校验）；
//	音频 → 透传（上限 5 条 + 合计 ≤15s，时长在调用方校验）。
//
// ⚠️ 三条都不用「静默截断」：截断 = 客户按 5 条下单、成片只体现 3 条约束，
// 而且账单看起来完全正常，事后无从发现。超限一律 400，让客户自己决定删哪条。
func resolveCapcutReferenceMaterials(req clientRequest, model string) ([]string, []string, []string, capcutReferenceAudit, error) {
	audit := capcutReferenceAudit{}
	// ① 图片：走顶层那 14 个别名（resolveReferenceImages 已在公共段解析过，
	//    这里只做上限复核 —— 公共段用的是全局 10 张上限，CapCut 要 30 张）。
	//
	// ⚠️ 注意：公共段 resolveReferenceImages 的全局上限是 maxReferenceImages=10，
	//    **大于 10 张的 CapCut 请求会在公共段就被拒**（早于 CapCut 分支）。
	//    所以 CapCut 的 30 张上限要在这里**提前**生效 —— 见调用点顺序。
	//
	// ② media 数组里的图片：也认（客户端常把全部素材塞进 media）。
	mediaEntries, err := parseCapcutMediaEntries(req.Media)
	if err != nil {
		return nil, nil, nil, audit, err
	}
	// ②' metadata.media / metadata.input.media —— 素材的另两处落点。
	mediaEntries = append(mediaEntries, parseCapcutMetadataMediaEntries(req.Metadata)...)

	// ③ 顶层音频字段（audios / audio）。
	//
	// ⚠️ **不能吞掉 parseStringList 的 error**：`audios:[{"path":"..."}]`
	//    这种「只有 path 没有 url」的形态会让它返回错误，吞掉就变成静默丢，
	//    而客户是按「带音频」下的单。
	topAudioURLs, audioErr := parseStringList(req.Audios)
	if audioErr != nil {
		return nil, nil, nil, audit, fmt.Errorf(
			"%s reference audio must carry a url (only URL-type audio is supported): %w", model, audioErr)
	}
	if single := strings.TrimSpace(string(req.Audio)); single != "" {
		parsed, singleErr := parseStringList(req.Audio)
		if singleErr != nil {
			return nil, nil, nil, audit, fmt.Errorf(
				"%s reference audio must carry a url (only URL-type audio is supported): %w", model, singleErr)
		}
		topAudioURLs = append(topAudioURLs, parsed...)
	}
	if len(topAudioURLs) > 0 {
		audit.AudioSources = append(audit.AudioSources, "audios/audio")
	}

	// ④ 视频：顶层 videos / video + media 里的 reference_video。
	topVideoURLs, videoErr := parseStringList(req.Videos)
	if videoErr != nil {
		return nil, nil, nil, audit, fmt.Errorf(
			"%s reference video must carry a url (only URL-type video is supported): %w", model, videoErr)
	}
	if single := strings.TrimSpace(string(req.Video)); single != "" {
		parsed, singleErr := parseStringList(req.Video)
		if singleErr != nil {
			return nil, nil, nil, audit, fmt.Errorf(
				"%s reference video must carry a url (only URL-type video is supported): %w", model, singleErr)
		}
		topVideoURLs = append(topVideoURLs, parsed...)
	}
	if len(topVideoURLs) > 0 {
		audit.VideoSources = append(audit.VideoSources, "videos/video")
	}

	// media 里的三类分别归类（顺序 = media 数组里的出现顺序）。
	//
	// ⚠️ 图片缺 URL 时**跳过**（与历史行为一致）：CapCut 的图片主路径是顶层
	//    别名，media 里的图片是补充形态，为它报错会误伤既有客户；
	//    音视频缺 URL 则必须**计入条数**，好让下面的「缺 URL」判据抓到它。
	mediaImages := make([]string, 0, len(mediaEntries))
	mediaVideos := make([]string, 0, len(mediaEntries))
	mediaAudios := make([]string, 0, len(mediaEntries))
	mediaVideoEntries, mediaAudioEntries := 0, 0
	for _, entry := range mediaEntries {
		switch entry.Type {
		case capcutMediaTypeImage:
			if entry.URL != "" {
				mediaImages = append(mediaImages, entry.URL)
			}
		case capcutMediaTypeAudio:
			mediaAudioEntries++
			if entry.URL != "" {
				mediaAudios = append(mediaAudios, entry.URL)
			}
		case capcutMediaTypeVideo:
			mediaVideoEntries++
			if entry.URL != "" {
				mediaVideos = append(mediaVideos, entry.URL)
			}
		}
	}
	if mediaAudioEntries > 0 {
		audit.AudioSources = append(audit.AudioSources, "media")
	}
	if mediaVideoEntries > 0 {
		audit.VideoSources = append(audit.VideoSources, "media")
	}

	// 顶层在前、media 在后（客户端把主素材放顶层、补充放 media 是常见形态）。
	audioURLs := append(topAudioURLs, mediaAudios...)
	videoURLs := append(topVideoURLs, mediaVideos...)
	// 条数 = 「识别到的条目数」，含缺 URL 的条目 —— 只数 URL 会让缺 URL 的素材
	// 从计数里消失，于是「客户传了 3 条、我们下发 2 条」查不出来。
	audit.AudioCount = len(topAudioURLs) + mediaAudioEntries
	audit.VideoCount = len(topVideoURLs) + mediaVideoEntries

	// ⑤ 参考视频：条数上限 → 缺 URL → 参考音频同两条 → 图片上限。
	//
	// 缺 URL 的判据（2026-11-15 补）：`len(videoURLs) != audit.VideoCount` 表示
	// 有素材被识别到、但拿不到可下发的 URL（只有 path）。new-api 只下发 URL，
	// 静默放过会让客户按「带视频」下单却拿到没有视频的片。
	if audit.VideoCount > capcutMaxReferenceVideos {
		return nil, nil, nil, audit, fmt.Errorf(
			"%s accepts at most %d reference videos, got %d",
			model, capcutMaxReferenceVideos, audit.VideoCount,
		)
	}
	if len(videoURLs) != audit.VideoCount {
		return nil, nil, nil, audit, fmt.Errorf(
			"%s reference video #%d is missing url; only URL-type reference video is supported",
			model, len(videoURLs)+1,
		)
	}

	// ⑥ 参考音频：同两条判据（条数上限 5，缺 URL 显式 400）。
	if audit.AudioCount > capcutMaxReferenceAudios {
		return nil, nil, nil, audit, fmt.Errorf(
			"%s accepts at most %d reference audios, got %d",
			model, capcutMaxReferenceAudios, audit.AudioCount,
		)
	}
	if len(audioURLs) != audit.AudioCount {
		return nil, nil, nil, audit, fmt.Errorf(
			"%s reference audio #%d is missing url; only URL-type reference audio is supported",
			model, len(audioURLs)+1,
		)
	}

	// ⑦ 图片上限复核（CapCut 口径 30 张）。
	audit.ImageCount = len(mediaImages)
	if audit.ImageCount > capcutMaxReferenceImages {
		return nil, nil, nil, audit, fmt.Errorf(
			"%s accepts at most %d reference images, got %d",
			model, capcutMaxReferenceImages, audit.ImageCount,
		)
	}

	return mediaImages, videoURLs, audioURLs, audit, nil
}

// resolveWanDuration 解析万相（图生/编辑）时长：seconds → duration → 缺省 5。
// 口径 5–15 秒逐秒（与 Worker 侧 TONGYIWAN_UNLIMITED_VIDEO_PROFILE.durations 同源），
// 越界显式报错 —— ArcReel 侧对非法值会静默回落 5，厂商侧必须显式拒绝，
// 否则「要 30 秒」的用户会按默认价拿到 5 秒片子。
func resolveWanDuration(req clientRequest) (int, error) {
	seconds, found, err := parseFlexibleInt(req.Seconds)
	if err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	}
	if found {
		return validateWanDuration("seconds", seconds)
	}

	duration, found, err := parseFlexibleInt(req.Duration)
	if err != nil {
		return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
	}
	if found {
		return validateWanDuration("duration", duration)
	}

	return wanDefaultDuration, nil
}

func validateWanDuration(field string, value int) (int, error) {
	if value < wanMinDuration || value > wanMaxDuration {
		return 0, fmt.Errorf("%s must be between %d and %d seconds, got %d", field, wanMinDuration, wanMaxDuration, value)
	}
	return value, nil
}

// resolveWanResolution 解析万相分辨率：未指定返回空串（ArcReel 回落 720P，
// 与 Worker defaultResolution 一致）；指定了就必须是 720P/1080P（大小写不敏感）。
func resolveWanResolution(req clientRequest) (string, error) {
	raw := strings.TrimSpace(req.Resolution)
	if raw == "" {
		return "", nil
	}
	normalized := strings.ToUpper(raw)
	if !wanAllowedResolutions[normalized] {
		return "", fmt.Errorf("resolution must be one of 720P/1080P, got %q", raw)
	}
	return normalized, nil
}

// normalizeSeedreamImageRatio 把客户端各种写法归一到豆包系官网的图片比例八档。
// 返回空串 = 不在白名单（调用方负责 400，**不回落默认值**）。
//
// 归一规则：
//   - `auto` / `自适应` → 官网文案「自动」（官网出厂默认档）；
//   - `16/9`、`16：9`、`16x9` 统一成 `16:9`（同 normalizePicsartRatio 的思路）。
//
// ⚠️ 白名单是**图片专用**八档（多了 2:3 / 3:2、少了 21:9），
// 与视频侧的 allowedRatios / allowedDoubaoRatios 不是同一张表。
func normalizeSeedreamImageRatio(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	lower := strings.ToLower(strings.ReplaceAll(text, " ", ""))
	switch lower {
	case "auto", "自适应", "自动比例":
		return "自动"
	}
	normalized := strings.NewReplacer("：", ":", "/", ":", "x", ":", "×", ":").Replace(lower)
	if !allowedSeedreamImageRatios[normalized] {
		return ""
	}
	return normalized
}

// normalizePicsartRatio 把客户端各种写法归一到 Picsart 官网的六档比例。
// 返回空串 = 不在白名单（调用方负责 400，**不回落默认值**）。
//
// 归一规则与 Worker 侧 src/platforms/picsart/params.ts 的
// normalizePicsartAspectRatio 同口径：`auto` / `自适应` 都收敛到官网的 `adaptive`，
// `16/9`、`16：9`、`16x9` 统一成 `16:9`。
func normalizePicsartRatio(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	lower := strings.ToLower(strings.ReplaceAll(text, " ", ""))
	switch lower {
	case "auto", "adaptive", "自适应", "自适应比例":
		return "adaptive"
	}
	normalized := strings.NewReplacer("：", ":", "/", ":", "x", ":", "×", ":").Replace(lower)
	if !picsartAllowedRatios[normalized] {
		return ""
	}
	return normalized
}

// doubaoFastBaseYuanPerSecond / doubaoFast720pYuanPerSecond 是 seedance-2.0fast
// 的对外秒价（2026-12-22 用户口径）。
//
// ModelPrice 只能写 480p 基准单价（元/秒），720p 由 doubaoFast720PRatio 乘回去。
// ⚠️ 与 megabyai 的 seedance-2.0-fast-m1 同价同档：兜底后客户账单不变，
// 两处价表必须长期一致（megaSide 改价时这里也要改）。
const (
	doubaoFastBaseYuanPerSecond     = 0.11
	doubaoFast720pYuanPerSecond     = 0.18
	doubaoStandardBaseYuanPerSecond = 0.13
	doubaoStandard720pYuanPerSecond = 0.25
)

// doubaoStandard720PRatio 返回两档豆包 2.0 的分辨率倍率（480p = 1）。
//
// fast（seedance-2.0fast）：0.18/0.11 ≈ 1.6364
// 标准（seedance-2-0）：   0.25/0.13 ≈ 1.9231
//
// 未归一/空分辨率也回 1.0：归一阶段已把空值显式落成 480p，
// 真到这里还是空只能是上下文缺失，按最低档收比凭空溢价安全。
func doubaoStandard720PRatio(model, resolution string) float64 {
	if strings.ToLower(strings.TrimSpace(resolution)) != "720p" {
		return 1
	}
	switch model {
	case ModelDoubao20:
		return doubaoStandard720pYuanPerSecond / doubaoStandardBaseYuanPerSecond
	default:
		return doubaoFast720pYuanPerSecond / doubaoFastBaseYuanPerSecond
	}
}

// rejectDoubaoFastAvReferences 拒掉参考视频/音频。
//
// 豆包这条链路只收图片：旧实现把顶层 videos/audios **静默丢掉**（客户以为
// 传了参考素材，实际是纯文生；还要为不存在的素材付费）—— 同「丢图事故」同型。
// 新商品口径直接 400：要么只传图，要么换支持视频的模型。
//
// 同时覆盖四种写法：顶层 video/videos、顶层 audio/audios、media 数组、
// metadata.media / metadata.input.media（与 CapCut 素材审计同一批解析器）。
func rejectDoubaoStandardAvReferences(req clientRequest, modelName string) error {
	hasAV := hasValue(req.Video) || hasValue(req.Videos) || hasValue(req.Audio) || hasValue(req.Audios)
	mediaEntries, _ := parseCapcutMediaEntries(req.Media)
	for _, entry := range mediaEntries {
		if entry.Type == capcutMediaTypeVideo || entry.Type == capcutMediaTypeAudio {
			hasAV = true
		}
	}
	for _, entry := range parseCapcutMetadataMediaEntries(req.Metadata) {
		if entry.Type == capcutMediaTypeVideo || entry.Type == capcutMediaTypeAudio {
			hasAV = true
		}
	}
	if hasAV {
		return fmt.Errorf("%s accepts reference images only (no reference video/audio)", modelName)
	}
	return nil
}

// normalizeDoubaoResolution 把分辨率归一成豆包链路的档位字面量（480p/720p/1080p）。
//
// 返回空串 = 未指定（不下发键，保持官网当前档位）或不在支持集合（调用方 400）。
// 支持 480P/720P/1080P 三档（2026-11-09 确认）。
// ⚠️ 单一模型可以更窄：seedance-2.0fast 只卖 480p/720p（见 kindDoubaoVideo 分支）。
func normalizeDoubaoResolution(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "AUTO":
		return ""
	case "480", "480P":
		return "480p"
	case "720", "720P":
		return "720p"
	case "1080", "1080P":
		return "1080p"
	}
	return ""
}

// resolvePicsartResolution 解析分辨率：只认 480P/720P（大小写不敏感）。
//
// 缺省给 720P 而不是空：Picsart 官网默认档是 1080P，本商品**不开放 1080P**，
// 不下发就会让官网出客户没买的档（更慢、也没溢价）。这与「不编造用户没选的值」
// 不冲突 —— 开放集合里必须有确定默认，否则默认值落在开放集合之外。
func resolvePicsartResolution(req clientRequest) (string, error) {
	raw := strings.TrimSpace(req.Resolution)
	if raw == "" {
		return picsartDefaultResolution, nil
	}
	normalized := strings.ToUpper(strings.ReplaceAll(raw, " ", ""))
	if !picsartAllowedResolutions[normalized] {
		return "", fmt.Errorf("resolution must be one of 480P/720P, got %q", raw)
	}
	return normalized, nil
}
func resolveReferenceVideos(req clientRequest) ([]string, error) {
	videos, err := resolveVideos(req)
	if err != nil {
		return nil, err
	}
	if len(videos) != 1 {
		return nil, fmt.Errorf("video edit requires exactly one reference video, got %d", len(videos))
	}
	return videos, nil
}

// checkWanEditReferenceVideoSeconds 校验编辑链路的主视频单条时长 ≤15 秒。
//
// 为什么只作用于编辑链路：万相编辑的输出时长「跟随主视频」，主视频超长会让上游
// 要么直接拒（客户白等一轮退款）、要么按超长时长跑（成本与报价脱节）。
// 而 kindReverse 的视频反解是「从长视频里提取提示词」，长素材是正当输入，
// 给它加 15 秒限制会直接废掉这个能力 —— 所以刻意不放在 resolveVideos 里。
func checkWanEditReferenceVideoSeconds(videos []string) error {
	if len(videos) == 0 {
		return nil
	}
	client, err := service.GetHttpClientWithProxy("")
	if err != nil {
		return fmt.Errorf("new http client failed: %s", err.Error())
	}
	unmeasured, err := taskcommon.EnforceReferenceVideoMaxSeconds(context.Background(), videos, taskcommon.MaxReferenceVideoSeconds, client)
	if len(unmeasured) > 0 {
		common.SysLog(fmt.Sprintf("manwu 编辑链路参考视频时长无法探测，放行（无法判断是否超限）：%v", unmeasured))
	}
	return err
}

// doubaoDefaultDuration 与 Worker 侧 DOUBAO_DEFAULT_DURATION（5s 档）一致。
const doubaoDefaultDuration = 5

// resolveDoubaoDuration 解析豆包时长：seconds（首选，数字或数字字符串）→ duration
// → 缺省 5。口径分模型：2.5 任意正整数秒原样透传（客户传多少就多少，不吸附不改写）；
// 2.0 Fast 按 **4–30 秒区间**透传。缺省或 null 视为
// 未指定；字段存在但非法直接报错——与 resolveFixedDuration 同纪律，避免计费时长与
// 实际生成时长脱节（ArcReel 侧对非法值会静默回落 5）。
func resolveDoubaoDuration(req clientRequest, model string) (int, error) {
	seconds, found, err := parseFlexibleInt(req.Seconds)
	if err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	}
	if found {
		return checkDoubaoDuration("seconds", seconds, model)
	}

	duration, found, err := parseFlexibleInt(req.Duration)
	if err != nil {
		return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
	}
	if found {
		return checkDoubaoDuration("duration", duration, model)
	}

	return doubaoDefaultDuration, nil
}

// checkDoubaoDuration 豆包时长口径：
//   - 2.0 Fast = 4–30 秒区间任意整数秒原样透传；
//   - 2.5 Flash（含 2026-12-17 起完全取代 2.5 的 seedance-2-5）= 4–30 秒；
//   - 2.0 标准版 = 4–15 秒；
//   - 2.5 本体（doubao-seedance-2-5-260628）已退役，不再单独放行任意正整数秒。
func checkDoubaoDuration(field string, value int, model string) (int, error) {
	if model == ModelDoubao20 || model == ModelDoubao20Mini {
		// Seedance 2.0 **标准版 / Mini** 都只到 15 秒（标准版 2026-11-22 口径；
		// Mini 官网 4–15 秒）。
		// ⚠️ 与 Fast 的 4–30 是两档，合并常量会把 30 秒下发给标准版 / Mini。
		if value < doubao20MinDuration || value > doubao20MaxDuration {
			return 0, fmt.Errorf("%s must be between 4 and 15 for %s, got %d", field, model, value)
		}
		return value, nil
	}
	if model == ModelDoubao25Flash || model == ModelDoubao25 {
		// Seedance 2.5 Flash（及 2026-12-17 起全部改投 Flash 的 seedance-2-5）：4–30 秒
		// （用户 2026-11-23 口径放宽；2.5 本体已退役，不再有任意正整数秒口径）。
		if value < doubao25FlashMinDuration || value > doubao25FlashMaxDuration {
			return 0, fmt.Errorf("%s must be between 4 and 30 for %s, got %d", field, model, value)
		}
		return value, nil
	}
	if model == ModelDoubao20Fast {
		// 2.0 Fast 对外 4–15 秒任意整数（官网 tiers 5/10/15 只是快捷点）。
		return validateDoubao20FastDuration(field, value, model)
	}
	if value < 1 {
		return 0, fmt.Errorf("%s must be a positive integer number of seconds for %s, got %d", field, model, value)
	}
	return value, nil

}

// resolveFixedDuration 解析固定时长模型：未指定时使用固定值，显式传入其它值直接拒绝。
func resolveFixedDuration(req clientRequest, modelName string, expected int) (int, error) {
	seconds, secondsFound, err := parseFlexibleInt(req.Seconds)
	if err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	}
	duration, durationFound, err := parseFlexibleInt(req.Duration)
	if err != nil {
		return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
	}
	if secondsFound && seconds != expected {
		return 0, fmt.Errorf("%s duration is fixed at %d seconds, got %d", modelName, expected, seconds)
	}
	if durationFound && duration != expected {
		return 0, fmt.Errorf("%s duration is fixed at %d seconds, got %d", modelName, expected, duration)
	}
	return expected, nil
}

// resolveRatio 解析画面比例。
//
// 2026-11-10 审查：原来只读 size → ratio → aspect_ratio，**不读 metadata** ——
// 客户端用站内已验证的 metadata.ratio 传比例时被完全丢弃（用户要的 9:16 出成 16:9）。
// 现在改用全站统一入口 relaycommon.ResolveTaskRatio，口径与其余适配器一致：
//
//	metadata.ratio → metadata.aspect_ratio → 顶层 ratio → 顶层 aspect_ratio
//	→ size → 默认 16:9
//
// ⚠️ 与其他适配器的差异：manwu 的比例是**硬约束**，非法值必须报错而不是静默降级
// （上游会直接拒单，提前报错能给客户可读原因）。
func resolveRatio(req clientRequest) (string, error) {
	result := relaycommon.ResolveTaskRatio(relaycommon.TaskSubmitReq{
		Ratio:       req.Ratio,
		AspectRatio: req.AspectRatio,
		Size:        req.Size,
		Metadata:    req.Metadata,
	}, relaycommon.TaskRatioOptions{
		Candidates:    manwuRatioCandidates(),
		DefaultRatio:  defaultRatio,
		RejectInvalid: true,
		// manwu 的既定契约：size 在官网语义里就是比例，且优先于顶层 ratio。
		// 该渠道已上线并有测试保护（size="1:1" + ratio="9:16" → 1:1），
		// 不能为了跟其他适配器"看起来一致"而悄悄改行为。
		SizeFirst: true,
	})
	if result.Rejected != "" {
		return "", fmt.Errorf("ratio must be one of 16:9/9:16/1:1/4:3/3:4/21:9, got %q", result.Rejected)
	}
	return result.Ratio, nil
}

// manwuRatioCandidates 是本渠道支持的档位。
func manwuRatioCandidates() relaycommon.TaskRatioCandidates {
	candidates := make(relaycommon.TaskRatioCandidates, len(allowedRatios))
	for ratio := range allowedRatios {
		candidates[ratio] = true
	}
	return candidates
}

// resolveRawRatio 解析「官网有自动/不指定档位」的三条路线（豆包视频、豆包图片、
// Picsart）用的比例：没指定就返回空串，交给官网自己的「自动」档，
// **不补默认值** —— 补 16:9 等于把「用户没选」静默改写成一次参数变更。
//
// 2026-11-10 审查：原来这三处各写一遍 firstNonEmpty(size, ratio, aspect_ratio)，
// 同样漏掉 metadata —— 客户端用站内已验证的 metadata.ratio 传比例时被丢弃。
// 现在统一走 relaycommon.ResolveTaskRatio，档位表由调用方给（各路线档位不同）。
func resolveRawRatio(req clientRequest, candidates relaycommon.TaskRatioCandidates,
	normalize func(string) string) (string, error) {
	result := relaycommon.ResolveTaskRatio(relaycommon.TaskSubmitReq{
		Ratio:       req.Ratio,
		AspectRatio: req.AspectRatio,
		Size:        req.Size,
		Metadata:    req.Metadata,
	}, relaycommon.TaskRatioOptions{
		Candidates:      candidates,
		DefaultRatio:    "",
		RejectInvalid:   true,
		SizeFirst:       true,
		AllowEmptyRatio: true,
		Normalize:       normalize,
	})
	if result.Rejected != "" {
		return "", fmt.Errorf("got %q", result.Rejected)
	}
	return result.Ratio, nil
}

// doubaoRatioCandidates 是豆包视频路线的档位（含官网「自动」档 auto）。
func doubaoRatioCandidates() relaycommon.TaskRatioCandidates {
	return relaycommon.TaskRatioCandidates(allowedDoubaoRatios)
}

// seedreamImageRatioCandidates 是豆包系图片路线的档位（含中文「自动」）。
func seedreamImageRatioCandidates() relaycommon.TaskRatioCandidates {
	return relaycommon.TaskRatioCandidates(allowedSeedreamImageRatios)
}

// picsartRatioCandidates 是 Picsart 路线的档位（含 adaptive）。
func picsartRatioCandidates() relaycommon.TaskRatioCandidates {
	return relaycommon.TaskRatioCandidates(picsartAllowedRatios)
}

// referenceImageField 描述一个「参考图候选字段」：名字 + 取值函数。
type referenceImageField struct {
	Name string
	Raw  func(req clientRequest) json.RawMessage
}

// referenceImageFields 是参考图字段候选名，按优先级排列（第一个有值的字段胜出）。
//
// 2026-10-22 丢图事故：旧白名单只有 input_reference / images，第三方客户端用了
// 别的字段名 → 字段被**静默丢弃** → 建单载荷没有 inputs → 官网回
// 「参考资源 图 1（老年）当前不存在」，额度照烧。
//
// 为什么不「多字段合并」而是「第一个有值的胜出」：合并会把同一张图重复传两次
// （客户端同时传 images 和 image_urls 时），反而制造新的错位。
var referenceImageFields = []referenceImageField{
	{"input_reference", func(r clientRequest) json.RawMessage { return r.InputReference }},
	{"inputReference", func(r clientRequest) json.RawMessage { return r.InputReferenceCamelCase }},
	{"images", func(r clientRequest) json.RawMessage { return r.Images }},
	{"image", func(r clientRequest) json.RawMessage { return r.Image }},
	{"image_url", func(r clientRequest) json.RawMessage { return r.ImageURL }},
	{"imageUrl", func(r clientRequest) json.RawMessage { return r.ImageURLCamelCase }},
	{"image_urls", func(r clientRequest) json.RawMessage { return r.ImageURLs }},
	{"imageUrls", func(r clientRequest) json.RawMessage { return r.ImageURLsCamelCase }},
	{"reference_image", func(r clientRequest) json.RawMessage { return r.ReferenceImage }},
	{"referenceImage", func(r clientRequest) json.RawMessage { return r.ReferenceImageCamelCase }},
	{"reference_images", func(r clientRequest) json.RawMessage { return r.ReferenceImages }},
	{"referenceImages", func(r clientRequest) json.RawMessage { return r.ReferenceImagesCamelCase }},
	{"input_images", func(r clientRequest) json.RawMessage { return r.InputImages }},
	{"inputImages", func(r clientRequest) json.RawMessage { return r.InputImagesCamelCase }},
}

// ── 参考图拒绝原因（机器可读，2026-10-23）──
//
// 过去「参考图相关的失败」全叫 `invalid_input_reference`：张数超上限、非 http URL、
// 字段形态解析失败、提示词引用数不足 —— 四件完全不同的事共用一个错误码，
// 排查时只能去翻 message 文本猜「是图太多」还是「是图丢了」。
//
// 现在 message 追加稳定的 reason 标识（**错误码本身不变**：客户端可能按 code
// 分支处理，改码是破坏性变更；原文案前缀也不动，客户端按前缀匹配仍能命中）。
const (
	referenceReasonTooMany     = "reference_images_too_many"
	referenceReasonNotHTTPURL  = "reference_image_not_http_url"
	referenceReasonParseFailed = "reference_image_parse_failed"
	referenceReasonCoverage    = "prompt_reference_coverage_mismatch"
)

// referenceRejectionError 是「参考图被拒」的带原因错误。
type referenceRejectionError struct {
	Reason string
	Err    error
}

func (e *referenceRejectionError) Error() string { return e.Err.Error() }
func (e *referenceRejectionError) Unwrap() error { return e.Err }

// newReferenceRejection 给错误打上机器可读的拒绝原因。
func newReferenceRejection(reason string, err error) error {
	return &referenceRejectionError{Reason: reason, Err: err}
}

// referenceRejectionReason 从错误里取拒绝原因；不是参考图拒绝时返回空串。
func referenceRejectionReason(err error) string {
	var rejection *referenceRejectionError
	if errors.As(err, &rejection) {
		return rejection.Reason
	}
	return ""
}

// rejectReferenceRequest 是参考图相关拒绝的**统一出口**：
//   - 打一行结构化日志（reason + model + 原文案）→ 排查时不用翻 message 文本；
//   - message 末尾追加稳定的 reason 标识，客户端也能机器可读地分辨
//     「是图太多」还是「是图丢了」。
//
// ⚠️ 错误码保持 `invalid_input_reference` 不变（客户端可能按 code 分支处理）；
// 原文案前缀也不动（客户端按前缀匹配仍能命中）。
func rejectReferenceRequest(c *gin.Context, model string, err error) *dto.TaskError {
	reason := referenceRejectionReason(err)
	if reason == "" {
		return service.TaskErrorWrapperLocal(err, "invalid_input_reference", http.StatusBadRequest)
	}
	logger.LogWarn(c, fmt.Sprintf("manwu 参考图拒绝：reason=%s model=%s detail=%s",
		reason, model, err.Error()))
	return service.TaskErrorWrapperLocal(
		fmt.Errorf("%w（reason=%s）", err, reason),
		"invalid_input_reference", http.StatusBadRequest,
	)
}

// elevenlabsReferenceImageLimit 返回 ElevenLabs 档**按模型**的参考图上限。
//
// 已注册的三档里（其余 2.0 / 2.0 Fast 未在本渠道售卖）：
//   - `el-seedance-2.0mini` → 9 张（Worker caps：2.0 系统一 9）；
//   - 2.5 / 2.5 Flash（上游真名）与 Gemini Omni → 30 张。
//
// 为什么不能沿用全局 maxReferenceImages=10：2.5 档的 11~30 张是合法请求
// （2026-11-26 事故：12 张被误拒）；而 mini 放开到 30 又会让官网在预扣后拒单。
func elevenlabsReferenceImageLimit(model string) int {
	if strings.TrimSpace(model) == ModelElevenlabs20Mini {
		return elevenlabsMaxReferenceImages20Mini
	}
	return elevenlabsMaxReferenceImages25
}

// resolveReferenceImages 解析参考图：按 referenceImageFields 的优先级取第一个有值的字段。
// 每张必须是 http(s) URL（ArcReel 不接受 multipart/data URI）。
//
// 解析失败**必须报错**：旧实现两种形态都解析不了就静默返回 nil，等于把客户端
// 传来的图悄悄丢掉（2026-10-22 丢图事故的放大器之一）。
//
// 返回值里的 source 是命中的字段名，用于日志与规范化请求（可观测性）。
func resolveReferenceImages(req clientRequest) ([]string, string, error) {
	return resolveReferenceImagesWithLimit(req, maxReferenceImages)
}

// resolveReferenceImagesWithLimit 是 resolveReferenceImages 的**可配上限**版本。
//
// 为什么需要它（2026-11-14）：CapCut 的参考图上限是 **30 张**（用户口径），
// 而公共上限 maxReferenceImages 只有 10 张 —— 不区分的话，11 张以上的 CapCut
// 请求会在**公共段**就被拒，根本走不到 CapCut 自己的分支做口径判断，
// 报错文案还会指向错误的理由（"at most 10 reference images"）。
//
// ⚠️ 上限**按 kind 分档**，不是按模型名 —— 同一 kind 的五个档位口径必须一致，
// 改口径时三仓（new-api / ArcReel / Worker）同批改。
func resolveReferenceImagesWithLimit(req clientRequest, limit int) ([]string, string, error) {
	for _, field := range referenceImageFields {
		raw := field.Raw(req)
		if !hasValue(raw) {
			continue
		}
		images, err := parseStringList(raw)
		if err != nil {
			return nil, field.Name, newReferenceRejection(referenceReasonParseFailed,
				fmt.Errorf("%s: %w", field.Name, err))
		}
		if len(images) == 0 {
			continue
		}
		if len(images) > limit {
			return nil, field.Name, newReferenceRejection(referenceReasonTooMany,
				fmt.Errorf("manwu accepts at most %d reference images, got %d", limit, len(images)))
		}
		for _, image := range images {
			if err := assertHTTPURL(image, "reference image"); err != nil {
				return nil, field.Name, newReferenceRejection(referenceReasonNotHTTPURL, err)
			}
		}
		return images, field.Name, nil
	}
	return nil, "", nil
}

// hasAnyReferenceImage 判断请求里是否带了任何形态的**参考图**字段（只看「有没有带」），
// 用于反解链路拒绝「图片 + 视频」混传。
//
// 注意 input_reference 不算图片：反解链路里 input_reference 装的是**参考视频**
// （resolveVideos 复用同一字段），把它算成图片会把所有反解请求都毙掉。
// camelCase 的 inputReference 同理（那是同一个字段的另一种写法）。
func hasAnyReferenceImage(req clientRequest) bool {
	for _, field := range referenceImageFields {
		if field.Name == "input_reference" || field.Name == "inputReference" {
			continue
		}
		if hasValue(field.Raw(req)) {
			return true
		}
	}
	return false
}

// ── 提示词里的参考图引用（2026-10-22 丢图事故）──
//
// 事故 prompt（真实单 gen-bb57f7f1cd19c75326cf5b78）：
// 「【人物锁定】严格使用参考图，男受访者 = 参考图1中的人物。@图2/@图1/@图3」
// —— 引用了三张图，但派单素材是空的。
//
// ⚠️ **三层各有一道同口径的闸**：网关入口（本文件）→ ArcReel 建单
// （server/routers/remote_generation.py 的 _assert_prompt_reference_coverage）
// → Worker 提交前（ranjing-ai electron/remote/remoteReferenceGuard.ts 的
// checkRemoteReferenceCoverage）。**三个仓库都是我们自己的**（同一产品的三个项目，
// 详见各仓 AGENTS.md 的「三项目关系链路」），改任一端的判据必须同步另两端 ——
// 口径不同就会出现「一层拦、一层放行」，闸门形同虚设。
//
// 判据：
// - 位置式引用只认中文形式 `@图片N` / `@图N`（豆包官网与漫屋工作流的写法）；
// - 期望张数 = **最大编号**（`@图片3` → 3 张），位置绑定语义；
// - `@imageNN` 是别的系统的**素材名 token**，不能当位置序号判（撞号会把合法任务拦死），
//   只用于「提示词引用了图、实际一张都没带」的零图兜底。

var (
	// promptPositionRefRe 匹配位置式引用：@图片N / @图N。
	promptPositionRefRe = regexp.MustCompile(`@(图片|图)(\d+)`)
	// promptImageTokenRe 匹配全部图片引用 token（含英文素材名式 @imageNN）。
	promptImageTokenRe = regexp.MustCompile(`(?i)@(图片|图|image)(\d+)`)
	// promptRefIndexRe 从标签里取编号。
	promptRefIndexRe = regexp.MustCompile(`\d+`)
)

// findPromptRefs 找出提示词里的引用标签，并按「@ 前不能是字母/下划线」的边界规则过滤：
// mail@图片1 不是引用；而 @图1@图2 这种紧挨着的两个标签都要认出来。
func findPromptRefs(prompt string, re *regexp.Regexp) []string {
	if prompt == "" {
		return nil
	}
	matches := re.FindAllStringSubmatchIndex(prompt, -1)
	tags := make([]string, 0, len(matches))
	seen := make(map[string]bool, len(matches))
	for _, match := range matches {
		start := match[0]
		if start > 0 {
			previous, size := utf8.DecodeLastRuneInString(prompt[:start])
			if size > 0 && (previous == '_' || isASCIILetter(previous)) {
				continue
			}
		}
		tag := prompt[match[0]:match[1]]
		if seen[tag] {
			continue
		}
		seen[tag] = true
		tags = append(tags, tag)
	}
	return tags
}

func isASCIILetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// promptReferenceExpectation 返回提示词暗示的参考图张数（= 位置引用的最大编号）
// 与命中的标签。没有位置式引用时返回 0。
func promptReferenceExpectation(prompt string) (int, []string) {
	tags := findPromptRefs(prompt, promptPositionRefRe)
	expected := 0
	for _, tag := range tags {
		index, err := strconv.Atoi(promptRefIndexRe.FindString(tag))
		if err == nil && index > expected {
			expected = index
		}
	}
	return expected, tags
}

// assertPromptReferenceCoverage 校验「提示词引用的参考图数」与「实际带上的张数」。
//
// 两条规则：
//   - 位置绑定：引用里的最大编号是需要的张数，实际张数不足 → 拒（@图片3 指向第 3 张，
//     只有 1 张图时第 3 张根本不存在）；
//   - 零图兜底：提示词里出现任何图片引用 token，而实际一张图都没带 → 拒。
//
// 实际张数**多于**引用数不拦（多带图不算错位）。
func assertPromptReferenceCoverage(prompt string, images []string) error {
	actual := len(images)
	expected, tags := promptReferenceExpectation(prompt)
	if expected > 0 {
		if actual < expected {
			return fmt.Errorf("prompt references %d reference image(s) (%s) but only %d were provided",
				expected, strings.Join(tags, ", "), actual)
		}
		return nil
	}
	if actual == 0 {
		if tokens := findPromptRefs(prompt, promptImageTokenRe); len(tokens) > 0 {
			return fmt.Errorf("prompt references reference image(s) (%s) but no reference image was provided",
				strings.Join(tokens, ", "))
		}
	}
	return nil
}

// resolveVideos 解析反解的视频地址：input_reference（首选）→ videos → video。
// 上限恰好 1 个（ArcReel 硬约束）。
func resolveVideos(req clientRequest) ([]string, error) {
	fields := []referenceImageField{
		{"input_reference", func(r clientRequest) json.RawMessage { return r.InputReference }},
		{"inputReference", func(r clientRequest) json.RawMessage { return r.InputReferenceCamelCase }},
		{"videos", func(r clientRequest) json.RawMessage { return r.Videos }},
		{"video", func(r clientRequest) json.RawMessage { return r.Video }},
	}
	for _, field := range fields {
		raw := field.Raw(req)
		if !hasValue(raw) {
			continue
		}
		videos, err := parseStringList(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", field.Name, err)
		}
		if len(videos) == 0 {
			continue
		}
		if len(videos) > maxReferenceVideos {
			return nil, fmt.Errorf("video reverse accepts exactly %d reference video, got %d", maxReferenceVideos, len(videos))
		}
		for _, video := range videos {
			if err := assertHTTPURL(video, "reference video"); err != nil {
				return nil, err
			}
		}
		return videos, nil
	}
	return nil, fmt.Errorf("video reference is required: pass a public http(s) video URL via input_reference")
}

// resolveImageCount 解析出图张数：n（首选）→ count → 缺省 1。
//
// maxCount 由调用方给：kindImage 走 maxImageCount（10），
// kindSeedreamImage 走 maxSeedreamImageCount（4，贴合官网固定出 4 张）。
func resolveImageCount(req clientRequest, maxCount int) (int, error) {
	count, found, err := parseFlexibleInt(req.N)
	if err != nil {
		return 0, fmt.Errorf("n %s: %w", string(req.N), err)
	}
	if !found {
		if count, found, err = parseFlexibleInt(req.Count); err != nil {
			return 0, fmt.Errorf("count %s: %w", string(req.Count), err)
		}
	}
	if !found {
		return defaultImageCount, nil
	}
	if count < 1 || count > maxCount {
		return 0, fmt.Errorf("n must be between 1 and %d, got %d", maxCount, count)
	}
	return count, nil
}

func assertHTTPURL(raw, label string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		// ⚠️ 必须脱敏：raw 可能是 base64 data URL，原样回显等于把整张图片的
		// 字节流写进 400 响应体与网关日志（实测确认过）。
		return fmt.Errorf("%s must be an http(s) URL, got %s", label, taskcommon.RedactMaterialURL(raw))
	}
	return nil
}

// parseFlexibleInt 兼容数字与数字字符串两种 JSON 形态。
// found=false 表示字段缺省或 null（视为未指定）；
// 字段存在但格式非法（非数字、浮点、非数字字符串）时返回错误。
func parseFlexibleInt(raw json.RawMessage) (value int, found bool, err error) {
	if !hasValue(raw) {
		return 0, false, nil
	}
	var num *int
	if uerr := common.Unmarshal(raw, &num); uerr == nil {
		if num != nil {
			return *num, true, nil
		}
		return 0, false, nil
	}
	var text string
	if uerr := common.Unmarshal(raw, &text); uerr == nil {
		if v, aerr := strconv.Atoi(strings.TrimSpace(text)); aerr == nil {
			return v, true, nil
		}
	}
	return 0, false, fmt.Errorf("is not a valid integer")
}

// parseStringList 兼容字符串与字符串数组两种 JSON 形态
// （与 relaycommon 对 input_reference/images 的宽容解析一致）。
//
// 2026-10-22 丢图事故：旧实现两种形态都解析不了就**静默返回 nil**，
// 于是 ["https://a.png", 123] 这种混合数组会把整组图丢掉 —— 建单变成「无图」，
// 任务照发、额度照烧。现在解析失败一律报错（fail-loud），由调用方转成 400。
//
// 数组逐元素解析：单个元素坏掉时整组报错，而不是丢掉坏元素后用剩下的部分
// 继续（那样同样会造成「张数不对」的错位）。
func parseStringList(raw json.RawMessage) ([]string, error) {
	if !hasValue(raw) {
		return nil, nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var elements []json.RawMessage
		if err := common.Unmarshal(raw, &elements); err != nil {
			return nil, fmt.Errorf("must be a string or an array of strings")
		}
		values := make([]string, 0, len(elements))
		for index, element := range elements {
			value, err := parseStringElement(element)
			if err != nil {
				return nil, fmt.Errorf("element %d: %w", index, err)
			}
			if value != "" {
				values = append(values, value)
			}
		}
		return values, nil
	}
	var value string
	if err := common.Unmarshal(raw, &value); err == nil {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, nil
		}
		return []string{value}, nil
	}
	// 对象形态 {"url": "https://..."}：部分客户端用这种带一层包装的写法。
	var object struct {
		URL string `json:"url"`
	}
	if err := common.Unmarshal(raw, &object); err == nil {
		if url := strings.TrimSpace(object.URL); url != "" {
			return []string{url}, nil
		}
	}
	return nil, fmt.Errorf("must be a string or an array of strings")
}

// parseStringElement 解析数组里的单个元素：字符串，或带 url 字段的对象。
func parseStringElement(element json.RawMessage) (string, error) {
	var value string
	if err := common.Unmarshal(element, &value); err == nil {
		return strings.TrimSpace(value), nil
	}
	var object struct {
		URL string `json:"url"`
	}
	if err := common.Unmarshal(element, &object); err == nil {
		if url := strings.TrimSpace(object.URL); url != "" {
			return url, nil
		}
	}
	return "", fmt.Errorf("must be a string URL")
}

// hasValue 判断 JSON 字段是否「真的带了值」：缺省 / null / 空串 / 空数组都算未指定。
//
// 注意**不**把数字 0 当作未指定：`seconds: 0` / `n: 0` 是用户明确传了非法值，应该
// 走到白名单校验并 400，而不是静默回落到缺省值（计费时长/张数会与用户意图脱节）。
func hasValue(raw json.RawMessage) bool {
	switch strings.TrimSpace(string(raw)) {
	case "", "null", `""`, "[]":
		return false
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// ownedAssetPathPrefix 是 ArcReel 自有托管产物的稳定路径契约：Worker 上传到
// ArcReel 本站托管目录的产物（Gemini 图片 blob、Veo 的 data: mp4 转存）都挂在
// 这个前缀下。它不是公网地址，**必须带渠道密钥（service token）才能下载**。
//
// ⚠️ 不能只认相对路径：实测(2026-10-08, langdu 生产) ArcReel/Worker 某些路径
// 会上报**绝对** URL（同域拼接后的 https://arcreel.../api/v1/remote-generation/...）。
// 只判 http 前缀会把这种"伪公网直链"直接交付/透传给客户端，结果 401 ——
// 拿到链接的人没有渠道密钥，链接就是个打不开的摆设。
func IsOwnedAssetPath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if parsed, err := url.Parse(trimmed); err == nil && parsed.Path != "" {
		trimmed = parsed.Path // 绝对地址取路径部分, 相对路径原样
	}
	return strings.Contains(trimmed, "/api/v1/remote-generation/jobs/")
}

// directResultURL 只把「公网绝对地址」当作可直交付的结果。
//
// ArcReel 对 Worker 上传到本站托管目录的产物（Gemini 图片 blob、Veo 的 data: mp4）
// 存的是**相对路径** `/api/v1/remote-generation/jobs/{id}/outputs/{file}`——它不是
// 公网地址且需要渠道 token。透传给客户端等于交付一个打不开的链接，因此这里返回空串，
// 让 new-api 落成 `/v1/videos/{task_id}/content` 代理（task_polling.go 的既有分支），
// 由 VideoProxy 带渠道密钥回源。dola/tiktok 这类公网 CDN 地址照旧直传。
//
// ⚠️ 自有托管路径即使被拼成了**绝对** URL 也不能直传（见 IsOwnedAssetPath），
// 2026-10-08 实测：langdu 生产一条 gemini-web-video 任务拿到
// metadata.url=https://arcreel.../api/v1/remote-generation/...mp4，客户端直连 401、
// content 代理也按"公网直链"透传 401 → 整条链路表现为 502，成片拿不到。
func directResultURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(strings.ToLower(trimmed), "http://") &&
		!strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		return ""
	}
	if IsOwnedAssetPath(trimmed) {
		return ""
	}
	return trimmed
}

// inferMediaType 按结果地址后缀推断交付物类型，供客户端区分图片 / 视频 / 文本。
func inferMediaType(rawURL string) string {
	switch strings.ToLower(path.Ext(strings.SplitN(rawURL, "?", 2)[0])) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return "image"
	case ".mp4", ".mov", ".webm", ".m4v":
		return "video"
	default:
		return "video"
	}
}

// ── ElevenLabs（elevenlabs.io 图像和视频创作台，2026-11-21 上架）───────────────
//
// 只卖一档：Seedance 2.5 Flash（`el-seedance-2.5`）。
// 商品口径与 ArcReel 侧 `ELEVENLABS_*` 常量、Worker 侧
// `src/platforms/elevenlabs/params.ts` 三处同口径。
const (
	// elevenlabsMinDuration / elevenlabsMaxDuration：官网滑杆 4–30 秒整数。
	// 3 秒真机 /price 返回 422 value_error（不是“能跑但慢”，是根本不接受）。
	elevenlabsMinDuration = 4
	elevenlabsMaxDuration = 30
	// elevenlabsMiniMaxDuration：2.0 mini 的面板滑杆上界（4–15s）。
	elevenlabsMiniMaxDuration = 15
	// elevenlabsGeminiMinDuration / MaxDuration：Gemini 实测 3–15s（20s/30s 422）。
	elevenlabsGeminiMinDuration = 3
	elevenlabsGeminiMaxDuration = 15
	// elevenlabsDefaultDuration：官网出厂 5s（缺省与 ArcReel 默认值一致）。
	elevenlabsDefaultDuration = 5
	// elevenlabs720PResolutionRatio：480p 是基准价，720p 是 2 倍
	// （用户 2026-11-21 定价：0.25 元/秒 → 0.50 元/秒）。
	elevenlabs720PResolutionRatio = 2.0
)

// normalizeElevenlabsResolution 归一分辨率（只收 480p/720p）。
//
// 官网面板还有 1080p / 4K，但**未定价** → 显式拒绝，不静默降级。
func normalizeElevenlabsResolution(raw string) (string, error) {
	return normalizeElevenlabsModelResolution(raw, ModelElevenlabs25)
}

// normalizeElevenlabsModelResolution 按**档位**归一分辨率。
//
// Gemini 只有 360p / 720p（官网没有 480p）；Seedance 两档是 480p / 720p。
// 缺省取该档的首个合法值，非法值显式报错（不静默降级）。
func normalizeElevenlabsModelResolution(raw, model string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	allowed := elevenlabsModelResolutions(model)
	if value == "" {
		return allowed[0], nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return value, nil
		}
	}
	return "", fmt.Errorf(
		"elevenlabs %s supports only %s resolution, got %q",
		model, strings.Join(allowed, "/"), raw)
}

// elevenlabsModelResolutions 返回该档位允许的分辨率（顺序即缺省优先）。
func elevenlabsModelResolutions(model string) []string {
	if strings.TrimSpace(model) == ModelElevenlabsGemini {
		return []string{"360p", "720p"}
	}
	return []string{"480p", "720p"}
}

// elevenlabsResolutionRatio 返回分辨率倍率（480p = 1，720p = 2）。
func elevenlabsResolutionRatio(raw string) float64 {
	if strings.EqualFold(strings.TrimSpace(raw), "720p") {
		return elevenlabs720PResolutionRatio
	}
	return 1
}

// elevenlabsModelMaxDuration 返回该档位的时长上界（mini 15s、2.5 Flash 30s）。
// supportsElevenlabsAvRefs 该档是否接受参考视频/参考音频。
//
// Gemini Omni Flash 1.2 只收参考图（真机 /price：reference_videos /
// reference_audios / generate_audio 全部 422 extra_forbidden）；Seedance 两档都收。
func supportsElevenlabsAvRefs(model string) bool {
	return strings.TrimSpace(model) != ModelElevenlabsGemini
}

// ElevenLabs 参考视频的**像素数**硬门槛（真机 2026-11-23 实测上游报错原文）：
//
//	Pixel count must be between 407696 and 8847360. Please adjust your input and try again.
//
// 网关不校验这两个值（要靠下载+解密视频才能算，放请求路径上不划算），
// 保留为常量是为了让注释、测试与上游口径三者对得上；将来若加「探测型校验」也直接引用。
const (
	elevenlabsRefVideoMinPixels = 407696  // ≈640×640（638×638=407,044 仍不够）
	elevenlabsRefVideoMaxPixels = 8847360 // ≈4096×2160
)

func elevenlabsModelMaxDuration(model string) int {
	switch strings.TrimSpace(model) {
	case ModelElevenlabs20Mini:
		return elevenlabsMiniMaxDuration
	case ModelElevenlabsGemini:
		return elevenlabsGeminiMaxDuration
	default:
		return elevenlabsMaxDuration
	}
}

// elevenlabsModelMinDuration 返回该档位的最小时长（Gemini 3s，其余 4s）。
func elevenlabsModelMinDuration(model string) int {
	if strings.TrimSpace(model) == ModelElevenlabsGemini {
		return elevenlabsGeminiMinDuration
	}
	return elevenlabsMinDuration
}

// resolveElevenlabsDuration 解析时长：4 秒起、上界按模型，区间外显式 400（不吸附）。
//
// 与豆包/万相的「区间外回落默认值」不同：这里 400，因为按秒计费下
// 「静默改成 5 秒」会让用户按他以为的时长付费却收到短片。
func resolveElevenlabsDuration(req clientRequest) (int, error) {
	upper := elevenlabsModelMaxDuration(req.Model)
	lower := elevenlabsModelMinDuration(req.Model)
	if seconds, found, err := parseFlexibleInt(req.Seconds); err != nil {
		return 0, fmt.Errorf("seconds %s: %w", string(req.Seconds), err)
	} else if found {
		return validateElevenlabsDuration(seconds, lower, upper)
	}
	if duration, found, err := parseFlexibleInt(req.Duration); err != nil {
		return 0, fmt.Errorf("duration %s: %w", string(req.Duration), err)
	} else if found {
		return validateElevenlabsDuration(duration, lower, upper)
	}
	return elevenlabsDefaultDuration, nil
}

// validateElevenlabsDuration 校验 4–30 秒区间（区间外 400，不吸附）。
func validateElevenlabsDuration(seconds, lower, upper int) (int, error) {
	if seconds < lower || seconds > upper {
		return 0, fmt.Errorf(
			"elevenlabs duration must be %d-%d seconds, got %d", lower, upper, seconds)
	}
	return seconds, nil
}
