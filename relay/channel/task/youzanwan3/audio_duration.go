package youzanwan3

import (
	"context"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

// refAudioSecondsContextKey 记录本次请求探测到的参考音频总秒数。
//
// ⚠️ 与参考视频不同：**参考音频不参与计费加价**。
// 计费秒数 = 生成秒数 + 参考视频总秒数（见 video_duration.go 与上游 usage.duration），
// 音频只是「给谁配音」的素材，不额外收钱。所以这里**不写**计费用的秒数，
// 只把「实测总时长」记下来供日志与错误文案使用。
const refAudioSecondsContextKey = "youzanwan3_ref_audio_seconds"

// setReferenceAudioSeconds 探测所有 reference_audio 素材的时长，累加后校验上限。
//
// 与 setReferenceVideoSeconds 的三处差别：
//  1. **不写计费用的秒数**——音频不参与加价，只记实测值供日志用；
//  2. **上限是累计值**——上游约束是「总时长 ≤15 秒」，不是「每条各 15 秒」；
//  3. **探测失败放行**——与视频那条相反（视频的探测结果参与计费，测不出来
//     就无法算钱，只能 fail-loud；音频不参与计费，测不出来可以先放过）。
func (a *TaskAdaptor) setReferenceAudioSeconds(c *gin.Context, media []relaycommon.TaskMedia) error {
	urls := make([]string, 0, len(media))
	for _, item := range media {
		if item.Type == "reference_audio" {
			urls = append(urls, item.URL)
		}
	}
	if len(urls) == 0 {
		return nil
	}

	client, err := getHTTPClient(a.proxy)
	if err != nil {
		return errors.Wrap(err, "new http client failed")
	}
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}

	// 上限口径按模型分：标准版系是 15 秒；MAGI-2 是 30 秒（上游文档「单段 2–30 秒，
	// 累计最多 30 秒」）。套 15 秒会把上游接受的素材本地 400 掉。
	audioLimit := float64(maxTotalReferenceAudioSeconds)
	audioItemLimit := 0.0
	if c != nil {
		if taskReq, err := relaycommon.GetTaskRequest(c); err == nil && isMagi2Model(taskReq.Model) {
			audioLimit = float64(magi2MaxReferenceSeconds)
		}
		// kivo：参考音频累计 ≤30 秒（同上游 -plus / -wx 线路口径）。
		if taskReq, err := relaycommon.GetTaskRequest(c); err == nil && isKivoModel(taskReq.Model) {
			audioLimit = float64(kivoMaxReferenceSeconds)
		}
		// z-seedance-2.6-flash：同 Kivo SD 家族（profile kivo_seedance26_flash），
		// 上游目录没写音频时长上限 → 沿用 kivo 的 30 秒保守收口（15 秒会把上游
		// 接受的 16–30 秒音频本地 400）。
		if taskReq, err := relaycommon.GetTaskRequest(c); err == nil && isZSeedance26FlashModel(taskReq.Model) {
			audioLimit = float64(kivoMaxReferenceSeconds)
		}
		// happywan：参考音频不参与计费，上游专节也没给音频时长口径；
		// 沿用同类线路的 30 秒保守收口。
		// ⚠️ happywan-orbi（2026-12-18）：文档明写「每段音频不超过 10 秒」、
		// 最多 10 段（合计上限 100 秒），套 30 秒会把上游接受的 4~10 段音频本地 400。
		if taskReq, err := relaycommon.GetTaskRequest(c); err == nil && isHappyWanModel(taskReq.Model) {
			audioLimit = float64(happyWanMaxReferenceAudioSeconds)
			if isHappyWanOrbiModel(taskReq.Model) {
				audioLimit = float64(happyWanOrbiMaxReferenceAudioSeconds)
				audioItemLimit = float64(happyWanOrbiMaxReferenceAudioItemSeconds)
			}
		}
	}
	unmeasured, enforceErr := taskcommon.EnforceReferenceAudioMaxSecondsPerItem(
		ctx, urls, audioLimit, audioItemLimit, client)
	if enforceErr != nil {
		// 只有「实测超限」才是素材超限；其余（地址为空等）是参数/探测问题。
		// 两类错误的文案归属不同：超限要原样透传给客户看，
		// 其它保留技术信息便于运维定位。
		var limitErr *taskcommon.ReferenceAudioLimitError
		if errors.As(enforceErr, &limitErr) {
			return newReferenceLimitError("%s", limitErr.Error())
		}
		return enforceErr
	}
	if len(unmeasured) > 0 {
		// 探测不到的素材记日志但放行：客户的地址可能只对上游可达
		// （IP 白名单、私有签名），我们抓不到不代表它超长。
		logger.LogWarn(ctx, fmt.Sprintf(
			"youzanwan3: 未能探测参考音频时长，已放行: %s", strings.Join(unmeasured, ", ")))
	}
	return nil
}
