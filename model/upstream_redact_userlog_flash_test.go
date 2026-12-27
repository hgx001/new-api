package model

// 客户可见日志里的档位名 flash 无条件过滤（2026-12-05 老板口径）。
//
// 与 RedactUpstreamText 内 flash 规则的区别：
//   - 即时接口文案（提交响应 / 任务详情 fail_reason）里，客户买的模型名本身
//     含 flash 时**保留** —— 客户看到自己刚买的名字被改，会以为系统换了模型；
//   - 用户日志出口（formatUserLogs）**一律摘掉** —— 日志是事后可导出、可截图的
//     记录，留下 flash 就等于把「对外名 A、实际跑 flash」这条内部链路写死。
//
// 触发场景：T3-seedance-2.5-flash 已作为内部档位在售/被改派，客户在日志里
// 看到 flash 字样即可反推真实执行档位。

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRedactUserLogFlash_无条件摘除 覆盖带数字与裸词两种写法，且不要求 modelName。
func TestRedactUserLogFlash_无条件摘除(t *testing.T) {
	cases := []struct{ in, want string }{
		{"T3-seedance-2.5-flash 参考图数量超限", "T3-seedance-2.5 参考图数量超限"},
		{"seedance_2.5_flash 参考图数量超限", "seedance_2.5 参考图数量超限"},
		// 2026-12-19：seedance-2.6-m3 实际执行上游 seedance-2.6-flash-m3，
		// 客户买的名字不带 flash，日志里的档位词必须同样摘掉。
		{"seedance-2.6-flash-m3 参考图数量超限", "seedance-2.6-m3 参考图数量超限"},
		{"Seedance 2.6 Flash 不支持该比例", "Seedance 2.6 不支持该比例"},
		{"Seedance 2.6flash 不支持该比例", "Seedance 2.6 不支持该比例"},
		{"Seedream 5.0 Flash 不支持该比例", "Seedream 5.0 不支持该比例"},
		{"Seedance Flash 不支持参考视频", "Seedance 不支持参考视频"},
		// 市场词不误伤：没有后置词边界
		{"flashy 与 flashback 不是档位名", "flashy 与 flashback 不是档位名"},
		// 空串原样
		{"", ""},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, RedactUserLogFlash(tc.in), "in=%q", tc.in)
	}
}

// TestFormatUserLogs_买flash档的客户日志里也不出现flash 端到端守 formatUserLogs。
//
// 同时断言可操作信息一个字不少：客户还得知道「错在哪、怎么改」。
func TestFormatUserLogs_买flash档的客户日志里也不出现flash(t *testing.T) {
	logs := []*Log{
		{
			Type:      LogTypeError,
			ModelName: "T3-seedance-2.5-flash",
			Content:   `status_code=400, {"error":{"message":"T3-seedance-2.5-flash 参考图最多 10 张，请删减后重试"}}`,
			Other:     `{"reason":"T3-seedance-2.5-flash 参考图超限，已退款","status_code":400}`,
		},
	}

	formatUserLogs(logs, 0)

	assert.NotContains(t, strings.ToLower(logs[0].Content), "flash",
		"日志正文里不能留 flash —— 客户能据此反推真实执行档位")
	assert.Contains(t, logs[0].Content, "参考图最多 10 张", "拒绝原因必须保留")
	assert.Contains(t, logs[0].Content, "status_code=400", "状态码必须保留")
	assert.Contains(t, logs[0].Content, "T3-seedance-2.5", "模型名主体保留，只摘档位词")

	var other map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(logs[0].Other), &other),
		"Other 必须仍是合法 JSON")
	reason, _ := other["reason"].(string)
	assert.NotContains(t, strings.ToLower(reason), "flash",
		"Other.reason 是退款说明，同样不能留档位名")
	assert.Contains(t, reason, "参考图超限，已退款", "退款原因要保留")
	assert.Equal(t, float64(400), other["status_code"], "非文案字段不能被改动")
}

// TestRedactUpstreamText_即时文案仍保留客户自己的flash档名 反向守卫。
//
// 这次只改日志出口，不能顺手把即时接口文案也改坏：客户买 Seedream 5.0 Flash
// 时，提交报错里必须仍是他买的名字。
func TestRedactUpstreamText_即时文案仍保留客户自己的flash档名(t *testing.T) {
	const (
		model = "Seedream 5.0 Flash"
		text  = "Seedream 5.0 Flash 不支持该比例"
	)
	assert.Equal(t, text, RedactUpstreamText(text, model),
		"即时接口文案不归 RedactUserLogFlash 管，客户自己买的名字必须原样")
}

// 2026-12-19：seedance-2.6-m3 对外名不含 flash，但上游真实商品名是
// seedance-2.6-flash-m3 —— 提交失败/任务失败这些**即时接口文案**同样要摘掉档位词。
func TestRedactUpstreamText_Seedance26FlashHidden(t *testing.T) {
	cases := []string{
		"seedance-2.6-flash-m3 不支持该分辨率",
		"Seedance 2.6 Flash 参考视频数量超限",
		"Seedance 2.6flash 提示词过长",
	}
	for _, in := range cases {
		got := RedactUpstreamText(in, "seedance-2.6-m3")
		assert.NotContains(t, strings.ToLower(got), "flash", "in=%q", in)
		assert.Contains(t, got, "2.6", "版本号必须保留，不能把 2.6 改写成 2.5 或删掉")
	}
}

// 2026-12-20：z-seedance-2.6 对外名去 flash（上游真实 ID 2026-12-23 起为
// o-seedance-2.6-flash，旧 z-seedance-2.6-flash 已下架）——
// 即时接口报错与用户日志里带 flash 的模型名 / 档位名都要摘掉。
func TestRedactUpstreamText_ZSeedance26FlashHidden(t *testing.T) {
	for _, in := range []string{
		"o-seedance-2.6-flash 不支持该分辨率",
		"o-seedance-2.6-flash 参考视频数量超限",
		"z-seedance-2.6-flash 不支持该分辨率",
		"Seedance 2.6 Flash 不支持该比例",
	} {
		got := RedactUpstreamText(in, "z-seedance-2.6")
		assert.NotContains(t, strings.ToLower(got), "flash", "in=%q", in)
		assert.Contains(t, got, "2.6", "版本号必须保留")
	}
	assert.NotContains(t, strings.ToLower(RedactUserLogFlash("o-seedance-2.6-flash 生成失败")), "flash")
}

// 2026-12-27：PRISM 链对外改名 minimax_h3，上游工作流 ID minimax_h3_prism
// 不能再出现在对客文案里。
func TestRedactUpstreamVendor_MinimaxH3PrismWorkflowHidden(t *testing.T) {
	in := "upstream workflow minimax_h3_prism failed"
	out := RedactUpstreamVendor(in)
	if strings.Contains(out, "minimax_h3_prism") {
		t.Fatalf("上游工作流名必须摘除: %q", out)
	}
	if !strings.Contains(out, "上游") {
		t.Fatalf("应替换为中性词「上游」: %q", out)
	}
}
