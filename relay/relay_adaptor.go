package relay

import (
	"strconv"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/advancedcustom"
	"github.com/QuantumNous/new-api/relay/channel/ali"
	"github.com/QuantumNous/new-api/relay/channel/aws"
	"github.com/QuantumNous/new-api/relay/channel/baidu"
	"github.com/QuantumNous/new-api/relay/channel/baidu_v2"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/cloudflare"
	"github.com/QuantumNous/new-api/relay/channel/codex"
	"github.com/QuantumNous/new-api/relay/channel/cohere"
	"github.com/QuantumNous/new-api/relay/channel/coze"
	"github.com/QuantumNous/new-api/relay/channel/deepseek"
	"github.com/QuantumNous/new-api/relay/channel/dify"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	"github.com/QuantumNous/new-api/relay/channel/jimeng"
	"github.com/QuantumNous/new-api/relay/channel/jina"
	"github.com/QuantumNous/new-api/relay/channel/minimax"
	"github.com/QuantumNous/new-api/relay/channel/mistral"
	"github.com/QuantumNous/new-api/relay/channel/mokaai"
	"github.com/QuantumNous/new-api/relay/channel/moonshot"
	"github.com/QuantumNous/new-api/relay/channel/ollama"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	"github.com/QuantumNous/new-api/relay/channel/palm"
	"github.com/QuantumNous/new-api/relay/channel/perplexity"
	"github.com/QuantumNous/new-api/relay/channel/replicate"
	"github.com/QuantumNous/new-api/relay/channel/siliconflow"
	"github.com/QuantumNous/new-api/relay/channel/submodel"
	taskali "github.com/QuantumNous/new-api/relay/channel/task/ali"
	"github.com/QuantumNous/new-api/relay/channel/task/apoul"
	taskautodl "github.com/QuantumNous/new-api/relay/channel/task/autodl"
	taskdashscope "github.com/QuantumNous/new-api/relay/channel/task/dashscope"
	taskdoubao "github.com/QuantumNous/new-api/relay/channel/task/doubao"
	"github.com/QuantumNous/new-api/relay/channel/task/erchun"
	taskGemini "github.com/QuantumNous/new-api/relay/channel/task/gemini"
	"github.com/QuantumNous/new-api/relay/channel/task/hailuo"
	taskjimeng "github.com/QuantumNous/new-api/relay/channel/task/jimeng"
	"github.com/QuantumNous/new-api/relay/channel/task/kemeitv"
	"github.com/QuantumNous/new-api/relay/channel/task/kling"
	"github.com/QuantumNous/new-api/relay/channel/task/manwu"
	taskmegabyai "github.com/QuantumNous/new-api/relay/channel/task/megabyai"
	"github.com/QuantumNous/new-api/relay/channel/task/miliapi"
	"github.com/QuantumNous/new-api/relay/channel/task/sanyuan"
	"github.com/QuantumNous/new-api/relay/channel/task/seeta"
	tasksora "github.com/QuantumNous/new-api/relay/channel/task/sora"
	"github.com/QuantumNous/new-api/relay/channel/task/suno"
	taskvertex "github.com/QuantumNous/new-api/relay/channel/task/vertex"
	taskVidu "github.com/QuantumNous/new-api/relay/channel/task/vidu"
	taskwan3 "github.com/QuantumNous/new-api/relay/channel/task/wan3"
	"github.com/QuantumNous/new-api/relay/channel/task/xinbiapi"
	taskyoukou "github.com/QuantumNous/new-api/relay/channel/task/youkou"
	taskyouzanwan3 "github.com/QuantumNous/new-api/relay/channel/task/youzanwan3"
	"github.com/QuantumNous/new-api/relay/channel/task/yuanmeng"
	"github.com/QuantumNous/new-api/relay/channel/tencent"
	"github.com/QuantumNous/new-api/relay/channel/vertex"
	"github.com/QuantumNous/new-api/relay/channel/volcengine"
	"github.com/QuantumNous/new-api/relay/channel/xai"
	"github.com/QuantumNous/new-api/relay/channel/xunfei"
	"github.com/QuantumNous/new-api/relay/channel/zhipu_4v"
	"github.com/gin-gonic/gin"
)

// 把成片超分能力注入 manwu（2026-11-14）。
//
// 为什么在这一层装配：超分实现住在 wan3 包，而 wan3 **已经 import manwu**
// （media_relocate.go 复用素材转存），manwu 反向 import 会成环。
// 本包同时 import 两者，是天然的 composition root —— 依赖方向显式、可搜可查，
// 不用 init 隐式注册表（那会让「谁注册的」在代码里找不到）。
//
// 用于：规则五降级到 CapCut（cp-seedance-2.5flash）时的 480p → 720P 交付超分。
func init() {
	manwu.SetSuperResolutionHooks(taskwan3.SubmitSuperResolution, taskwan3.PollSuperResolution)
}

