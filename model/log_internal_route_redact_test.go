package model

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ════════════════════════════════════════════════════════════════════════════
// 内部改派线路痕迹的隐藏与脱敏 —— 回归守卫
// ════════════════════════════════════════════════════════════════════════════
//
// 生产实测的原始记录（logs.id=37804）：
//
//	token_id=144「本地开发-local」  channel_id=20 漫屋ArcReel
//	model_name=T3-seedance-2.5-flash  type=6 异步任务退款
//	other.reason = "T3 线路生成失败：提示词包含受限内容：请修改提示词后重试。
//	                请检查上传的素材和引用的格式符合标准。"
//
// 这条记录暴露了三样内部信息：
//  1. 线路代号「T3 线路」—— 内部调度策略
//  2. 渠道号 #20「漫屋 ArcReel」—— 真实货源
//  3. 令牌名「本地开发-local」—— 内部开发痕迹
//
// 本文件锁三件事：
//  ① 文案里的线路代号必须被换成中性表述，且**不能**误伤客户自己的模型名
//  ② 内部令牌下的内部线路记录必须从列表里消失
//  ③ 真实客户单（同样的模型名、非内部令牌）必须一条不少地保留

// TestRedactInternalRouteShell_线路代号换成中性表述 覆盖所有已知外壳形态。
func TestRedactInternalRouteShell_线路代号换成中性表述(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		notHas  []string
		mustHas []string
	}{
		{
			name:    "T3 线路外壳（生产真实文案）",
			in:      "T3 线路生成失败：提示词包含受限内容：请修改提示词后重试。",
			notHas:  []string{"T3 线路", "T3"},
			mustHas: []string{"生成失败", "提示词包含受限内容"},
		},
		{
			name:    "改派线路外壳（生产真实文案，真实客户单里出现过）",
			in:      "改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR",
			notHas:  []string{"改派线路"},
			mustHas: []string{"产物物化失败"},
		},
		{
			name:    "原线路外壳",
			in:      "原线路确认未受理，未产生上游任务，预扣已释放",
			notHas:  []string{"原线路"},
			mustHas: []string{"未产生上游任务"},
		},
		{
			name:    "kivo 线路外壳",
			in:      "kivo 线路提交失败：参考图上传失败: HTTP 502 Bad Gateway",
			notHas:  []string{"kivo"},
			mustHas: []string{"提交失败"},
		},
		{
			name:    "T5 线路外壳",
			in:      "T5 线路生成失败：参考图片上传失败（HTTP 500），请稍后重试。",
			notHas:  []string{"T5"},
			mustHas: []string{"生成失败"},
		},
		{
			name:    "旧代号班车（历史日志里仍有）",
			in:      "班车生成失败：参考图片上传失败（HTTP 500），请稍后重试。",
			notHas:  []string{"班车"},
			mustHas: []string{"生成失败"},
		},
		{
			name:    "T3 flash 线路外壳（2026-12-05 改名前的形态）",
			in:      "T3 flash 线路提交失败：参数非法",
			notHas:  []string{"T3"},
			mustHas: []string{"提交失败"},
		},
		{
			name:    "裸露的线路模型名 + 失败外壳",
			in:      "T3-seedance-2.5-flash 生成失败：提示词含受限内容",
			notHas:  []string{"T3-seedance-2.5-flash"},
			mustHas: []string{"生成失败", "提示词含受限内容"},
		},
		{
			name:    "裸露的 kivo 模型名 + 失败外壳",
			in:      "seedance-2.5-kivo 提交失败：素材超限",
			notHas:  []string{"seedance-2.5-kivo"},
			mustHas: []string{"提交失败", "素材超限"},
		},
		{
			// 2026-12-18 生产真实文案（任务 5170 / 请求 20261218100754…）：
			// 路由把 2.5 特惠纯文生视频改派到自营 fast 档，Worker 拒绝时把
			// 目标档位的内部展示名写进了 user_message。
			name: "档位展示名（路由目标档）",
			in: "该模型档位（tiktok-视频模型-fast）只在「参考图转视频」下开放，必须加至少 1 张参考图；" +
				"纯文生视频（0 图）请改用 视频模型 标准档。任务未提交",
			notHas:  []string{"tiktok-视频模型-fast", "fast"},
			mustHas: []string{"只在「参考图转视频」下开放", "至少 1 张参考图", "任务未提交"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactInternalRouteShell(tc.in)
			for _, bad := range tc.notHas {
				assert.NotContains(t, got, bad,
					"内部线路代号 %q 不能出现在客户可见文案里（原文：%q）", bad, tc.in)
			}
			for _, want := range tc.mustHas {
				assert.Contains(t, got, want,
					"客户需要知道的信息 %q 不能被脱敏丢掉（原文：%q）", want, tc.in)
			}
		})
	}
}

