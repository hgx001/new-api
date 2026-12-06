package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestIsAllowedPricingModelT3Seedance25Flash 锁定 MegaAI 两个 T3 商品在广场的可见性。
//
// T3-seedance-2.5-flash 于 2026-12-04 接入（与 T3-seedance-2.5 同上游、同价 ¥4.80/次），
// 必须与母本一样出现在模型广场；上游目录里还有 T3-seedance-2.5-720p，
// 但它没有定价、不在售，**不得**因为名字相近被放进来（否则广场会出现 0 元商品）。
func TestIsAllowedPricingModelT3Seedance25Flash(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"T3-seedance-2.5", true},
		{"T3-seedance-2.5-flash", true},
		// 2026-12-05 改名后的对外壳，广场必须可见（客户点进来买的就是这个名字）
		{"T3-seedance-2.5-特惠", true},
		// 未定价 / 未上架的同族名字，必须继续挡在广场之外
		{"T3-seedance-2.5-720p", false},
		{"T3-seedance-2.5-flash-720p", false},
		{"T3-seedance-2.5-flash-ultra", false},
		// 只是名字相近的其它档，不能因为「特惠」二字被误放行
		{"T3-seedance-2.5-特惠-720p", false},
		{"T3-seedance-2.5-特惠版", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, isAllowedPricingModel(c.name),
				"模型 %s 的广场可见性应与在售状态一致", c.name)
		})
	}
}
