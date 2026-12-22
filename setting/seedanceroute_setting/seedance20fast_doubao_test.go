package seedanceroute_setting

// seedance-2.0fast 的「豆包优先 / 关掉直走 m1」开关测试（2026-12-22）。
//
// 关键口径：**没配 = 默认开**（升级当天行为不变）。
// 用 bool 的话旧 option JSON 解析出零值 false = 豆包被她关掉，全站静默改走 m1。

import "testing"

func TestSeedance20FastDoubaoDefaultsOnWhenUnset(t *testing.T) {
	applyPolicy(t, map[string]interface{}{
		"enabled":      true,
		"source_model": "seedance2.5-特惠",
		"target_model": "seedance-2-5",
	})
	if !IsSeedance20FastDoubaoPreferred() {
		t.Fatalf("没配 seedance_20_fast_doubao_enabled 时必须默认优先豆包")
	}
}

func TestWithSeedance20FastDoubaoEnabled(t *testing.T) {
	applyPolicy(t, map[string]interface{}{"enabled": true})

	off := WithSeedance20FastDoubaoEnabled(false)
	if off.Seedance20FastDoubaoEnabled == nil || *off.Seedance20FastDoubaoEnabled {
		t.Fatalf("WithSeedance20FastDoubaoEnabled(false) 必须写出显式 false，得到 %v", off.Seedance20FastDoubaoEnabled)
	}

	applyPolicy(t, map[string]interface{}{
		"enabled":                         true,
		"seedance_20_fast_doubao_enabled": false,
	})
	if IsSeedance20FastDoubaoPreferred() {
		t.Fatalf("显式 false 必须读到「已关闭」")
	}

	applyPolicy(t, map[string]interface{}{
		"enabled":                         true,
		"seedance_20_fast_doubao_enabled": true,
	})
	if !IsSeedance20FastDoubaoPreferred() {
		t.Fatalf("显式 true 必须读到「优先豆包」")
	}
}

// 开关不依赖规则总开关 Enabled：它管的是另一个商品（seedance-2.0fast）的供货选择。
func TestSeedance20FastDoubaoIndependentOfMasterSwitch(t *testing.T) {
	applyPolicy(t, map[string]interface{}{
		"enabled":                         false,
		"seedance_20_fast_doubao_enabled": false,
	})
	if IsSeedance20FastDoubaoPreferred() {
		t.Fatalf("规则总开关关闭不影响本开关的取值")
	}

	applyPolicy(t, map[string]interface{}{"enabled": false})
	if !IsSeedance20FastDoubaoPreferred() {
		t.Fatalf("规则总开关关闭时本开关仍按默认开")
	}
}

// 标准版同一套默认值：没配 = 优先豆包；两档开关互不影响。
func TestSeedance20StdDoubaoDefaultsOnWhenUnset(t *testing.T) {
	applyPolicy(t, map[string]interface{}{"enabled": true})
	if !IsSeedance20StdDoubaoPreferred() {
		t.Fatalf("没配 seedance_20_std_doubao_enabled 时必须默认优先豆包")
	}
}

func TestSeedance20DoubaoSwitchesDoNotInteract(t *testing.T) {
	applyPolicy(t, map[string]interface{}{
		"enabled":                         true,
		"seedance_20_fast_doubao_enabled": false,
	})
	if IsSeedance20FastDoubaoPreferred() {
		t.Fatalf("fast 档显式 false 必须读到已关闭")
	}
	if !IsSeedance20StdDoubaoPreferred() {
		t.Fatalf("fast 关掉不能连坐标准版（标准版仍是默认开）")
	}
}