// TestRedactInternalRouteShell_不误伤客户自己的模型名 反向守卫。
//
// 这是最危险的方向：T3-seedance-2.5-flash 等名字**同时是客户请求的源
// 模型名**（生产上 189 条里 138 条是真实客户单）。如果脱敏函数见名就摘，
// 客户的日志正文里会凭空少掉自己下单的模型名 —— 那是比"多露一行文案"
// 严重得多的错误。
func TestRedactInternalRouteShell_不误伤客户自己的模型名(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"纯模型名", "T3-seedance-2.5-flash"},
		{"模型名出现在成功日志里", "操作 generate，模型 T3-seedance-2.5-flash 扣费 ¥4.80"},
		{"模型名 + 规格描述", "T3-seedance-2.5-flash 720p 30秒 参考图10张"},
		{"模型名 + 计费说明", "seedance-2.5-kivo 按秒计费 12.00 秒"},
		{"T5 模型名单独出现", "T5-seedance-2.5"},
		{"含 kivo 的普通句子", "客户备注：这条 kivo 线路很快"},
		{"含班车的普通句子", "班车到站了"},
		{"空串", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactInternalRouteShell(tc.in)
			assert.Equal(t, tc.in, got,
				"不含失败外壳的文案不能被改动 —— 客户的模型名必须原样保留")
		})
	}
}

// TestFormatUserLogs_退款原因里的线路代号被摘掉 端到端守客户日志出口。
//
// 用生产真实形状的日志（logs.id=37804 的 other 结构），断言：
//   - other.reason 里不再有「T3 线路」
//   - 客户仍然知道失败原因（提示词含受限内容）
//   - Other 仍是合法 JSON
func TestFormatUserLogs_退款原因里的线路代号被摘掉(t *testing.T) {
	logs := []*Log{
		{
			Type:      LogTypeRefund,
			ModelName: "T3-seedance-2.5-flash",
			ChannelId: 20,
			Other: `{"group_ratio":1,"model_price":0.6575342465753424,` +
				`"reason":"T3 线路生成失败：提示词包含受限内容：请修改提示词后重试。",` +
				`"route_target_model":"seedance-2-5","task_id":"task_e5T25ABuoEPknNP7DlIHjDnOPxhdMpKM"}`,
		},
	}

	formatUserLogs(logs, 0)

	var other map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(logs[0].Other), &other),
		"Other 必须仍是合法 JSON")
	reason, _ := other["reason"].(string)

	assert.NotContains(t, reason, "T3 线路",
		"退款原因里的内部线路代号必须摘掉")
	assert.Contains(t, reason, "提示词包含受限内容",
		"客户被退款，得知道为什么 —— 失败原因必须保留")
	assert.Contains(t, reason, "生成失败",
		"失败语义必须保留")

	// 渠道痕迹照旧由既有防线清掉（route_target_model 是改派目标模型）
	_, exists := other["route_target_model"]
	assert.False(t, exists, "route_target_model 仍必须删掉")
	assert.Equal(t, 0, logs[0].ChannelId, "渠道编号必须精确置 0")
}

// TestFormatUserLogs_日志正文里的线路代号被摘掉 守 Content 出口。
func TestFormatUserLogs_日志正文里的线路代号被摘掉(t *testing.T) {
	logs := []*Log{
		{
			Type:      LogTypeError,
			ModelName: "seedance2.5-特惠",
			Content:   "T3 线路生成失败：提示词包含受限内容：请修改提示词后重试。",
		},
	}

	formatUserLogs(logs, 0)

	assert.NotContains(t, logs[0].Content, "T3 线路",
		"日志正文里的内部线路代号必须摘掉")
	assert.Contains(t, logs[0].Content, "提示词包含受限内容",
		"失败原因必须保留")
}

