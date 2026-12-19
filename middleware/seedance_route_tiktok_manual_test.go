package middleware

import (
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

// withTiktokManualRoute 把策略整段换成「只开手动改派」，用例结束时还原。
func withTiktokManualRoute(t *testing.T, target string) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
	payload := `{"tiktok_fast_reroute_enabled":true,"tiktok_fast_reroute_target":` + quoted(target) + `}`
	if err := seedanceroute_setting.UpdateFromJSONString(payload); err != nil {
		t.Fatalf("update policy: %v", err)
	}
}

func quoted(value string) string {
	return `"` + value + `"`
}

// 开关关闭时 body 必须逐字节不变（与既有规则的「不启用即零改动」口径一致）。
func TestTiktokFastRerouteDisabledKeepsBodyIdentical(t *testing.T) {
	previous := seedanceroute_setting.Get()
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
	if err := seedanceroute_setting.UpdateFromJSONString(`{"tiktok_fast_reroute_enabled":false}`); err != nil {
		t.Fatalf("update policy: %v", err)
	}

	body := `{"model":"sd-seedance-2.0fast","seconds":"5","ratio":"9:16","input_reference":["https://cdn.example.com/a.png"],"prompt":"a cat"}`
	seen, origin := runRoute(t, body)
	if seen != body {
		t.Fatalf("开关关闭却改写了 body:\n got %s\nwant %s", seen, body)
	}
	if origin != "" {
		t.Fatalf("RouteOriginModel() = %q, want empty", origin)
	}
}