func GetAdaptor(apiType int) channel.Adaptor {
	switch apiType {
	case constant.APITypeAli:
		return &ali.Adaptor{}
	case constant.APITypeAnthropic:
		return &claude.Adaptor{}
	case constant.APITypeBaidu:
		return &baidu.Adaptor{}
	case constant.APITypeGemini:
		return &gemini.Adaptor{}
	case constant.APITypeOpenAI:
		return &openai.Adaptor{}
	case constant.APITypePaLM:
		return &palm.Adaptor{}
	case constant.APITypeTencent:
		return &tencent.Adaptor{}
	case constant.APITypeXunfei:
		return &xunfei.Adaptor{}
	case constant.APITypeZhipuV4:
		return &zhipu_4v.Adaptor{}
	case constant.APITypeOllama:
		return &ollama.Adaptor{}
	case constant.APITypePerplexity:
		return &perplexity.Adaptor{}
	case constant.APITypeAws:
		return &aws.Adaptor{}
	case constant.APITypeCohere:
		return &cohere.Adaptor{}
	case constant.APITypeDify:
		return &dify.Adaptor{}
	case constant.APITypeJina:
		return &jina.Adaptor{}
	case constant.APITypeCloudflare:
		return &cloudflare.Adaptor{}
	case constant.APITypeSiliconFlow:
		return &siliconflow.Adaptor{}
	case constant.APITypeVertexAi:
		return &vertex.Adaptor{}
	case constant.APITypeMistral:
		return &mistral.Adaptor{}
	case constant.APITypeDeepSeek:
		return &deepseek.Adaptor{}
	case constant.APITypeMokaAI:
		return &mokaai.Adaptor{}
	case constant.APITypeVolcEngine:
		return &volcengine.Adaptor{}
	case constant.APITypeBaiduV2:
		return &baidu_v2.Adaptor{}
	case constant.APITypeOpenRouter:
		return &openai.Adaptor{}
	case constant.APITypeXinference:
		return &openai.Adaptor{}
	case constant.APITypeXai:
		return &xai.Adaptor{}
	case constant.APITypeCoze:
		return &coze.Adaptor{}
	case constant.APITypeJimeng:
		return &jimeng.Adaptor{}
	case constant.APITypeMoonshot:
		return &moonshot.Adaptor{} // Moonshot uses Claude API
	case constant.APITypeSubmodel:
		return &submodel.Adaptor{}
	case constant.APITypeMiniMax:
		return &minimax.Adaptor{}
	case constant.APITypeReplicate:
		return &replicate.Adaptor{}
	case constant.APITypeCodex:
		return &codex.Adaptor{}
	case constant.APITypeAdvancedCustom:
		return &advancedcustom.Adaptor{}
	}
	return nil
}

func GetTaskPlatform(c *gin.Context) constant.TaskPlatform {
	channelType := c.GetInt("channel_type")
	if channelType > 0 {
		return constant.TaskPlatform(strconv.Itoa(channelType))
	}
	return constant.TaskPlatform(c.GetString("platform"))
}

func GetTaskAdaptor(platform constant.TaskPlatform) channel.TaskAdaptor {
	switch platform {
	//case constant.APITypeAIProxyLibrary:
	//	return &aiproxy.Adaptor{}
	case constant.TaskPlatformSuno:
		return &suno.TaskAdaptor{}
	}
	if channelType, err := strconv.ParseInt(string(platform), 10, 64); err == nil {
		switch channelType {
		case constant.ChannelTypeAli:
			return &taskali.TaskAdaptor{}
		case constant.ChannelTypeKling:
			return &kling.TaskAdaptor{}
		case constant.ChannelTypeJimeng:
			return &taskjimeng.TaskAdaptor{}
		case constant.ChannelTypeVertexAi:
			return &taskvertex.TaskAdaptor{}
		case constant.ChannelTypeVidu:
			return &taskVidu.TaskAdaptor{}
		case constant.ChannelTypeDoubaoVideo, constant.ChannelTypeVolcEngine:
			return &taskdoubao.TaskAdaptor{}
		case constant.ChannelTypeSora, constant.ChannelTypeOpenAI:
			return &tasksora.TaskAdaptor{}
		case constant.ChannelTypeGemini:
			return &taskGemini.TaskAdaptor{}
		case constant.ChannelTypeMiniMax:
			return &hailuo.TaskAdaptor{}
		case constant.ChannelTypeYoukou:
			return &taskyoukou.TaskAdaptor{}
		case constant.ChannelTypeWan3:
			return &taskwan3.TaskAdaptor{}
		case constant.ChannelTypeAutoDL:
			return &taskautodl.TaskAdaptor{}
		case constant.ChannelTypeDashScope:
			return &taskdashscope.TaskAdaptor{}
		case constant.ChannelTypeYouzanWan3:
			return &taskyouzanwan3.TaskAdaptor{}
		case constant.ChannelTypeManwu:
			return &manwu.TaskAdaptor{}
		case constant.ChannelTypeErchun:
			return &erchun.TaskAdaptor{}
		case constant.ChannelTypeSanyuan:
			return &sanyuan.TaskAdaptor{}
		case constant.ChannelTypeXinbi:
			return &xinbiapi.TaskAdaptor{}
		case constant.ChannelTypeYuanmeng:
			return &yuanmeng.TaskAdaptor{}
		case constant.ChannelTypeSeeta:
			return &seeta.TaskAdaptor{}
		case constant.ChannelTypeKemeitv:
			return &kemeitv.TaskAdaptor{}
		// 米粒 API（miliapi.com）2026-12-03 接入：OpenAI 兼容视频协议，
		// 提交 POST /v1/videos（files[] 携带素材、必需 Idempotency-Key），
		// 轮询 GET /v1/videos/{id}，取片 GET /v1/videos/{id}/content。
		case constant.ChannelTypeMiliAPI:
			return &miliapi.TaskAdaptor{}
		case constant.ChannelTypeApoul:
			return &apoul.TaskAdaptor{}
		// 2026-11-23 重新接入：MegaAI（newapi.megabyai.cc）2026-11-10 曾因
		// 「广场零卡片」退役，现重新上架 T3-seedance-2.5，注册分支同步恢复。
		// 协议：POST {base}/v1/videos 提交、GET /v1/videos/{id} 轮询。
		case constant.ChannelTypeMegaAI:
			return &taskmegabyai.TaskAdaptor{}
		}
	}
	return nil
}