// TestInternalRouteLogFilter_内部记录被隐藏客户记录一条不少 守记录级过滤。
//
// 这是本轮改动的**核心正确性断言**。生产实测：
//   - token 144「本地开发-local」（admin 自用）下有 T3 记录 → 必须隐藏
//   - token 188「arcreel」（真实客户）下有 T3 记录 → 必须保留
//
// 如果实现退化成「按模型名过滤」，第二条就会红 —— 那正是把 138 条客户
// 账目藏掉的致命错误。
func TestInternalRouteLogFilter_内部记录被隐藏客户记录一条不少(t *testing.T) {
	// 建一个管理员账号 + 一个内部令牌 + 一个普通客户账号 + 客户令牌。
	//
	// ⚠️ 管理员账号必须在**判断过滤是否生效之前**建好：过滤依赖
	// users.role >= 10 这张表，账号不存在时过滤会静默不生效。
	admin := User{Username: "zzq_admin_filter", Password: "x", Role: 10, Status: 1,
		AffCode: "zzqf1"}
	require.NoError(t, DB.Create(&admin).Error)
	internalToken := Token{UserId: admin.Id, Key: "zzq_internal_filter_key", Name: "zzq-internal-dev", Status: 1}
	require.NoError(t, DB.Create(&internalToken).Error)

	customer := User{Username: "zzq_customer_filter", Password: "x", Role: 1, Status: 1,
		AffCode: "zzqf2"}
	require.NoError(t, DB.Create(&customer).Error)
	customerToken := Token{UserId: customer.Id, Key: "zzq_customer_filter_key", Name: "zzq-customer", Status: 1}
	require.NoError(t, DB.Create(&customerToken).Error)

	require.True(t, internalRouteLogFilterActive(),
		"管理员账号已建好，过滤必须生效")

	rows := []Log{
		// 内部令牌 + 内部线路模型 → 应被隐藏
		{UserId: admin.Id, Username: admin.Username, TokenId: internalToken.Id,
			TokenName: internalToken.Name, Type: LogTypeRefund,
			ModelName: "T3-seedance-2.5-flash", Quota: 328767},
		// 内部令牌 + 内部线路模型（另一条线路）→ 应被隐藏
		{UserId: admin.Id, Username: admin.Username, TokenId: internalToken.Id,
			TokenName: internalToken.Name, Type: LogTypeRefund,
			ModelName: "seedance-2.5-kivo", Quota: 100},
		// 内部令牌 + 普通模型 → 保留（不是线路记录）
		{UserId: admin.Id, Username: admin.Username, TokenId: internalToken.Id,
			TokenName: internalToken.Name, Type: LogTypeConsume,
			ModelName: "seedance2.5-特惠", Quota: 200},
		// 客户令牌 + 内部线路模型 → 必须保留（客户自己下的单！）
		{UserId: customer.Id, Username: customer.Username, TokenId: customerToken.Id,
			TokenName: customerToken.Name, Type: LogTypeConsume,
			ModelName: "T3-seedance-2.5-flash", Quota: 328767},
		// 客户令牌 + 另一条线路 → 必须保留
		{UserId: customer.Id, Username: customer.Username, TokenId: customerToken.Id,
			TokenName: customerToken.Name, Type: LogTypeConsume,
			ModelName: "seedance-2.5-kivo", Quota: 500},
	}
	for i := range rows {
		require.NoError(t, DB.Create(&rows[i]).Error)
	}

	// 管理员列表（按 username 限定，避免同包其它用例写的日志干扰计数）。
	logs, total, err := GetAllLogs(LogTypeUnknown, 0, 0, "", admin.Username, "", 0, 100, 0, "", "", "")
	require.NoError(t, err)

	seen := map[string]bool{}
	for _, l := range logs {
		seen[l.TokenName+"|"+l.ModelName] = true
	}

	assert.False(t, seen["zzq-internal-dev|T3-seedance-2.5-flash"],
		"内部令牌下的内部线路记录必须隐藏")
	assert.False(t, seen["zzq-internal-dev|seedance-2.5-kivo"],
		"内部令牌下的内部线路记录必须隐藏")
	assert.True(t, seen["zzq-internal-dev|seedance2.5-特惠"],
		"内部令牌下的**非线路**记录要保留 —— 过滤不能扩大到所有内部记录")
	assert.EqualValues(t, 1, total,
		"管理员自己的 3 条里应只剩 1 条（非线路那条）")

	// 客户列表：客户令牌下的线路记录必须**一条不少**。
	customerLogs, customerTotal, err := GetUserLogs(customer.Id, LogTypeUnknown, 0, 0, "", "", 0, 100, "", "", "")
	require.NoError(t, err)

	customerSeen := map[string]bool{}
	for _, l := range customerLogs {
		customerSeen[l.TokenName+"|"+l.ModelName] = true
	}
	assert.True(t, customerSeen["zzq-customer|T3-seedance-2.5-flash"],
		"客户的真实单必须保留 —— 按模型名一刀切会把客户账目藏掉")
	assert.True(t, customerSeen["zzq-customer|seedance-2.5-kivo"],
		"客户的真实单必须保留")
	assert.EqualValues(t, 2, customerTotal, "客户的两条记录都必须保留")
}

