package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"

	"github.com/gin-gonic/gin"
)

func SetVideoRouter(router *gin.Engine) {
	// Video proxy: accepts either session auth (dashboard) or token auth (API clients)
	videoProxyRouter := router.Group("/v1")
	videoProxyRouter.Use(middleware.RouteTag("relay"))
	videoProxyRouter.Use(middleware.TokenOrUserAuth())
	{
		videoProxyRouter.GET("/videos/:task_id/content", controller.VideoProxy)
	}

	// 内部票据接口：只发给自家下游（ArcReel），字节由下游直连上游 CDN。
	// 单用途密钥（env ARTIFACT_TICKET_TOKEN），未配置即 404，不占用用户额度。
	artifactTicketRouter := router.Group("/api/internal")
	artifactTicketRouter.Use(middleware.RouteTag("internal"))
	artifactTicketRouter.Use(middleware.ArtifactTicketAuth())
	{
		artifactTicketRouter.GET("/videos/:task_id/artifact", controller.GetArtifactTicket)
	}

	videoV1Router := router.Group("/v1")
	videoV1Router.Use(middleware.RouteTag("relay"))
	// ⚠️ 顺序是「豆包优先 → 压缩兜底 → 特惠分流」的实现：
	//   · Seedance25TeHuiRoute 先按故障转移 / 首尾帧 / 时长 / 比例改派
	//     （原「9:16 直接改派到心笔 480P 内链」与「超长提示词改派豆包」均已删除）；
	//   · Wan3PromptCompress 处理「没被改派到豆包」且仍超过 5000 字符的请求。
	// 两者都必须早于 Distribute()：渠道是读 body 的 model 字段选定的。
	// 任何一步不确定都「放弃/放行」，不会挡客户的请求。
	//
	// 2026-11-11：活动版常驻链路已从心笔切回有赞原生 720P，
	// 「活动版参考视频改派有赞」规则随之删除 —— 源链路就是目标链路，
	// 再改写成特惠只会多绕一次素材搬运，没有任何收益。
	//
	// 2026-11-14：wan3.0-720p-特惠 已停止单独供货，客户带这个旧名字进来的
	// 请求由 Wan3TehuiAliasRoute 无条件等价成 seedance2.5-特惠（不看参数、
	// 不受 seedanceroute 开关影响），随后照常走 seedance2.5-特惠 的全部规则。
	// 必须排在 Seedance25TeHuiRoute **之前**：一是别名先改名、规则再分流；
	// 二是规则二/三内部改派到 wan3.0-720p-特惠 时本中间件已执行完，
	// 不会把内部改派（首尾帧仍需 wan3 直连）再打回特惠链路。
	//
	// 2026-11-16：Wan3TehuiXinbiRoute 中间件下线（心笔不稳定，用户要求特惠
	// 全部走 Wan3 官网链路 480P 生成 + 超分交付 720P）。2026-11-14 别名上线后
	// 它本就只剩死分支；条件路由配置里的 内链 目标同步改回官网特惠、ch25
	// 心笔渠道停用。middleware/wan3_tehui_xinbi_route.go 保留为历史参考，
	// 不再挂载。
	videoV1Router.Use(
		middleware.TokenAuth(),
		// 已下线模型必须在**最前面**拦：下面每一个条件路由都会改写 body 的
		// model（活动版 → 特惠链路），改写之后「已下线」的提示就永远发不出去。
		// 放在 TokenAuth 之后而不是之前：未鉴权的调用方不该借此探测模型清单。
		middleware.RejectRetiredModel(),
		// 必须在所有条件路由之前：它们会改写 body 的 model/seconds，
		// 之后捕获到的就不是客户原始请求参数了（日志详情要按原始请求展示）。
		middleware.CaptureTaskRequestParams(),
		middleware.Wan3TehuiAliasRoute(),
		middleware.Seedance25TeHuiRoute(),
		middleware.Wan3PromptCompress(),
		// 带参考视频的万相请求 → hk-wan3（2026-11-20）。
		//
		// 为什么排在最前（在任何万相改派之前）：它判的是客户**原始请求**的
		// 特征（带不带 reference_video），先定出口；要是等「官网→客美 tj」
		// 先改了名，源头模型已经变成 tj，计费原点也叫别人写过了。
		// 促销族规则只认 seedance2.5-*，与它无交集。
		middleware.Wan3RefVideoHkRoute(),
		// happywan / happywan-prime → happywan-m1 / happywan-prime-m1 的最高优先级主力路由
		// （2026-12-28）。排在 HappyWanOrbiRoute 之前，改派成功后写入 RouteOriginModel，
		// 后面的成本分流自动跳过；对客模型/价/账不变。
		middleware.HappyWanM1Route(),
		// happywan / happywan-prime → happywan-orbi / z-happywan-prime 的成本分流
		// （2026-12-18）。改写只带 RouteOriginModel，对客模型/价/账不变；
		// 准入判据全部复用 youzanwan3 的导出封装，不在中间件里另写一套。
		// 与上面各条规则的源模型无交集（促销族只认 seedance2.5-*、万相族只认 wan3*）。
		middleware.HappyWanOrbiRoute(),
		// 万相官网 → 客美 tj 的手动换货开关（2026-11-19）。
		//
		// 为什么排在最后（紧贴 Distribute）：它是「最终出口选择」而不是一条
		// 促销族优化规则 —— 上游若将来给 wan3.0-video-官网 也加了改派规则，
		// 该开关仍应是最后一个说话的人（运营手动换货的意图优先于自动调度）。
		// 与上面三个中间件的模型名没有交集：源模型是 wan3.0-video-官网，
		// 促销族只认 seedance2.5-*，别名中间件只认 wan3.0-720p-特惠。
		middleware.Wan3GuanwangTjRoute(),
		// 万相官网 → wan3-新大陆 的手动换货开关（2026-11-27）。
		//
		// 与客美开关互斥：两个都表达「官网商品由谁跑」，写入任一为 true 时
		// 另一个自动置 false；中间件里也做了互斥兜底。
		middleware.Wan3GuanwangXindaluRoute(),
		// hk-wan3 → 客美 tj 的手动换货开关（2026-11-22，默认关闭）。
		//
		// 与上一条同属「最终出口选择」：源模型 hk-wan3 与官网/促销族的
		// 源模型没有交集，带参考视频的请求由下一条规则（tj → hk-wan3）主导，
		// 本开关只接「不带参考视频」的请求。
		middleware.HkWan3TjRoute(),
		// seedance-2-5 的手动改派开关（2026-12-04，两个开关默认都关）。
		//
		//	T3/T5-seedance-2.5（渠道 33 MegaAI）   → seedance-2-5
		//	seedance-2.5-kivo（渠道 17 有赞 Wan3） → seedance-2-5
		//
		// 两个开关只共用目标模型、互不影响：源模型落在哪个开关的清单里就看那个开关。
		// 与上面所有规则**源模型无交集**：促销族只认 seedance2.5-*，万相族只认 wan3*。
		// 排在这里的理由同「最终出口选择」：它是运营手动换货，必须最后说话；
		// 但同样必须早于 Distribute（渠道按 body.model 选）。
		// 目标 seedance-2-5 恰是规则一的目标模型，所以前置规则改派过的请求
		// 会被 RouteOriginModel 挡住，不会被二次改写。
		middleware.Seedance25ManualRoute(),
		// Seedance 2.0 两档（seedance-2.0fast / seedance-2-0）的「豆包优先 / 关掉直走 m1」开关（2026-12-22）。
		//
		// 必须排在这里（所有规则之后、Distribute 之前）：
		//   · 前面的规则会 改派进 seedance-2.0fast（促销族短时长 → 豆包 Fast），
		//     排最后才看得到「最终执行的是不是这个商品」，关豆包时那些单才会一起改走 m1；
		//   · Distribute 按 body.model 选渠道，必须早于它。
		middleware.Seedance20DoubaoRoute(),
		// seedance-2.6-flash 主力切有赞 z-seedance-2.6（2026-12-28）：
		// 720P/1080P 优先走有赞 ch17（上游 o-seedance-2.6-flash），480P/未指定
		// 留 MegaAI m1；计费原点仍是 seedance-2.6-flash，不做二次兜底。
		// 必须排在 Distribute 之前（渠道按 body.model 选），且排在所有条件路由之后。
		middleware.Seedance26FlashYouzanRoute(),
		middleware.Distribute(),
	)
	{
		videoV1Router.POST("/video/generations", controller.RelayTask)
		videoV1Router.GET("/video/generations/:task_id", controller.RelayTaskFetch)
		videoV1Router.POST("/videos/:video_id/remix", controller.RelayTask)
	}
	// openai compatible API video routes
	// docs: https://platform.openai.com/docs/api-reference/videos/create
	{
		videoV1Router.POST("/videos", controller.RelayTask)
		videoV1Router.GET("/videos/:task_id", controller.RelayTaskFetch)
	}

	// 本地参考图上交换公网 URL（manwu 渠道闭环，2026-10-11）：multipart 薄转发到
	// ArcReel 暂存图床。只挂 TokenAuth 不挂 Distribute——没有模型路由语义，
	// 渠道（baseURL+密钥）在 controller 内按 manwu 类型解析。
	//
	// 2026-11-14 新增 /v1/files：签发 COS 直传预签名，客户端把素材**直接**
	// PUT 到对象存储，字节不经过本机（/v1/uploads 的字节要走 3Mbps 出口）。
	// 两者共存：/v1/uploads 适合小图且想一步到位；/v1/files 适合大素材或
	// 素材源在境外（代下载受 ArcReel 侧 60s 硬预算约束，超过 4MB 必定 400）。
	filesV1Router := router.Group("/v1")
	filesV1Router.Use(middleware.RouteTag("relay"))
	filesV1Router.Use(middleware.TokenAuth())
	{
		filesV1Router.POST("/uploads", controller.UploadStagingFile)
		filesV1Router.POST("/files", controller.PresignCosUploadFile)
	}

	klingV1Router := router.Group("/kling/v1")
	klingV1Router.Use(middleware.RouteTag("relay"))
	klingV1Router.Use(middleware.KlingRequestConvert(), middleware.TokenAuth(), middleware.Distribute())
	{
		klingV1Router.POST("/videos/text2video", controller.RelayTask)
		klingV1Router.POST("/videos/image2video", controller.RelayTask)
		klingV1Router.GET("/videos/text2video/:task_id", controller.RelayTaskFetch)
		klingV1Router.GET("/videos/image2video/:task_id", controller.RelayTaskFetch)
	}

	// Jimeng official API routes - direct mapping to official API format
	jimengOfficialGroup := router.Group("jimeng")
	jimengOfficialGroup.Use(middleware.RouteTag("relay"))
	jimengOfficialGroup.Use(middleware.JimengRequestConvert(), middleware.TokenAuth(), middleware.Distribute())
	{
		// Maps to: /?Action=CVSync2AsyncSubmitTask&Version=2022-08-31 and /?Action=CVSync2AsyncGetResult&Version=2022-08-31
		jimengOfficialGroup.POST("/", controller.RelayTask)
	}
}