// 后台开关指定 Mini 档：model 换成 sd-seedance-2.0mini、交付参数钉死、
// 计费原点仍是客户请求的 fast 档、秒数由路由层记下（目标 adaptor 口径不同，不能漏）。
func TestTiktokFastRerouteRewritesToMini(t *testing.T) {
	withTiktokManualRoute(t, seedanceroute_setting.TiktokFastRerouteTargetMini)

	rec := runRouteFull(t, `{"model":"sd-seedance-2.0fast","seconds":"5","ratio":"9:16","media":[{"type":"reference_image","url":"https://cdn.example.com/a.png"}],"metadata":{"media":[{"type":"reference_image","url":"https://cdn.example.com/a.png"}]},"prompt":"a cat"}`)
	if rec.originModel != seedanceroute_setting.TiktokFastRerouteSourceModel {
		t.Fatalf("计费原点 = %q, want %q", rec.originModel, seedanceroute_setting.TiktokFastRerouteSourceModel)
	}
	if !rec.hasBillingSec || rec.billingSeconds != 5 {
		t.Fatalf("计费秒数 = %v (present=%v), want 5", rec.billingSeconds, rec.hasBillingSec)
	}
	var decoded map[string]interface{}
	if err := common.Unmarshal([]byte(rec.body), &decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if decoded["model"] != seedanceroute_setting.TiktokFastRerouteTargetMini {
		t.Fatalf("model = %v, want %s", decoded["model"], seedanceroute_setting.TiktokFastRerouteTargetMini)
	}
	if decoded["ratio"] != tiktokFastRerouteDeliveryRatio {
		t.Fatalf("ratio = %v, want %s", decoded["ratio"], tiktokFastRerouteDeliveryRatio)
	}
	if decoded["resolution"] != tiktokFastRerouteDeliveryResolution {
		t.Fatalf("resolution = %v, want %s", decoded["resolution"], tiktokFastRerouteDeliveryResolution)
	}
	images, ok := decoded["input_reference"].([]interface{})
	if !ok || len(images) != 1 {
		t.Fatalf("input_reference = %v, want 1 张（参考图必须抬到目标 adaptor 的读口）", decoded["input_reference"])
	}
	if _, present := decoded["metadata"]; present {
		t.Fatalf("metadata 应整块剥掉，避免同一张图投两次")
	}
}

// 请求级 route_target 优先于后台开关的默认目标（逐单覆盖）。
func TestTiktokFastRerouteRequestOverridesDefaultTarget(t *testing.T) {
	withTiktokManualRoute(t, seedanceroute_setting.TiktokFastRerouteTargetMini)

	seen, origin := runRoute(t, `{"model":"sd-seedance-2.0fast","seconds":"6","metadata":{"route_target":"sd-seedance-2.0"},"input_reference":["https://cdn.example.com/a.png"],"prompt":"a cat"}`)
	if origin != seedanceroute_setting.TiktokFastRerouteSourceModel {
		t.Fatalf("计费原点 = %q, want %q", origin, seedanceroute_setting.TiktokFastRerouteSourceModel)
	}
	var decoded map[string]interface{}
	if err := common.Unmarshal([]byte(seen), &decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if decoded["model"] != seedanceroute_setting.TiktokFastRerouteTargetStandard {
		t.Fatalf("model = %v, want %s（请求级参数应覆盖开关默认）", decoded["model"], seedanceroute_setting.TiktokFastRerouteTargetStandard)
	}
}

// 非法 route_target 回落开关默认值，不把乱写的模型名发给上游。
func TestTiktokFastRerouteIgnoresUnknownRequestTarget(t *testing.T) {
	withTiktokManualRoute(t, seedanceroute_setting.TiktokFastRerouteTargetStandard)

	seen, _ := runRoute(t, `{"model":"sd-seedance-2.0fast","seconds":"6","metadata":{"route_target":"gpt-4o"},"prompt":"a cat"}`)
	var decoded map[string]interface{}
	if err := common.Unmarshal([]byte(seen), &decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if decoded["model"] != seedanceroute_setting.TiktokFastRerouteTargetStandard {
		t.Fatalf("model = %v, want %s（非法请求值应回落开关默认）", decoded["model"], seedanceroute_setting.TiktokFastRerouteTargetStandard)
	}
}

// 越界时长不改派：目标档 4–15 秒，路由层不做吸附。
func TestTiktokFastRerouteSkipsOutOfRangeSeconds(t *testing.T) {
	withTiktokManualRoute(t, seedanceroute_setting.TiktokFastRerouteTargetMini)

	body := `{"model":"sd-seedance-2.0fast","seconds":"30","prompt":"a cat"}`
	seen, origin := runRoute(t, body)
	if seen != body {
		t.Fatalf("越界时长不该改派，body 却被改了：%s", seen)
	}
	if origin != "" {
		t.Fatalf("RouteOriginModel() = %q, want empty", origin)
	}
}

// 带参考视频/音频不改派：目标档只接参考图，改派等于静默丢素材。
func TestTiktokFastRerouteSkipsReferenceVideo(t *testing.T) {
	withTiktokManualRoute(t, seedanceroute_setting.TiktokFastRerouteTargetMini)

	body := `{"model":"sd-seedance-2.0fast","seconds":"5","videos":["https://cdn.example.com/a.mp4"],"prompt":"a cat"}`
	seen, origin := runRoute(t, body)
	if seen != body || origin != "" {
		t.Fatalf("带参考视频不该改派：body=%s origin=%q", seen, origin)
	}
}

// 目标模型在当前分组没有渠道时不改派（改派过去只会立刻失败）。
func TestTiktokFastRerouteSkipsWhenTargetHasNoChannel(t *testing.T) {
	withTiktokManualRoute(t, seedanceroute_setting.TiktokFastRerouteTargetMini)
	stubChannelAvailable(t, false)

	body := `{"model":"sd-seedance-2.0fast","seconds":"5","prompt":"a cat"}`
	seen, origin := runRouteRaw(t, body)
	if seen != body || origin != "" {
		t.Fatalf("目标无渠道不该改派：body=%s origin=%q", seen, origin)
	}
}

// 参考图超过 9 张不改派（TikTok 与 Mini 的上限都是 9）。
func TestTiktokFastRerouteSkipsTooManyImages(t *testing.T) {
	withTiktokManualRoute(t, seedanceroute_setting.TiktokFastRerouteTargetMini)

	images := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		images = append(images, `"https://cdn.example.com/a`+strconv.Itoa(i)+`.png"`)
	}
	body := `{"model":"sd-seedance-2.0fast","seconds":"5","input_reference":[` +
		strings.Join(images, ",") + `],"prompt":"a cat"}`
	seen, origin := runRoute(t, body)
	if seen != body || origin != "" {
		t.Fatalf("超过 9 张参考图不该改派：body=%s origin=%q", seen, origin)
	}
}
