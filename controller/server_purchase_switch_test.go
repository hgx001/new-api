package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
)

// 云服务器「停售」闸门的测试。
//
// 这块验的是钱：闸门松了 = 客户付了钱却没人能交付，闸门关死 = 到货了也卖不出去。
// 所以两头都要测：默认必须是停售，开关必须能改回来，空请求体不许把停售打开。

// setupServerPurchaseDB 在支付测试库的基础上补 Option 表（开关存在 options 里）。
func setupServerPurchaseDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupServerPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}))

	oldOptionMap := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() {
		// 用例之间必须把闸门复位：setting 是进程内全局变量，
		// 前一个用例打开的售卖会让后一个用例的断言失去意义。
		// 复位必须在还原 OptionMap 之前做 —— UpdateOption 会写这个 map。
		require.NoError(t, model.UpdateOption(setting.ServerPurchaseOptionKey, "true"))
		common.OptionMap = oldOptionMap
	})
	return db
}

// writeServerPurchaseSwitch 直接走 option 通道改开关（等同管理端接口的效果）。
func writeServerPurchaseSwitch(t *testing.T, paused bool) {
	t.Helper()
	value := "false"
	if paused {
		value = "true"
	}
	require.NoError(t, model.UpdateOption(setting.ServerPurchaseOptionKey, value))
}

// callPurchaseServer 打一次下单接口，返回响应信封。
func callPurchaseServer(t *testing.T, body string) map[string]interface{} {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/server/orders", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("id", 1)

	PurchaseServer(c)
	require.Equal(t, http.StatusOK, w.Code)

	var envelope map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
	return envelope
}

// validServerOrderBody 是一份能通过报价校验的合法下单请求体。
const validServerOrderBody = `{"region":"guangzhou","plan":"lite","spec_id":"lite-2c2g","mbps":10,` +
	`"duration_id":"1mo","payment_method":"balance","client_request_id":"test-purchase-switch"}`

func TestServerPurchasePausedByDefault(t *testing.T) {
	setupServerPurchaseDB(t)

	assert.True(t, setting.ServerPurchasePaused(), "默认必须是停售：漏配时宁可卖不出去")
}

func TestPurchaseRejectedWhilePaused(t *testing.T) {
	db := setupServerPurchaseDB(t)
	writeServerSwitchForTest(t, true)

	envelope := callPurchaseServer(t, validServerOrderBody)

	assert.Equal(t, false, envelope["success"])
	assert.Equal(t, "purchase_paused", envelope["code"])
	assert.Contains(t, envelope["message"], "暂无此型号服务器可以使用",
		"客户看到的文案必须是这句，不能换成参数错误")

	var orders int64
	require.NoError(t, db.Model(&model.ServerOrder{}).Count(&orders).Error)
	assert.Zero(t, orders, "被拦下的请求不许留下订单")
}

func TestPurchaseFallsThroughWhenOpen(t *testing.T) {
	setupServerPurchaseDB(t)
	writeServerSwitchForTest(t, false)

	// 参数不合法时应该得到「参数错误」而不是停售提示 —— 说明请求真的走下去了。
	envelope := callPurchaseServer(t, `{}`)

	assert.Equal(t, false, envelope["success"])
	assert.NotEqual(t, "purchase_paused", envelope["code"],
		"恢复售卖后不能再被判为停售")
	assert.Equal(t, "invalid_config", envelope["code"])
}

func TestServerCatalogExposesPurchasePaused(t *testing.T) {
	setupServerPurchaseDB(t)

	writeServerSwitchForTest(t, true)
	assert.True(t, setting.GetServerCatalog().PurchasePaused,
		"目录要带上闸门状态，前端才能把支付按钮换成提示")

	writeServerSwitchForTest(t, false)
	assert.False(t, setting.GetServerCatalog().PurchasePaused)

	// 停售不改变目录内容：客户仍要能看到机型与价格。
	assert.NotEmpty(t, setting.GetServerCatalog().Plans)
}

func TestSetServerPurchaseSwitchRejectsEmptyBody(t *testing.T) {
	setupServerPurchaseDB(t)
	writeServerSwitchForTest(t, true)

	for _, body := range []string{``, `{}`, `{"paused":null}`} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/server/provisioning/purchase-switch",
			strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("id", 1)
		c.Set("username", "admin")
		c.Set("role", common.RoleAdminUser)

		SetServerPurchaseSwitch(c)

		var envelope map[string]interface{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		assert.Equal(t, false, envelope["success"], "空请求体必须被拒: %q", body)
		assert.True(t, setting.ServerPurchasePaused(),
			"少传字段不许把停售打开: %q", body)
	}
}

func TestSetServerPurchaseSwitchToggles(t *testing.T) {
	setupServerPurchaseDB(t)
	writeServerSwitchForTest(t, true)

	// 恢复售卖
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/server/provisioning/purchase-switch",
		strings.NewReader(`{"paused":false}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("id", 1)
	c.Set("username", "admin")
	c.Set("role", common.RoleAdminUser)

	SetServerPurchaseSwitch(c)

	var envelope map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
	assert.Equal(t, true, envelope["success"])
	assert.False(t, setting.ServerPurchasePaused())
	data := envelope["data"].(map[string]interface{})
	assert.Equal(t, false, data["purchase_paused"])

	// 再停回去
	writeServerSwitchForTest(t, true)
	assert.True(t, setting.ServerPurchasePaused())
}

// writeServerSwitchForTest 是 writeServerPurchaseSwitch 的短别名，
// 避免与断言里的 paused 变量混淆。
func writeServerSwitchForTest(t *testing.T, paused bool) {
	writeServerPurchaseSwitch(t, paused)
}
