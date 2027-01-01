package model

import (
	"encoding/json"
	"fmt"
	"strings"

	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
)

type Pricing struct {
	ModelName   string `json:"model_name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Tags        string `json:"tags,omitempty"`
	VendorID    int    `json:"vendor_id,omitempty"`
	// SortWeight 是模型广场排序权重（数值越大越靠前，0 = 不置顶）。
	// 由 models 表携带，前端按它排序；不再在前端维护置顶名单。
	SortWeight             int                     `json:"sort_weight"`
	QuotaType              int                     `json:"quota_type"`
	ModelRatio             float64                 `json:"model_ratio"`
	ModelPrice             float64                 `json:"model_price"`
	OwnerBy                string                  `json:"owner_by"`
	CompletionRatio        float64                 `json:"completion_ratio"`
	CacheRatio             *float64                `json:"cache_ratio,omitempty"`
	CreateCacheRatio       *float64                `json:"create_cache_ratio,omitempty"`
	ImageRatio             *float64                `json:"image_ratio,omitempty"`
	AudioRatio             *float64                `json:"audio_ratio,omitempty"`
	AudioCompletionRatio   *float64                `json:"audio_completion_ratio,omitempty"`
	EnableGroup            []string                `json:"enable_groups"`
	SupportedEndpointTypes []constant.EndpointType `json:"supported_endpoint_types"`
	BillingMode            string                  `json:"billing_mode,omitempty"`
	BillingExpr            string                  `json:"billing_expr,omitempty"`
	PricingVersion         string                  `json:"pricing_version,omitempty"`
}

type PricingVendor struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

var (
	pricingMap           []Pricing
	vendorsList          []PricingVendor
	supportedEndpointMap map[string]common.EndpointInfo
	lastGetPricingTime   time.Time
	updatePricingLock    sync.Mutex

	// 缓存映射：模型名 -> 启用分组 / 计费类型
	modelEnableGroups     = make(map[string][]string)
	modelQuotaTypeMap     = make(map[string]int)
	modelEnableGroupsLock = sync.RWMutex{}
)

var (
	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	modelSupportEndpointsLock = sync.RWMutex{}
)

func GetPricing() []Pricing {
	if time.Since(lastGetPricingTime) > time.Minute*1 || len(pricingMap) == 0 {
		updatePricingLock.Lock()
		defer updatePricingLock.Unlock()
		// Double check after acquiring the lock
		if time.Since(lastGetPricingTime) > time.Minute*1 || len(pricingMap) == 0 {
			modelSupportEndpointsLock.Lock()
			defer modelSupportEndpointsLock.Unlock()
			updatePricing()
		}
	}
	return pricingMap
}

func InvalidatePricingCache() {
	updatePricingLock.Lock()
	defer updatePricingLock.Unlock()

	pricingMap = nil
	vendorsList = nil
	lastGetPricingTime = time.Time{}
}

// GetVendors 返回当前定价接口使用到的供应商信息
func GetVendors() []PricingVendor {
	if time.Since(lastGetPricingTime) > time.Minute*1 || len(pricingMap) == 0 {
		// 保证先刷新一次
		GetPricing()
	}
	return vendorsList
}

func GetModelSupportEndpointTypes(model string) []constant.EndpointType {
	if model == "" {
		return make([]constant.EndpointType, 0)
	}
	modelSupportEndpointsLock.RLock()
	defer modelSupportEndpointsLock.RUnlock()
	if endpoints, ok := modelSupportEndpointTypes[model]; ok {
		return endpoints
	}
	return make([]constant.EndpointType, 0)
}

func updatePricing() {
	//modelRatios := common.GetModelRatios()
	enableAbilities, err := GetAllEnableAbilityWithChannels()
	if err != nil {
		common.SysLog(fmt.Sprintf("GetAllEnableAbilityWithChannels error: %v", err))
		return
	}
	// 预加载模型元数据与供应商一次，避免循环查询
	var allMeta []Model
	_ = DB.Find(&allMeta).Error
	metaMap := make(map[string]*Model)
	prefixList := make([]*Model, 0)
	suffixList := make([]*Model, 0)
	containsList := make([]*Model, 0)
	for i := range allMeta {
		m := &allMeta[i]
		if m.NameRule == NameRuleExact {
			metaMap[m.ModelName] = m
		} else {
			switch m.NameRule {
			case NameRulePrefix:
				prefixList = append(prefixList, m)
			case NameRuleSuffix:
				suffixList = append(suffixList, m)
			case NameRuleContains:
				containsList = append(containsList, m)
			}
		}
	}

	// 将非精确规则模型匹配到 metaMap
	for _, m := range prefixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasPrefix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range suffixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasSuffix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range containsList {
		for _, pricingModel := range enableAbilities {
			if strings.Contains(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}

	// 预加载供应商
	var vendors []Vendor
	_ = DB.Find(&vendors).Error
	vendorMap := make(map[int]*Vendor)
	for i := range vendors {
		vendorMap[vendors[i].Id] = &vendors[i]
	}

	// 初始化默认供应商映射
	initDefaultVendorMapping(metaMap, vendorMap, enableAbilities)

	// 构建对前端友好的供应商列表
	vendorsList = make([]PricingVendor, 0, len(vendorMap))
	for _, v := range vendorMap {
		vendorsList = append(vendorsList, PricingVendor{
			ID:          v.Id,
			Name:        v.Name,
			Description: v.Description,
			Icon:        v.Icon,
		})
	}

	modelGroupsMap := make(map[string]*types.Set[string])

	for _, ability := range enableAbilities {
		groups, ok := modelGroupsMap[ability.Model]
		if !ok {
			groups = types.NewSet[string]()
			modelGroupsMap[ability.Model] = groups
		}
		groups.Add(ability.Group)
	}

	//这里使用切片而不是Set，因为一个模型可能支持多个端点类型，并且第一个端点是优先使用端点
	modelSupportEndpointsStr := make(map[string][]string)

	// 先根据已有能力填充原生端点
	for _, ability := range enableAbilities {
		endpoints := modelSupportEndpointsStr[ability.Model]
		channelTypes := common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model)
		for _, channelType := range channelTypes {
			if !common.StringsContains(endpoints, string(channelType)) {
				endpoints = append(endpoints, string(channelType))
			}
		}
		modelSupportEndpointsStr[ability.Model] = endpoints
	}

	// 再补充模型自定义端点：若配置有效则替换默认端点，不做合并
	for modelName, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := json.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			endpoints := make([]string, 0, len(raw))
			for k, v := range raw {
				switch v.(type) {
				case string, map[string]interface{}:
					if !common.StringsContains(endpoints, k) {
						endpoints = append(endpoints, k)
					}
				}
			}
			if len(endpoints) > 0 {
				modelSupportEndpointsStr[modelName] = endpoints
			}
		}
	}

	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	for model, endpoints := range modelSupportEndpointsStr {
		supportedEndpoints := make([]constant.EndpointType, 0)
		for _, endpointStr := range endpoints {
			endpointType := constant.EndpointType(endpointStr)
			supportedEndpoints = append(supportedEndpoints, endpointType)
		}
		modelSupportEndpointTypes[model] = supportedEndpoints
	}

	// 构建全局 supportedEndpointMap（默认 + 自定义覆盖）
	supportedEndpointMap = make(map[string]common.EndpointInfo)
	// 1. 默认端点
	for _, endpoints := range modelSupportEndpointTypes {
		for _, et := range endpoints {
			if info, ok := common.GetDefaultEndpointInfo(et); ok {
				if _, exists := supportedEndpointMap[string(et)]; !exists {
					supportedEndpointMap[string(et)] = info
				}
			}
		}
	}
	// 2. 自定义端点（models 表）覆盖默认
	for _, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := json.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			for k, v := range raw {
				switch val := v.(type) {
				case string:
					supportedEndpointMap[k] = common.EndpointInfo{Path: val, Method: "POST"}
				case map[string]interface{}:
					ep := common.EndpointInfo{Method: "POST"}
					if p, ok := val["path"].(string); ok {
						ep.Path = p
					}
					if m, ok := val["method"].(string); ok {
						ep.Method = strings.ToUpper(m)
					}
					supportedEndpointMap[k] = ep
				default:
					// ignore unsupported types
				}
			}
		}
	}

	pricingMap = make([]Pricing, 0)
	for model, groups := range modelGroupsMap {
		if !isAllowedPricingModel(model) {
			continue
		}
		pricing := Pricing{
			ModelName:              model,
			EnableGroup:            groups.Items(),
			SupportedEndpointTypes: modelSupportEndpointTypes[model],
		}

		// 补充模型元数据（描述、标签、供应商、状态）
		if meta, ok := metaMap[model]; ok {
			// 若模型被禁用(status!=1)，则直接跳过，不返回给前端
			if meta.Status != 1 {
				continue
			}
			pricing.Description = meta.Description
			pricing.Icon = meta.Icon
			pricing.Tags = meta.Tags
			pricing.VendorID = meta.VendorID
			pricing.SortWeight = meta.SortWeight
		}
		modelPrice, findPrice := ratio_setting.GetModelPrice(model, false)
		if findPrice {
			pricing.ModelPrice = modelPrice
			pricing.QuotaType = 1
		} else {
			modelRatio, _, _ := ratio_setting.GetModelRatio(model)
			pricing.ModelRatio = modelRatio
			pricing.CompletionRatio = ratio_setting.GetCompletionRatio(model)
			pricing.QuotaType = 0
		}
		if cacheRatio, ok := ratio_setting.GetCacheRatio(model); ok {
			pricing.CacheRatio = &cacheRatio
		}
		if createCacheRatio, ok := ratio_setting.GetCreateCacheRatio(model); ok {
			pricing.CreateCacheRatio = &createCacheRatio
		}
		if imageRatio, ok := ratio_setting.GetImageRatio(model); ok {
			pricing.ImageRatio = &imageRatio
		}
		if ratio_setting.ContainsAudioRatio(model) {
			audioRatio := ratio_setting.GetAudioRatio(model)
			pricing.AudioRatio = &audioRatio
		}
		if ratio_setting.ContainsAudioCompletionRatio(model) {
			audioCompletionRatio := ratio_setting.GetAudioCompletionRatio(model)
			pricing.AudioCompletionRatio = &audioCompletionRatio
		}
		if billingMode := billing_setting.GetBillingMode(model); billingMode == "tiered_expr" {
			if expr, ok := billing_setting.GetBillingExpr(model); ok && strings.TrimSpace(expr) != "" {
				pricing.BillingMode = billingMode
				pricing.BillingExpr = expr
			}
		}
		pricingMap = append(pricingMap, pricing)
	}

	// 防止大更新后数据不通用
	if len(pricingMap) > 0 {
		pricingMap[0].PricingVersion = "5a90f2b86c08bd983a9a2e6d66c255f4eaef9c4bc934386d2b6ae84ef0ff1f1f"
	}

	// 刷新缓存映射，供高并发快速查询
	modelEnableGroupsLock.Lock()
	modelEnableGroups = make(map[string][]string)
	modelQuotaTypeMap = make(map[string]int)
	for _, p := range pricingMap {
		modelEnableGroups[p.ModelName] = p.EnableGroup
		modelQuotaTypeMap[p.ModelName] = p.QuotaType
	}
	modelEnableGroupsLock.Unlock()

	lastGetPricingTime = time.Now()
}

func isAllowedPricingModel(name string) bool {
	// bblabu 图片全量精确白名单（2026-12-31，上游 CNY 价 +¥0.1）。
	if bblabuImagePricingModels[name] {
		return true
	}
	// 文本模型：只保留 gpt-6 系列 + MiniMax M3 家族
	if strings.HasPrefix(name, "gpt-6") {
		return true
	}
	if strings.EqualFold(name, "MiniMax-M3") || strings.EqualFold(name, "MiniMax-M3.1-Flash") {
		return true
	}
	// DeepSeek-Flash（渠道 1 MiniMax-M3，type=35，2026-12-27 用户口径上广场）：
	// 此前一直在 channels.models / abilities 里可调用，但不在本白名单与 models
	// 卡片里，广场不展示。按量计价：ModelRatio=0.136986（输入 ¥2/百万）、
	// CompletionRatio=4（输出 ¥8/百万）、CacheRatio=0.1（缓存命中 ¥0.2/百万）。
	// ⚠️ 精确匹配：不前缀匹配，避免把上游或其它渠道的 DeepSeek 变体带进来。
	if name == "DeepSeek-Flash" {
		return true
	}
	// 二春(erchun) wan3 新线路：480P/720P/1080P 三档定价
	if name == "wan3-新大陆" {
		return true
	}
	// OpenCode Go（oc-go，渠道 35）文本模型（2026-12-02 上架）：
	//   deepseek-v4.1-flash-1017：对外名，渠道 model_mapping 转上游 deepseek-v4.1-flash；
	//   mimo-v2.6-flash：上游同名。
	// 定价与官网 Go 档位一致（USD/1M tokens）。deepseek 官网分峰谷价，站内统一按高峰档计费。
	// hy4-flash-free 上游已停止提供，暂不上架；hy4-flash 未定价前同样不放行。
	if name == "deepseek-v4.1-flash-1017" || name == "mimo-v2.6-flash" {
		return true
	}
	// 阿里百炼 Token Plan 订阅通道（2026-12-10 上架，渠道 Aliyun-TokenPlan）：
	//   套餐专属 sk-sp- key + token-plan 专属 Base URL（普通百炼 key 打这个域名会 401）。
	//   定价按百炼官网按量价（¥/百万 Token）：DeepSeek 官网分峰谷价，站内统一按高峰档计费。
	//   qwen3.7-plus / qwen3.6-flash 上游未公布价格、decision-model 输出计费口径不明，暂不放行。
	if name == "qwen4-max" || name == "qwen3.8-max" || name == "qwen3.8-flash" || name == "qwen3.7-max" ||
		name == "glm-5.4" || name == "glm-5.3" || name == "glm-5.2" ||
		name == "deepseek-v4.1-flash" || name == "deepseek-v4-pro-0813" || name == "deepseek-v4-flash-0731" {
		return true
	}
	// Moonshot Kimi（2026-12-10 上架）：走阿里百炼普通按量 key（渠道 Aliyun-Kimi），
	// 上游模型名与公开名同名。定价按百炼官网按量价（¥/百万 Token）。
	if name == "kimi-k3.1-pro" {
		return true
	}
	// 鸡出没国模兜底（2026-12-28 上架，渠道「鸡出没 国模兜底」）：
	// 上游目录按 key 放行，定价按 models.dev 官网 USD 价 ×7.3 折算 CNY，
	// 写入 ModelRatio / CompletionRatio / CacheRatio，原 MODEL 基线价格不改。
	if name == "deepseek-v4.1-flash-1214" || name == "glm-5.3-flash" ||
		name == "kimi-k3" || name == "kimi-k3.2-flash" ||
		name == "mimo-v2.6-pro" || name == "minimax-m4" {
		return true
	}
	// 自部署破甲模型（2026-12-21 上架，渠道「自部署 破甲 Qwen3.5-9B（Mac）」，type 1）：
	//   Mac 上 llama.cpp 跑 9B Q4，经 SSH 反向隧道暴露给 new-api（default 分组）。
	//   定价参照 DeepSeek 高峰档：输入 ¥2/1M、输出 ¥8/1M，缓存命中为正价 1/5（¥0.4/1M）。
	if name == "qwen3.5-9b-heretic" {
		return true
	}
	// 自部署 Qwen4-35B-A3B 破甲（2026-12-23 上架，渠道「自部署 Qwen4-35B-A3B（GPU）」，type 1）：
	//   GPU 机器上 llama.cpp 跑 AD-Q4_K_M（imatrix）+ PLE 表 + mmproj，经 119 的 SSH 桥
	//   （172.18.0.1:18090 → GPU 127.0.0.1:8090 的 qwen4-proxy）暴露给 new-api；default 分组。
	//   用户口径：定价与 DeepSeek 完全一致 —— 取站内 deepseek-v4.1-flash 的同一组倍率
	//   （输入 ¥1.6/1M、输出 ¥6.4/1M、缓存命中 ¥0.032/1M）。
	//   proxy 侧有"视频任务优先"队列：GPU 在渲染视频时文本请求排队，超时才 503。
	if name == "qwen4-35b-a3b-uncensored" {
		return true
	}
	// Youkou 直连文本模型
	if name == "deepseek-v4-flash" {
		return true
	}
	if name == "deepseek-v4-flash-vision-exp" {
		return true
	}
	if name == "deepseek-v4-pro" {
		return true
	}
	// 图像模型：gpt-image-2/2.5 + youkou 图像（doubao / gemini）
	if name == "gpt-image-2" {
		return true
	}
	if name == "gpt-image-2.5" {
		return true
	}
	// GPT 官方图片模型（2026-11-28 号池升 0.2.21 后可用）：官网真实名，
	// 客户侧原样展示，不做改名。
	// 2026-11-29 用户决定：官方图片线只留 2.6 新版两个变体
	// （flare ¥0.1/张、sunburst ¥0.15/张），2.5 变体下架、不进广场。
	if name == "gpt-image-2.6-flare" || name == "gpt-image-2.6-sunburst" {
		return true
	}
	// 官方渠道图片模型：上游同为 gpt-image-2，独立命名以区分二手图片渠道
	if name == "gpt-image-2.5-官方" {
		return true
	}
	// h3-image（2026-11-13 上架）：GPU 服务器 MiniMax H3-Image 文生图，
	// 同步 POST /v1/images/generations，按张 ¥0.05/张。对外只放行这个
	// 公开名；上游兼容 id qwen_image_21 只存在于渠道 model_mapping，
	// **不上广场**（客户侧不能出现 qwen 字样）。
	if name == "h3-image" {
		return true
	}
	// qwen-image-2.1-omni（2026-12-24 上架）：GPU 服务器 Qwen-Image-2.1 Omni，
	// 同步 POST /v1/images/generations，按张 ¥0.20/张。上游 id
	// qwen_image_21_omni 只存在于渠道 model_mapping，不上广场。
	if name == "qwen-image-2.1-omni" {
		return true
	}
	if name == "doubao-seedream-5-0-260128" {
		return true
	}
	if name == "gemini-3-pro-image-preview" {
		return true
	}
	if name == "gemini-3.1-flash-image-preview" {
		return true
	}
	// 语音模型（MiniMax 官方直连，2026-11-28 上架）：
	//   语音识别 asr-1.0 按音频时长计费，对客户 ¥0.5/小时（上游 ¥2.50/小时）；
	//   同步 TTS speech-2.8-hd / speech-2.8-turbo 按输入字符数计费。
	// 三者都走 /v1/audio/*，不能与文本模型的前缀规则共用，必须逐字精确匹配。
	// 阿里语音公开名 2026-12-09 起只有 qwen3-asr-flash（渠道 model_mapping 转
	// 上游 qwen-audio-3.1-asr-flash），旧的 qwen-audio-3.1-asr-flash 已退役。
	// 自建 FunASR（2026-12-18，渠道 SelfHosted-FunASR）：
	//   fun-asr-nano-gpu / fun-asr-nano-cpu / sensevoice-small。
	// 与 asr-1.0 同一计费口径（按音频时长，1 分钟 = 1000 token，对客 ¥0.5/小时），
	// 所以放行到广场；三个名字都是上游真实模型名，无需 mapping。
	if name == "asr-1.0" || name == "qwen3-asr-flash" ||
		name == "fun-asr-nano-gpu" || name == "fun-asr-nano-cpu" || name == "sensevoice-small" {
		return true
	}
	if name == "speech-2.8-hd" || name == "speech-2.8-turbo" {
		return true
	}
	// 视频模型：全部上游模型均展示
	if name == "aliyun:wan-3.0" {
		return true
	}
	if strings.HasPrefix(name, "hailuo-h3") {
		return true
	}
	// MiniMax 官方 v2 视频（H3 / H3 Max）：按秒 + 分辨率倍率计价，上广场。
	if name == "MiniMax-H3" || name == "MiniMax-H3-Max" {
		return true
	}
	if name == "seedance2.0特惠版" {
		return true
	}
	if name == "seedance2.5特惠版" {
		return true
	}
	if strings.HasPrefix(name, "sd2.5") {
		return true
	}
	if name == "sd-2.5" {
		return true
	}
	// MegaAI 渠道（newapi.megabyai.cc）2026-11-24 新上架的两档（按秒 + 分辨率档）：
	//   seedance-2.0-fast-m5：480p ¥0.20/秒、720p ¥0.39/秒
	//   seedance-2.0-m5     ：480p ¥0.25/秒、720p ¥0.48/秒
	// 定价口径 = 上游各档 + ¥0.04/秒（用户 2026-11-24 口径「各个分辨率加 4 分钱」）。
	// 均为 4–15 秒、480p/720p 两档、9 图/3 视频/3 音频。
	//
	// ⚠️ 精确匹配：站内还有 seedance-2-0-fast / seedance-2-5 / cp-seedance-2.0 等
	// 相近名，前缀匹配会误命中别家商品。
	if name == "seedance-2.0-fast-m5" || name == "seedance-2.0-m5" {
		return true
	}
	// seedance-2.0-fast-m1 / seedance-2.0-m1（MegaAI，type=64，2026-12-22 接入）：
	// 与 m5 同族（按秒 + 480p/720p 两档、4–15 秒、9/3/3 素材），上游价更低：
	//   0.07 / 0.14、0.09 / 0.19 元每秒 → 对外各档 +¥0.04/秒
	//   （480p ¥0.11 / ¥0.13，720p ¥0.18 / ¥0.23；用户 2026-12-22 口径「同 m5」）。
	// 差别：上游把**参考视频总秒数**按同价并入计费时长（adaptor 在 validate 阶段探测）。
	//
	// ⚠️ 只登记这两个精确名：上游同目录还有 seedance-2.0-fast-m3 / -mini-m1 /
	// -mini-m3 等未定价变体，前缀匹配会把它们带进广场变成 0 元商品。
	if name == "seedance-2.0-fast-m1" || name == "seedance-2.0-m1" {
		return true
	}
	// T3-seedance-2.5（MegaAI，2026-11-30 重新上架）：
	// 上游现口径「30图10视频10音频，720p，4-30秒，不卡脸，16:9 / 9:16 / 1:1」，
	// 按次 ¥3.8/次 → 对外 ¥4.8/次（用户口径「上游 +¥1」）。只有 720p 一档。
	//
	// ⚠️ 精确匹配：站内还有 seedance-2-5 / seedance-2.5 / T2-seedance-2.0 等相近名，
	// 前缀匹配会误命中别家商品。
	if name == "T3-seedance-2.5" {
		return true
	}
	// T3-seedance-2.5-flash（MegaAI，2026-12-04 接入）：
	// 与 T3-seedance-2.5 同一个上游、同一套任务接口、**同一个价**（上游 ¥3.8/次，
	// 对外 ¥4.80/次，用户 2026-12-04 口径「价格和 T3-seedance-2.5 一致」）。
	// 是并存的另一档型号而不是别名 —— 上游目录里 T3-seedance-2.5 仍在，
	// 只是 12-03 起返回 409「模型维护中」，flash 是同期上架的新档。
	//
	// ⚠️ 只登记这个精确名：上游还有 T3-seedance-2.5-720p 等未定价变体，
	// 前缀匹配会把它们带进广场变成 0 元商品。
	if name == "T3-seedance-2.5-flash" {
		return true
	}
	// T3-seedance-2.5-特惠（2026-12-05 用户改名）：对外「特惠」壳，实际执行落到
	// T3-seedance-2.5-flash，同价 ¥4.8/次、同能力（720p、4–30 秒、10/5/5 素材）。
	//
	// ⚠️ 精确匹配：站内还有 T3-seedance-2.5 / T3-seedance-2.5-flash，
	// 以及上游未定价的 T3-seedance-2.5-720p 等变体，前缀匹配会误带入广场。
	if name == "T3-seedance-2.5-特惠" {
		return true
	}
	// T1-seedance-2.5-720（MegaAI，2026-12-02 接入）：
	// 与 T3-seedance-2.5 同一个上游、同一套任务接口，但**是另一个商品**（价格不同，不是别名）：
	// 只出 720p、4–30 秒、30图/10视/10音，按次一口价对外 ¥4.5/次
	// （用户 2026-12-02 口径「定价 4.5 一条」）。
	//
	// ⚠️ 精确匹配：站内还有 T2-seedance-2.0 / T3-seedance-2.5 / seedance-2-5 等相近名。
	if name == "T1-seedance-2.5-720" {
		return true
	}
	// T1-seedance-2.6-flash（MegaAI，type=64，2026-12-20 接入）：
	// 同上游另一档商品（不是别名）：只出 720p、4–30 秒，图 ≤10 / 音 ≤5、
	// **不支持参考视频**，按次一口价对外 ¥4.00/次（用户 2026-12-20 口径「定价 4 块一条」）。
	//
	// ⚠️ 精确匹配：站内还有 T1-seedance-2.6 / T1-seedance-2.5-720 / T3-seedance-2.5-flash 等相近名。
	if name == "T1-seedance-2.6-flash" {
		return true
	}
	// T5-seedance-2.5（MegaAI，2026-12-02 接入）：
	// 与 T3/T1 同一个上游、同一套任务接口，但**是另一个商品**（上游 ¥5.5/次，不是别名）：
	// 只出 720p、4–30 秒、30图/10视/10音，上游写明「支持全比例」，
	// 按次一口价对外 ¥7.00/次（用户 2026-12-02 口径「定价 7 元一条」）。
	//
	// ⚠️ 精确匹配：站内还有 T2-seedance-2.0 / T3-seedance-2.5 / T1-seedance-2.5-720 等相近名。
	if name == "T5-seedance-2.5" {
		return true
	}
	// seedance-2.6-m3（MegaAI，type=64，2026-12-19 接入）：
	// Seedance 2.6 档，对外名去掉上游档位的 flash（上游真实商品名
	// seedance-2.6-flash-m3）。**按输出秒数 + 分辨率档（720p/1080p）**，
	// 带参考视频单价更高；对外 720p ¥0.21/0.37、1080p ¥0.45/0.83 元每秒
	// （用户 2026-12-23 口径「各档 +¥0.05/秒」，随上游改价）。
	//
	// ⚠️ 精确匹配：上游还有 seedance-2.6 / seedance-2.6-flash / seedance-2.6-m1
	// 等未定价变体，前缀匹配会把它们带进广场变成 0 元商品。
	if name == "seedance-2.6-m3" {
		return true
	}
	// seedance-2.6-flash-m1（MegaAI，type=64，2026-12-23 接入）：
	// 2.6 m1 档（480p/720p/1080p，4–30 秒，10/5/5 素材），对外各档 +¥0.05/秒。
	// **对外名保留 flash**：上游另有更贵的 seedance-2.6-m1（0.58/秒、支持 4K），
	// 去 flash 会撞名。
	//
	// ⚠️ 精确匹配：上游还有 seedance-2.6 / seedance-2.6-flash / seedance-2.6-m1 /
	// seedance-2.6-m3 等变体，前缀匹配会把未定价的变体带进广场变 0 元商品。
	if name == "seedance-2.6-flash-m1" {
		return true
	}
	// seedance-2.6-flash（MegaAI，type=64，2026-12-23 新增**聚合商品**）：
	// 一个对客名字、两条执行链路 —— 优先便宜的 seedance-2.6-flash-m1
	// （480p/720p/1080p），确定未受理的失败兜底贵的 seedance-2.6-m3。
	// 对客定价按**贵的 m3**：720p ¥0.21（带参考 ¥0.37）、1080p ¥0.45（带参考 ¥0.83），
	// 480p 只有 m1 能跑、沿用 ¥0.14。
	//
	// ⚠️ 精确匹配：上游自己也有一个同名但更贵的 `seedance-2.6-flash`（0.1852/秒），
	// 前缀匹配会把一堆未定价变体带进广场。
	if name == "seedance-2.6-flash" {
		return true
	}
	// z-seedance-2.6（有赞 Wan3，type=63，2026-12-19 接入）：
	// 对外名去掉上游档位里的 flash（上游真实商品 ID o-seedance-2.6-flash）。
	// 与 seedance-2.6-m3 同价（用户口径「定价一样」）：720P ¥0.20/秒、1080P ¥0.50/秒，
	// 参考视频秒数并入计费。
	//
	// ⚠️ 精确匹配：站内还有 seedance-2.6 / o-seedance-2.6-flash（上游 ID，不对外）等变体。
	if name == "z-seedance-2.6" {
		return true
	}
	// Nim（nim.video）视频族：用户口径「先上架，调用显示「敬请期待」」。
	// 只负责展示；manwu adaptor 在入口校验阶段就拒绝，不会产生任何扣费。
	if constant.IsNimFamily(name) {
		return true
	}
	// Oraku（oraku.com）视频族：与 Nim 同一口径（先上架展示，调用返回「敬请期待」）。
	// 定价与真机受理取证完成前不开放售卖；manwu adaptor 入口即拒绝，无预扣。
	if constant.IsOrakuFamily(name) {
		return true
	}
	// ak-seedance2.5（米粒 API，type=72，2026-12-03 接入）：
	// 上游目录 720p 一口价 ¥3/条，对外 **¥5.00/条**（用户 2026-12-03 口径「定价 5 块一条」）。
	// 能力：720p、4–30 秒（>9 张图或含音视频时 5–30）、30 图 / 10 视 / 10 音、
	// 参考音视频合计 ≤30 秒、ratio 含 21:9 与 auto。
	//
	// ⚠️ 精确匹配：站内还有 T5-seedance-2.5 / T3-seedance-2.5 / seedance-2.5-kivo
	// / seedance-2.5 / el-seedance-2.5 等相近名，前缀匹配会误伤。
	if name == "ak-seedance2.5" {
		return true
	}
	// seedance-2.5-kivo（有赞 Wan3，2026-11-30 上架）：
	// 上游 SD2.5 按秒稳定线路，480p/720p/1080p 三档逐档定价（对外 ¥0.25 / ¥0.40 / ¥1.05 每秒）。
	// 精确匹配 —— 站内还有 seedance-2.5 / seedance-2.5-flash / seedance2.5-特惠 等相近名。
	if name == "seedance-2.5-kivo" {
		return true
	}
	// 有赞渠道的新独立模型（2026-11-18 上架，公开名 **wan-3.0-yz**）：
	// 上游独立模型 ID 是 wan-3.0，按秒计费 ¥0.20/秒（720P）/ ¥0.25/秒（1080P），
	// 时长 10-30 秒逐秒可选。
	//
	// ⚠️ 这个公开名**曾经**是 "wan-3.0"（2026-11-18 改名为 wan-3.0-yz）。
	// "wan-3.0" 那个名字先后属于过 MegaAI 渠道（已停售，代码侧已改名归档为
	// "wan-3.0-megabyai-retired"），现在它只是**上游 ID**，不是任何商品的公开名。
	// 精确匹配，不会与下面 wan-3.0-pro / wan-3.0-特惠 互相命中。
	if name == "wan-3.0-yz" {
		return true
	}
	// 有赞渠道的 wan-3.0-pro（2026-11-18 上架）：上游独立模型，按条计费
	// 720P ¥4.5、1080P ¥5.5；时长 4-30 秒、画幅仅 16:9 / 9:16。
	// 精确匹配，不会与上面有赞的 wan-3.0-yz 互相命中。
	if name == "wan-3.0-pro" {
		return true
	}
	// 有赞渠道的 hk-wan3（2026-11-19 上架，2026-11-20 补广场与描述）：
	// WAN3 官渠满血满参，按秒计费 480P ¥0.18 / 720P ¥0.25 / 1080P ¥0.48
	// （基准档 480P），时长 4-30 秒。参考视频**不额外收费**，只按生成秒数收。
	// 精确匹配，不与上面的 wan-3.0-yz / wan-3.0-pro 互相命中。
	if name == "hk-wan3" {
		return true
	}
	// 有赞渠道的 magi-2（2026-11-25 上架）：多模态参考视频模型，
	// **按条 + 分辨率分档**：480p ¥3.5 / 720p ¥3.9 / 1080p ¥3.9（与时长无关），
	// 时长 4–30 秒、画幅 6 档（含 21:9）、参考图 10 / 视频 5 / 音频 5。
	// 精确匹配：站内没有其它叫 magi 的模型，但不留前缀匹配的口子。
	if name == "magi-2" {
		return true
	}
	// 有赞渠道的 happywan / happywan-prime（2026-12-08 上架）：
	// 多模态参考视频模型（2–45 秒、50 图/10 视频/10 音频），
	// **按秒 + 分辨率分档**，参考视频秒数并入计费：
	// happywan 480P ¥0.18 / 720P ¥0.31 / 1080P ¥0.57（元/秒）；
	// prime 480P ¥0.258 / 720P ¥0.466 / 1080P ¥0.869。
	// 精确匹配（带后缀的 -prime 是另一件商品，不能前缀匹配到标准版）。
	if name == "happywan" || name == "happywan-prime" {
		return true
	}
	// 有赞渠道的 happywan-orbi / z-happywan-prime（2026-12-18 上架）：
	// 系列:happywan 的两个新商品，**按输出秒数 + 分辨率分档**，参考视频不另计时长。
	// 2026-12-28 分组统一定价（带 prime 的是另外一组，分开统一）：
	//   happywan-orbi    0.18 / 0.31 / 0.57 元/秒（同 happywan）
	//   z-happywan-prime 0.258 / 0.466 / 0.869 元/秒（同 happywan-prime）
	// 精确匹配：与上面两个带后缀的名字互不包含，不留前缀口子。
	if name == "happywan-orbi" || name == "z-happywan-prime" {
		return true
	}
	// 有赞渠道 o-happywan（2026-12-28 接入）：HappyWan 特价自供，
	// **按条 + 分辨率档** ¥3 / ¥4 / ¥5 元/条（上游 2/3/4 每档 +¥1）。
	// 精确匹配：列表里还有 o-happywan-prime 等相近名。
	if name == "o-happywan" {
		return true
	}
	// MegaAI HappyWan m1 两档（2026-12-30 上架，上游各档 +¥0.05）：
	//   happywan-m1      ¥0.17 / ¥0.20 / ¥0.52 元/秒
	//   happywan-prime-m1 ¥0.23 / ¥0.31 / ¥0.74 元/秒
	// 精确匹配，别把上游 happywan-m3 / happywan-prime-m3 等未定价变体带进广场。
	if name == "happywan-m1" || name == "happywan-prime-m1" {
		return true
	}
	// kling-4.5-preview（2027-01-01 上架）：可灵 4.5 Preview 聚合商品，
	// MegaAI（type=64，按分辨率 SKU kling-4.5-480p/-1080p 提交）优先、
	// 客美（type=71，上游名 kling-4-5-preview）兑底路由；
	// **按秒 + 分辨率档**：480p ¥0.3/秒、1080p ¥1/秒；4–45 秒；
	// 只收参考图（≤9），不支持参考视频/音频。
	// 精确匹配：上游还有 kling-4.5 / kling-4.5-m1 / T1/T2/T3-kling-4.5 等
	// 未定价或不同价变体，不能前缀匹配带进广场。
	if name == "kling-4.5-preview" {
		return true
	}
	// 有赞 Wan3 的 sd2.5-yg（2026-12-12 上架）：上游 SD2.5 内卷专供，
	// **按条一口价 ¥4.5/条**，480p/720p 两档同价、4–30 整秒。
	// 精确匹配：站内还有 sd2.5 / seedance-2.5 / seedance-2.5-kivo 等相近名。
	if name == "sd2.5-yg" {
		return true
	}
	// 有赞 Wan3 的对外别名：客户看到 seedance2.5-特惠，实际由 wan3.0-video-prime
	// 执行（2026-10-29 起）。此前它挂在 MegaAI 渠道按次卖 ¥5.0/条，2026-10-26
	// 随该渠道停售而空置。现计费为**独立定价**：按秒 720P ¥0.20 / 1080P ¥0.30，
	// 不跟随 wan3.0-video-prime（2026-10-29 老板明确）。
	// 所以它必须显示「/秒」而不是「/次」（见前端 isPerSecondModel）。
	if name == "seedance2.5-特惠" {
		return true
	}
	// seedance2.5-活动（2026-11-02 上架）：seedance2.5 促销族的**按次档**，
	// 与母本 seedance2.5-特惠 同货源同链路，只是定价口径不同
	// （¥4.5/条，与时长无关；2026-11-11 起支持 2-30 秒）。
	//
	// ⚠️ 判定走**能力组**（constant.IsSeedance25PerCall），不要在这里手写模型名 ——
	// 能力组是「谁是这一族 + 谁按次计费」的唯一来源；将来促销族再加按次档位，
	// 这里自动生效，不会出现「加了模型忘了上广场」。
	//
	// ⚠️ 母本刻意**不**用能力组判定：母本是**按秒**档，与按次档必须分开 ——
	// 前端的「/秒 vs /次」显示依赖这个区分（见 web 的 isPerSecondModel）。
	// 母本走上面的精确匹配，活动版走下面的能力组，**互不干扰**。
	if constant.IsSeedance25PerCall(name) {
		return true
	}
	if strings.HasPrefix(name, "xuan:") {
		return true
	}
	// wan3 系：官网标准版（wan3.0-video-官网）与有赞两个在售模型
	// （wan3.0-video / wan3.0-video-prime，2026-10-28 起与上游命名一致）共用该前缀。
	// ⚠️ 旧名必须先拦掉再走前缀，否则 wan3.0-video-prime-1080p 会被前缀吃掉：
	// 两者仍留在渠道 17 的 models 里，只为让历史客户的请求拿到可读错误
	// （可调用、不上广场）。渠道一旦被编辑，UpdateAbilities 会按 channels.models
	// 重新生成能力行 —— 白名单若放行，它们就会重新出现在广场，与「广场命名
	// 与上游一致」的约定冲突。wan2.7-r2v 则已被上游下架。
	switch name {
	case "wan3.0-smart", "wan3.0-video-prime-1080p", "wan2.7-r2v":
		return false
	}
	// wan3.0-720p-特惠（2026-10-29 上架，2026-10-30 改名）：官网渠道的 720P 成片档。
	// ⚠️ 必须显式放行 —— 它**不以 "wan3.0-video" 开头**（是 "wan3.0-720p-"），
	// 下面的前缀判断拦不住它，不加就会在广场里看不到、也算不出价。
	//
	// ⚠️ 旧名 `wan3.0-720p-官网` **故意不在这里**（过渡期只保可调用）：
	// 广场是「客户挑模型」的界面，同一份货挂两个名字会让客户不知道该用哪个，
	// 也会让「广场命名」与上游对齐的约定破功。旧名仍需配 ModelPrice，
	// 否则旧名调用会算不出价（见 setting/ratio_setting/model_ratio.go）。
	if name == "wan3.0-720p-特惠" {
		return true
	}
	// wan3.0-720p-按次（2026-11-01 上架）：心笔 Model Router 渠道的 720P 成片档。
	// 同样以 "wan3.0-720p-" 开头、不以 "wan3.0-video" 开头，必须显式放行。
	// 与特惠的区别只在计费口径（按次 ¥4.5/次 vs 按秒 ¥0.20/秒），链路相同。
	if name == "wan3.0-720p-按次" {
		return true
	}
	if strings.HasPrefix(name, "wan3.0-video") {
		return true
	}
	// 客美 Kemeitv（渠道 71）的两个万相特价变体（2026-11-19 上架）：
	// wan3.0-video-tj / wan3.0-video-prime-tj。
	//
	// ⚠️ 它们**本来就被上面的 "wan3.0-video" 前缀判断放行**，
	//	这里再显式写一遍是**回归守卫**：万一后人收紧前缀判断（比如为了
	//	挡掉某个重名模型），这两个新上架的模型会静默从广场消失 ——
	//	客户看不到、也不算得出价，而渠道与 abilities 都在，是最难查的一类故障。
	//
	// 与站内已有 wan3.0-video / wan3.0-video-prime 是**两条独立货源**，
	// 对外价按同价位对齐（见 setting/ratio_setting/model_ratio.go）。
	switch name {
	case "wan3.0-video-tj", "wan3.0-video-prime-tj":
		return true
	}
	// 三元巡狩 wanwan 1080P（拼车）慢速档：按次计费，次日出片
	if name == "wan3.0-1080p-慢速" {
		return true
	}
	// wan3.0-班车（2026-11-04 上架，原名「wan3.0-排队」）：视频生成车站排队通道
	// 的万相 wan3 全模态，攒批发车。同样以 "wan3.0-" 开头、不以 "wan3.0-video"
	// 开头，必须显式放行，否则广场里看不到、也算不出价。
	//
	// ⚠️ 旧名「wan3.0-排队」**故意不在这里**：改名时生产库尚无该模型的渠道与
	// 能力记录，不存在旧名调用方，广场上不该同时挂两个名字。
	if name == "wan3.0-班车" {
		return true
	}
	// AutoDL ComfyUI：全部已配置工作流（autodl: 前缀）
	if strings.HasPrefix(name, "autodl:") {
		return true
	}
	// SeetaCloud（2026-11-06 接入；2026-11-08 V2 退役）：自建 ComfyUI 实例的
	// ArcReel-H3 网关，对外只留 minimax_h3_omni（多模态参考 9 图 + 3 视频 +
	// 3 音频 + 1080p）。V2 与两个旧中文名都不再上广场；适配器里的映射仍保留，
	// 让在途请求跑完。
	if name == "minimax_h3_omni" {
		return true
	}
	// MiniMax-H3 PRISM 链（2026-12-24 上架；2026-12-27 对外改名 minimax_h3）：
	// 同 Omni 契约的 ref2va 链，只开 480P（¥0.10/秒）与 768p（¥0.15/秒）两档。
	// ⚠️ 上游工作流 ID 仍是 minimax_h3_prism（seeta.workflowPrism），
	// 对客不可见：报错里的这个名字由 upstreamVendorLiterals 统一摘除。
	if name == "minimax_h3" {
		return true
	}
	// Youkou Seedance（volcengine-ark-video 协议，最小成本逐个接入）
	if name == "hmseedance_v2.0不支持真人" {
		return true
	}
	// 漫屋 ArcReel Seedance 2.0/2.5 视频生成
	if name == "seedance-2.0" || name == "seedance-2.5" {
		return true
	}
	// 漫屋 ArcReel ElevenLabs（elevenlabs.io 图像和视频创作台，2026-11-21 上架）：
	// 只一档 el-seedance-2.5（Seedance 2.5 Flash）。
	// 按秒计价：480p ¥0.25/秒、720p ¥0.50/秒（ModelPrice 配 480p 基准价，
	// EstimateBilling 给 seconds 倍率 + 720p size 倍率 2.0）。
	//
	// ⚠️ 与 CapCut 的 cp-seedance-2.5flash 只差前缀，是**两个独立商品**
	// （不同官网、不同账号池、不同价），不要合并进 IsCapcutFamily。
	if name == "el-seedance-2.5" || name == "el-seedance-2.0mini" || name == "el-gemini-1.2flash" {
		return true
	}
	// 漫屋 ArcReel CapCut（剪映国际版）五档：cp-seedance-2.0mini /
	// -2.0fast / -2.0 / -2.5flash / -2.5。
	//
	// ⚠️ 判定走**能力组**（constant.IsCapcutFamily），不要在这里手写模型名 ——
	// 能力组是「谁是这一族」的唯一来源；将来加第六档，这里自动生效，
	// 不会出现「加了模型忘了上广场」。
	//
	// ⚠️ 能力组用**精确集合**：公开名 `cp-seedance-2.5flash` 包含子串
	// `cp-seedance-2.5`，前缀匹配会误伤别家渠道的枚举表。
	if constant.IsCapcutFamily(name) {
		return true
	}
	// 漫屋 ArcReel 两档视频（sd-seedance-2.0fast / sd-seedance-2.0，2026-11-22 上架）：
	// fast ¥0.10/秒、标准 ¥0.22/秒，固定 720p + 9:16。
	//
	// ⚠️ 判定同样走**能力组**（constant.IsTiktokFamily），不在这里手写模型名 ——
	// 能力组是「谁是这一族」的唯一来源，将来加档位这里自动生效。
	// ⚠️ 能力组是精确集合：`sd-seedance-2.0fast` 包含子串 `sd-seedance-2.0`，
	// 前缀匹配会把 fast 档当成标准档（价差 2 倍以上）。
	if constant.IsTiktokFamily(name) {
		return true
	}
	// 漫屋 ArcReel → Higgsfield 的 Seedance 2.5（2026-11-25 上架）：
	// ¥0.25/秒、分辨率固定 720p、时长 4–30 秒。
	// ⚠️ 与 TikTok 的 sd-seedance-2.0* / CapCut 的 cp-seedance-2.5 /
	// ElevenLabs 的 el-seedance-2.5 都是不同商品，精确集合互不命中。
	if constant.IsHiggsfieldFamily(name) {
		return true
	}
	// 漫屋 ArcReel 豆包官网视频（公开名，转发前由 manwu adaptor 翻译成官网真名）：
	//   seedance-2.0fast（2026-12-22 由 seedance-2-0-fast 改名；4–15 秒、480p/720p）；
	//   seedance-2-5（2026-10-12 由 db-seedance-2-5 改名）。
	// ⚠️ 旧名 seedance-2-0-fast **不再放行**：改名同时换了商品口径与价目，
	// 放行旧名等于用新价卖旧规格（见 manwu adaptor ModelDoubao20Fast 注释）。
	if name == "seedance-2-5" || name == "seedance-2.0fast" {
		return true
	}
	// 豆包 Seedance 2.0 **标准版**（2026-11-22 上架，按秒 ¥0.25）。
	//
	// ⚠️ 与 dola 的 `seedance-2.0`（点号，按次 ¥1.0）、CapCut 的 `cp-seedance-2.0`
	// 是三个不同商品：不同官网、不同账号池、不同计价，**不互为别名**。
	if name == "seedance-2-0" {
		return true
	}
	// 豆包 Seedance **2.5 Flash**（2026-11-22 上架；2026-11-23 改成**按条 ¥4.0**、4–30 秒、固定 720p）。
	//
	// ⚠️ 三个近名互不命中：按次的 `seedance-2-5`、CapCut 的
	// `cp-seedance-2.5flash`（¥0.15/秒、480p）、ElevenLabs 的 `el-seedance-2.5`。
	// 本白名单只放行**对外公开名**，上游真名
	// `doubao-seedance-2-5-flash-260628` 只存在于 adaptor 的 modelSpecs。
	if name == "seedance-2-5-flash" {
		return true
	}
	// 漫屋 ArcReel Gemini 官网视频 / Nano Banana Pro 远端图片：价格与 ArcReel 站点口径一致
	//（¥1.0/次、¥0.3/张），上广场。
	if name == "gemini-web-video" || name == "Nano Banana Pro" {
		return true
	}
	// 漫屋 ArcReel 豆包系图片两个模型（2026-11-07 上架）：公开名 = 官网显示名
	//（Seedream 5.0 Flash / Seedream 4.5），按张 ¥0.2/张，与 ArcReel 站点口径一致。
	//
	// ⚠️ 只放行这两个**公开名**：上游档位 id（doubao-seedream-5-0-flash /
	// dola-seedream-4-5）只存在于 adaptor 的 modelSpecs 里，不对外暴露。
	if name == "Seedream 5.0 Flash" || name == "Seedream 4.5" {
		return true
	}
	// TikTok Creative Studio 图片（2026-12-28 上架）：公开名 tk-seedream-4.5，
	// 按张 ¥0.2/张；上游档位 id `tiktok-seedream-4-5` 只存在于 adaptor 的
	// modelSpecs 里，不上广场。
	if name == "tk-seedream-4.5" {
		return true
	}
	// 漫屋 ArcReel 通义万相 wan2.7 免灵感值（relax 慢队列）：图生 / 编辑两个模型共用
	// platformId=tongyiwan，靠素材类型分流两条 DOM 路线（同上游 Wan2_7）。
	// ¥0.30/次，与 ArcReel 站点口径一致；交付预期「通常 3 小时左右出一条」写在
	// models 表 description 里（广场正文）。
	if name == "wan2.7-图生" || name == "wan2.7-编辑" {
		return true
	}
	// 漫屋 ArcReel → Picsart 免费无限档 Wan 3.0（2026-10-24 上架，2026-10-25 改名「特惠」）：
	// platformId=picsart，固定 30 秒、分辨率 480P/720P，按次 ¥2.00/条（480P 用 size 倍率折 ¥1.50）。
	// ⚠️ 与有赞渠道的 `wan-3.0-yz` 是两个商品（上面 `name == "wan-3.0-yz"` 是
	// 精确比较，不会误吃本行；本行也不能写成 `strings.HasPrefix(name, "wan-3.0")`，
	// 那会把有赞那一档（wan-3.0-yz / wan-3.0-pro）也一起放进来）。
	// ⚠️ 改名前的旧名 `wan-3.0-无限` **故意不在这里**：白名单只管广场展示，
	// 不影响调用（见 relay/channel/task/manwu/adaptor.go 的 ModelWan3TeHuiLegacy）。
	if name == "wan-3.0-特惠" {
		return true
	}
	// ⚠️ jimeng-video-reverse 故意**不**上广场：反解定价（¥1.0/次）是占位值，
	// 尚未商务核定。在价格确认前只保证可调用（白名单只管广场展示，不影响调用），
	// 确认后再加这一行，并同步接入教程的模型总览
	//（web/default/src/features/tutorials/content-models.ts 的 MODEL_OVERVIEW_ITEMS）。
	// MiniMax-H3-Context-IR 同理（占位价 ¥1.0/次，官方未公布 Context-IR 价目）。
	return false
}

// GetSupportedEndpointMap 返回全局端点到路径的映射
func GetSupportedEndpointMap() map[string]common.EndpointInfo {
	return supportedEndpointMap
}