// TestInternalRouteLogFilter_统计与列表同口径 锁住统计口径。
//
// 只改列表不改统计，会出现「列表少了记录、统计金额却没变」的现象 ——
// 那比泄露更让人怀疑数据坏了。
func TestInternalRouteLogFilter_统计与列表同口径(t *testing.T) {
	admin := User{Username: "zzq_admin_stat", Password: "x", Role: 10, Status: 1,
		AffCode: "zzqs1"}
	require.NoError(t, DB.Create(&admin).Error)
	internalToken := Token{UserId: admin.Id, Key: "zzq_internal_stat_key", Name: "zzq-internal-stat", Status: 1}
	require.NoError(t, DB.Create(&internalToken).Error)

	require.True(t, internalRouteLogFilterActive(),
		"管理员账号已建好，过滤必须生效")

	rows := []Log{
		{UserId: admin.Id, Username: admin.Username, TokenId: internalToken.Id,
			TokenName: internalToken.Name, Type: LogTypeConsume,
			ModelName: "T3-seedance-2.5-flash", Quota: 1000},
		{UserId: admin.Id, Username: admin.Username, TokenId: internalToken.Id,
			TokenName: internalToken.Name, Type: LogTypeConsume,
			ModelName: "T5-seedance-2.5", Quota: 2000},
	}
	for i := range rows {
		require.NoError(t, DB.Create(&rows[i]).Error)
	}

	stat, err := SumUsedQuota(LogTypeConsume, 0, 0, "", "zzq_admin_stat", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, 0, stat.Quota,
		"内部线路记录的额度不该计入统计（列表里也看不到它们）")
}

// TestIsInternalRouteModel_线路模型名单 锁住那份模型名单。
//
// 加名字进来时要想清楚：这个模型名是不是**客户自己请求的源模型名**？
// 是的话就不能进名单（客户日志里它必须原样显示，用于对账）。
func TestIsInternalRouteModel_线路模型名单(t *testing.T) {
	assert.True(t, IsInternalRouteModel("T3-seedance-2.5-flash"))
	assert.True(t, IsInternalRouteModel("T3-seedance-2.5"))
	assert.True(t, IsInternalRouteModel("T5-seedance-2.5"))
	assert.True(t, IsInternalRouteModel("seedance-2.5-kivo"))

	// 不参与改派的独立商品：不能进名单
	assert.False(t, IsInternalRouteModel("T1-seedance-2.5-720"))
	assert.False(t, IsInternalRouteModel("seedance-2-5"))
	assert.False(t, IsInternalRouteModel("seedance2.5-特惠"))
	assert.False(t, IsInternalRouteModel(""))
}

// TestRedactInternalRouteShell_空串与幂等 边界与稳定性。
func TestRedactInternalRouteShell_空串与幂等(t *testing.T) {
	assert.Equal(t, "", RedactInternalRouteShell(""))

	once := RedactInternalRouteShell("T3 线路生成失败：参数非法")
	twice := RedactInternalRouteShell(once)
	assert.Equal(t, once, twice, "脱敏必须幂等 —— 出口链路上可能被套多层")
	assert.False(t, strings.Contains(twice, "T3 线路"))
}
