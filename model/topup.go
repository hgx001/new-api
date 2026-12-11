package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type TopUp struct {
	Id              int     `json:"id"`
	UserId          int     `json:"user_id" gorm:"index"`
	Amount          int64   `json:"amount"`
	Money           float64 `json:"money"`
	TradeNo         string  `json:"trade_no" gorm:"unique;type:varchar(255);index"`
	PaymentMethod   string  `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider string  `json:"payment_provider" gorm:"type:varchar(50);default:''"`
	CreateTime      int64   `json:"create_time"`
	CompleteTime    int64   `json:"complete_time"`
	Status          string  `json:"status"`
}

const (
	PaymentMethodStripe       = "stripe"
	PaymentMethodCreem        = "creem"
	PaymentMethodWaffo        = "waffo"
	PaymentMethodWaffoPancake = "waffo_pancake"
	PaymentMethodBalance      = "balance"
	PaymentMethodAlipay       = "alipay"
	// PaymentMethodWechat 是微信支付官方直连（API v3 Native 扫码）。
	// 故意不复用易支付那边的 "wxpay"：那一串是易支付网关的渠道标识，
	// 两者走的是不同回调与不同入账函数，标识混用会让对账无法区分资金来源。
	PaymentMethodWechat = "wechat"
	// PaymentMethodHuifu 是汇付斗拱「统一收银台」（PC 收银台）直连。
	// 故意不复用易支付那边的渠道标识：这条走本站自己的商户号，
	// 下单返回 jump_url 跳转斗拱收银台，回调与入账函数都是汇付自己的。
	PaymentMethodHuifu = "huifu"
)

const (
	PaymentProviderEpay         = "epay"
	PaymentProviderStripe       = "stripe"
	PaymentProviderCreem        = "creem"
	PaymentProviderWaffo        = "waffo"
	PaymentProviderWaffoPancake = "waffo_pancake"
	PaymentProviderAlipay       = "alipay"
	PaymentProviderWechat       = "wechat"
	PaymentProviderHuifu        = "huifu"
	PaymentProviderBalance      = "balance"
)

var (
	ErrPaymentMethodMismatch = errors.New("payment method mismatch")
	ErrTopUpNotFound         = errors.New("topup not found")
	ErrTopUpStatusInvalid    = errors.New("topup status invalid")
)

func (topUp *TopUp) Insert() error {
	var err error
	err = DB.Create(topUp).Error
	return err
}

func (topUp *TopUp) Update() error {
	var err error
	err = DB.Save(topUp).Error
	return err
}

// MarkTopUpPaidOnce 原子地把一笔待支付订单置为成功（CAS：条件更新 + RowsAffected 判定）。
//
// 返回 true 表示本次调用抢到了「完成权」，调用方才可以给用户加额度；
// 返回 false 表示订单已被其它并发回调处理（状态已不是 pending），调用方必须跳过加额度。
//
// 这是防「同一笔付款的并发/重放回调重复入账」的最后一道闸门：
// UPDATE ... WHERE status='pending' 由数据库保证只有一个事务能拿到转换权，
// 剩下的并发者拿到 RowsAffected=0，直接按幂等处理。
//
// tx 传 nil 时使用全局 DB；传事务句柄时与该事务同生命周期（如支付宝回调里的行锁事务）。
func MarkTopUpPaidOnce(tx *gorm.DB, tradeNo string, provider string, extraUpdates map[string]interface{}) (bool, error) {
	if tx == nil {
		tx = DB
	}
	updates := map[string]interface{}{
		"status":        common.TopUpStatusSuccess,
		"complete_time": common.GetTimestamp(),
	}
	for key, value := range extraUpdates {
		updates[key] = value
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	result := tx.Model(&TopUp{}).
		Where(refCol+" = ? AND status = ? AND payment_provider = ?", tradeNo, common.TopUpStatusPending, provider).
		Updates(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func GetTopUpById(id int) *TopUp {
	var topUp *TopUp
	var err error
	err = DB.Where("id = ?", id).First(&topUp).Error
	if err != nil {
		return nil
	}
	return topUp
}

func GetTopUpByTradeNo(tradeNo string) *TopUp {
	var topUp *TopUp
	var err error
	err = DB.Where("trade_no = ?", tradeNo).First(&topUp).Error
	if err != nil {
		return nil
	}
	return topUp
}

func UpdatePendingTopUpStatus(tradeNo string, expectedPaymentProvider string, targetStatus string) error {
	if tradeNo == "" {
		return errors.New("未提供支付单号")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	return DB.Transaction(func(tx *gorm.DB) error {
		topUp := &TopUp{}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if expectedPaymentProvider != "" && topUp.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}

		topUp.Status = targetStatus
		return tx.Save(topUp).Error
	})
}

func Recharge(referenceId string, customerId string, callerIp string) (err error) {
	if referenceId == "" {
		return errors.New("未提供支付单号")
	}

	var quota float64
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(refCol+" = ?", referenceId).First(topUp).Error
		if err != nil {
			return errors.New("充值订单不存在")
		}

		if topUp.PaymentProvider != PaymentProviderStripe {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("充值订单状态错误")
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		err = tx.Save(topUp).Error
		if err != nil {
			return err
		}

		quota = topUp.Money * common.QuotaPerUnit
		err = tx.Model(&User{}).Where("id = ?", topUp.UserId).Updates(map[string]interface{}{"stripe_customer": customerId, "quota": gorm.Expr("quota + ?", quota)}).Error
		if err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		common.SysError("topup failed: " + err.Error())
		return errors.New("充值失败，请稍后重试")
	}

	RecordTopupLog(topUp.UserId, fmt.Sprintf("使用在线充值成功，充值金额: %v，支付金额：%d", logger.FormatQuota(int(quota)), topUp.Amount), callerIp, topUp.PaymentMethod, PaymentMethodStripe)

	return nil
}

// RechargeAlipay completes a pending official Alipay order exactly once.
// The asynchronous notification is authoritative; the browser return page must
// never credit the user directly.
//
// 并发安全：支付宝的同一笔通知可能被并发投递（用户点「返回」与异步通知同时到达、
// 支付宝重试与真实通知重叠），而通知报文本身是**可重放的合法签名**。因此这里必须做到
// 「pending → success」的状态转换全局只有一次：
//  1. 用 gorm v2 的 clause.Locking 真正加行锁（gorm v1 时代的 gorm:query_option 在 v2
//     已被移除，写上去会被静默忽略，等于没锁）；
//  2. 状态流转改成条件更新（CAS）并以 RowsAffected 判定，拿到转换权的那一个才加额度；
//  3. 进程内再由 controller 侧 LockOrder 兜一层（与易支付路径保持一致）。
func RechargeAlipay(referenceId string, totalAmount decimal.Decimal, callerIp string) error {
	if referenceId == "" {
		return errors.New("未提供支付宝订单号")
	}

	var topUp TopUp
	var quotaToAdd int
	err := DB.Transaction(func(tx *gorm.DB) error {
		refCol := "`trade_no`"
		if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
			refCol = `"trade_no"`
		}
		// 行级锁：并发回调时后到的事务会阻塞在这里，等前一个提交后再读到最新状态
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(refCol+" = ?", referenceId).First(&topUp).Error; err != nil {
			return errors.New("支付宝充值订单不存在")
		}
		if topUp.PaymentProvider != PaymentProviderAlipay {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			// 幂等：已入账，绝不重复加额度
			return nil
		}
		if topUp.Status != common.TopUpStatusPending {
			return errors.New("支付宝充值订单状态错误")
		}
		expected := decimal.NewFromFloat(topUp.Money).Round(2)
		if !expected.Equal(totalAmount.Round(2)) {
			return fmt.Errorf("支付宝订单金额不一致：expected=%s actual=%s", expected.StringFixed(2), totalAmount.StringFixed(2))
		}
		quotaToAdd = int(decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart())
		if quotaToAdd <= 0 {
			return errors.New("无效的充值额度")
		}
		// 条件更新（CAS）：只有把 pending 改成 success 的那一个请求才能拿到转换权
		completed, err := MarkTopUpPaidOnce(tx, referenceId, PaymentProviderAlipay, nil)
		if err != nil {
			return err
		}
		if !completed {
			// 已被并发回调抢先处理：按幂等返回，不加额度
			quotaToAdd = 0
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", topUp.UserId).
			Update("quota", gorm.Expr("quota + ?", quotaToAdd)).Error
	})
	if err != nil {
		return err
	}
	if quotaToAdd > 0 {
		// 同步 Redis 里的用户额度缓存：读余额时 GetUserQuota 优先读缓存，
		// 这里不加缓存，用户付完款会看到旧余额，且额度差值会持续漂移。
		gopool.Go(func() {
			if cacheErr := cacheIncrUserQuota(topUp.UserId, int64(quotaToAdd)); cacheErr != nil {
				common.SysLog("failed to increase user quota cache: " + cacheErr.Error())
			}
		})
		RecordTopupLog(topUp.UserId,
			fmt.Sprintf("支付宝官方直连充值成功，充值额度: %v，支付金额：%s", logger.FormatQuota(quotaToAdd), totalAmount.StringFixed(2)),
			callerIp, PaymentMethodAlipay, PaymentProviderAlipay)
	}
	return nil
}

// RechargeWechat 完成一笔微信支付（API v3 Native）待支付订单，且只能成功一次。
//
// 入账口径与 RechargeAlipay 完全一致，三条铁律不能变：
//  1. 行锁（clause.Locking{Strength:"UPDATE"}）把同一订单的并发回调串行化；
//  2. 「pending → success」用条件更新 CAS 并看 RowsAffected，拿到转换权的那一个才加额度；
//  3. 置成功与加额度在同一事务，失败整体回滚（不能出现订单 success 但额度没加）。
//
// paidCents 是微信回调里的 amount.total（**分**，整数）。金额比对必须拿
// 「入库时四舍五入到分的那一份」与它比，不能拿 float 原值或字符串格式化各算一次。
func RechargeWechat(outTradeNo string, paidCents int64, callerIp string) error {
	if outTradeNo == "" {
		return errors.New("未提供微信支付订单号")
	}
	if paidCents <= 0 {
		return fmt.Errorf("微信支付金额无效：%d 分", paidCents)
	}

	var topUp TopUp
	var quotaToAdd int
	var alreadyPaid bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		refCol := "`trade_no`"
		if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
			refCol = `"trade_no"`
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(refCol+" = ?", outTradeNo).First(&topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if topUp.PaymentProvider != PaymentProviderWechat {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			// 幂等：已入账，绝不重复加额度
			alreadyPaid = true
			return nil
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}
		expectedCents := decimal.NewFromFloat(topUp.Money).Mul(decimal.NewFromInt(100)).Round(0).IntPart()
		if expectedCents != paidCents {
			return fmt.Errorf("微信支付订单金额不一致：expected=%d 分 actual=%d 分", expectedCents, paidCents)
		}
		quotaToAdd = int(decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart())
		if quotaToAdd <= 0 {
			return errors.New("无效的充值额度")
		}
		completed, err := MarkTopUpPaidOnce(tx, outTradeNo, PaymentProviderWechat, nil)
		if err != nil {
			return err
		}
		if !completed {
			// 已被并发回调抢先处理：幂等返回，不加额度
			alreadyPaid = true
			quotaToAdd = 0
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", topUp.UserId).
			Update("quota", gorm.Expr("quota + ?", quotaToAdd)).Error
	})
	if err != nil {
		return err
	}
	if quotaToAdd > 0 {
		gopool.Go(func() {
			if cacheErr := cacheIncrUserQuota(topUp.UserId, int64(quotaToAdd)); cacheErr != nil {
				common.SysLog("failed to increase user quota cache: " + cacheErr.Error())
			}
		})
		RecordTopupLog(topUp.UserId,
			fmt.Sprintf("微信支付直连充值成功，充值额度: %v，支付金额：%s",
				logger.FormatQuota(quotaToAdd),
				decimal.New(paidCents, -2).StringFixed(2)),
			callerIp, PaymentMethodWechat, PaymentProviderWechat)
	} else if alreadyPaid {
		// 幂等：不写假成功日志、不加额度
		return nil
	}
	return nil
}

// RechargeHuifu 完成一笔汇付斗拱「统一收银台」待支付订单，且只能成功一次。
//
// 入账口径与 RechargeAlipay / RechargeWechat 完全一致，三条铁律不能变：
//  1. 行锁（clause.Locking{Strength:"UPDATE"}）把同一订单的并发回调串行化；
//  2. 「pending → success」用条件更新 CAS 并看 RowsAffected，拿到转换权的那一个才加额度；
//  3. 置成功与加额度在同一事务，失败整体回滚（不能出现订单 success 但额度没加）。
//
// 汇付的异步通知在未收到成功应答时会梯度重试（可能持续数小时），同一笔订单会被
// 重复推送多次，所以幂等不是可选项。金额比对必须拿「入库时四舍五入到分的那一份」
// 与通知里的 trans_amt 比，不能拿 float 原值或字符串格式化各算一次。
func RechargeHuifu(referenceId string, totalAmount decimal.Decimal, callerIp string) error {
	if referenceId == "" {
		return errors.New("未提供汇付订单号")
	}

	var topUp TopUp
	var quotaToAdd int
	var alreadyPaid bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		refCol := "`trade_no`"
		if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
			refCol = `"trade_no"`
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(refCol+" = ?", referenceId).First(&topUp).Error; err != nil {
			return errors.New("汇付充值订单不存在")
		}
		if topUp.PaymentProvider != PaymentProviderHuifu {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			// 幂等：已入账，绝不重复加额度
			alreadyPaid = true
			return nil
		}
		if topUp.Status != common.TopUpStatusPending {
			return errors.New("汇付充值订单状态错误")
		}
		expected := decimal.NewFromFloat(topUp.Money).Round(2)
		if !expected.Equal(totalAmount.Round(2)) {
			return fmt.Errorf("汇付订单金额不一致：expected=%s actual=%s", expected.StringFixed(2), totalAmount.StringFixed(2))
		}
		quotaToAdd = int(decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart())
		if quotaToAdd <= 0 {
			return errors.New("无效的充值额度")
		}
		completed, err := MarkTopUpPaidOnce(tx, referenceId, PaymentProviderHuifu, nil)
		if err != nil {
			return err
		}
		if !completed {
			// 已被并发回调抢先处理：幂等返回，不加额度
			alreadyPaid = true
			quotaToAdd = 0
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", topUp.UserId).
			Update("quota", gorm.Expr("quota + ?", quotaToAdd)).Error
	})
	if err != nil {
		return err
	}
	if quotaToAdd > 0 {
		gopool.Go(func() {
			if cacheErr := cacheIncrUserQuota(topUp.UserId, int64(quotaToAdd)); cacheErr != nil {
				common.SysLog("failed to increase user quota cache: " + cacheErr.Error())
			}
		})
		RecordTopupLog(topUp.UserId,
			fmt.Sprintf("汇付斗拱收银台充值成功，充值额度: %v，支付金额：%s",
				logger.FormatQuota(quotaToAdd),
				totalAmount.Round(2).StringFixed(2)),
			callerIp, PaymentMethodHuifu, PaymentProviderHuifu)
	} else if alreadyPaid {
		// 幂等：不写假成功日志、不加额度
		return nil
	}
	return nil
}

// CompleteEpayTopUp 事务内完成一笔易支付订单：行锁 → 校验 → 条件更新（CAS）置成功 → 加额度。
//
// 三步在同一事务里，任一步失败整体回滚，避免旧实现里「订单已置成功、额度没加上」的丢单
// （旧实现一旦额度更新失败，订单已是 success，管理员补单也会被状态校验拒绝，钱货两失）。
//
// credited=false 表示该订单此前已被其它并发/重放回调处理（幂等，不重复加额度）。
// actualPaymentMethod 是网关回传的**实际**支付方式，与下单时的方式不同时会一并记录。
func CompleteEpayTopUp(tradeNo string, actualPaymentMethod string) (credited bool, err error) {
	var topUp TopUp
	var quotaToAdd int
	err = DB.Transaction(func(tx *gorm.DB) error {
		refCol := "`trade_no`"
		if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
			refCol = `"trade_no"`
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(refCol+" = ?", tradeNo).First(&topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if topUp.PaymentProvider != PaymentProviderEpay {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			// 幂等：已入账
			return nil
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}
		quotaToAdd = int(decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart())
		if quotaToAdd <= 0 {
			return errors.New("无效的充值额度")
		}
		extraUpdates := map[string]interface{}{}
		if actualPaymentMethod != "" && topUp.PaymentMethod != actualPaymentMethod {
			extraUpdates["payment_method"] = actualPaymentMethod
		}
		completed, err := MarkTopUpPaidOnce(tx, tradeNo, PaymentProviderEpay, extraUpdates)
		if err != nil {
			return err
		}
		if !completed {
			quotaToAdd = 0
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", topUp.UserId).
			Update("quota", gorm.Expr("quota + ?", quotaToAdd)).Error
	})
	if err != nil {
		return false, err
	}
	if quotaToAdd > 0 {
		// 同步 Redis 里的用户额度缓存（读余额时优先读缓存）
		gopool.Go(func() {
			if cacheErr := cacheIncrUserQuota(topUp.UserId, int64(quotaToAdd)); cacheErr != nil {
				common.SysLog("failed to increase user quota cache: " + cacheErr.Error())
			}
		})
	}
	return quotaToAdd > 0, nil
}

// topUpQueryWindowSeconds 限制充值记录查询的时间窗口（秒）。
const topUpQueryWindowSeconds int64 = 30 * 24 * 60 * 60

// topUpQueryCutoff 返回允许查询的最早 create_time（秒级 Unix 时间戳）。
func topUpQueryCutoff() int64 {
	return common.GetTimestamp() - topUpQueryWindowSeconds
}

func GetUserTopUps(userId int, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	// Start transaction
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	cutoff := topUpQueryCutoff()

	// Get total count within transaction
	err = tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, cutoff).Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Get paginated topups within same transaction
	err = tx.Where("user_id = ? AND create_time >= ?", userId, cutoff).Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Commit transaction
	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// GetAllTopUps 获取全平台的充值记录（管理员使用，不限制时间窗口）
func GetAllTopUps(pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	if err = tx.Model(&TopUp{}).Count(&total).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// searchTopUpCountHardLimit 搜索充值记录时 COUNT 的安全上限，
// 防止对超大表执行无界 COUNT 触发 DoS。
const searchTopUpCountHardLimit = 10000

// SearchUserTopUps 按订单号搜索某用户的充值记录
func SearchUserTopUps(userId int, keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, topUpQueryCutoff())
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!'", pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to count search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// SearchAllTopUps 按订单号搜索全平台充值记录（管理员使用，不限制时间窗口）
func SearchAllTopUps(keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{})
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!'", pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to count search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// ManualCompleteTopUp 管理员手动完成订单并给用户充值
func ManualCompleteTopUp(tradeNo string, callerIp string) error {
	if tradeNo == "" {
		return errors.New("未提供订单号")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	var userId int
	var quotaToAdd int
	var payMoney float64
	var paymentMethod string

	err := DB.Transaction(func(tx *gorm.DB) error {
		topUp := &TopUp{}
		// 行级锁，避免并发补单。
		// 注意：gorm v1 时代的 gorm:query_option 写法在 gorm v2 已被移除、
		// 会被静默忽略（等于没锁），必须用 clause.Locking 才会真正发出 FOR UPDATE。
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			return errors.New("充值订单不存在")
		}

		// 幂等处理：已成功直接返回
		if topUp.Status == common.TopUpStatusSuccess {
			return nil
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("订单状态不是待支付，无法补单")
		}

		// 计算应充值额度：
		// - Stripe 订单：Money 代表经分组倍率换算后的美元数量，直接 * QuotaPerUnit
		// - 其他订单（如易支付）：Amount 为美元数量，* QuotaPerUnit
		if topUp.PaymentProvider == PaymentProviderStripe {
			dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
			quotaToAdd = int(decimal.NewFromFloat(topUp.Money).Mul(dQuotaPerUnit).IntPart())
		} else {
			dAmount := decimal.NewFromInt(topUp.Amount)
			dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
			quotaToAdd = int(dAmount.Mul(dQuotaPerUnit).IntPart())
		}
		if quotaToAdd <= 0 {
			return errors.New("无效的充值额度")
		}

		// 标记完成：用条件更新（CAS），只有把 pending 改成 success 的那一个请求才加额度
		completed, err := MarkTopUpPaidOnce(tx, tradeNo, topUp.PaymentProvider, nil)
		if err != nil {
			return err
		}
		if !completed {
			// 已被并发补单处理：按幂等返回，不加额度
			quotaToAdd = 0
			return nil
		}

		// 增加用户额度（立即写库，保持一致性）
		if err := tx.Model(&User{}).Where("id = ?", topUp.UserId).Update("quota", gorm.Expr("quota + ?", quotaToAdd)).Error; err != nil {
			return err
		}

		userId = topUp.UserId
		payMoney = topUp.Money
		paymentMethod = topUp.PaymentMethod
		return nil
	})

	if err != nil {
		return err
	}

	// 事务外记录日志，避免阻塞。
	// 只有真的加了额度才记日志：幂等分支（订单已是 success / 并发补单被抢）
	// 里 quotaToAdd 为 0、userId 为 0，记下来会是一条 user_id=0 的假「补单成功」日志。
	if quotaToAdd > 0 {
		RecordTopupLog(userId, fmt.Sprintf("管理员补单成功，充值金额: %v，支付金额：%f", logger.FormatQuota(quotaToAdd), payMoney), callerIp, paymentMethod, "admin")
	}
	return nil
}
func RechargeCreem(referenceId string, customerEmail string, customerName string, callerIp string) (err error) {
	if referenceId == "" {
		return errors.New("未提供支付单号")
	}

	var quota int64
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(refCol+" = ?", referenceId).First(topUp).Error
		if err != nil {
			return errors.New("充值订单不存在")
		}

		if topUp.PaymentProvider != PaymentProviderCreem {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("充值订单状态错误")
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		err = tx.Save(topUp).Error
		if err != nil {
			return err
		}

		// Creem 直接使用 Amount 作为充值额度（整数）
		quota = topUp.Amount

		// 构建更新字段，优先使用邮箱，如果邮箱为空则使用用户名
		updateFields := map[string]interface{}{
			"quota": gorm.Expr("quota + ?", quota),
		}

		// 如果有客户邮箱，尝试更新用户邮箱（仅当用户邮箱为空时）
		if customerEmail != "" {
			// 先检查用户当前邮箱是否为空
			var user User
			err = tx.Where("id = ?", topUp.UserId).First(&user).Error
			if err != nil {
				return err
			}

			// 如果用户邮箱为空，则更新为支付时使用的邮箱
			if user.Email == "" {
				updateFields["email"] = customerEmail
			}
		}

		err = tx.Model(&User{}).Where("id = ?", topUp.UserId).Updates(updateFields).Error
		if err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		common.SysError("creem topup failed: " + err.Error())
		return errors.New("充值失败，请稍后重试")
	}

	RecordTopupLog(topUp.UserId, fmt.Sprintf("使用Creem充值成功，充值额度: %v，支付金额：%.2f", quota, topUp.Money), callerIp, topUp.PaymentMethod, PaymentMethodCreem)

	return nil
}

func RechargeWaffo(tradeNo string, callerIp string) (err error) {
	if tradeNo == "" {
		return errors.New("未提供支付单号")
	}

	var quotaToAdd int
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(refCol+" = ?", tradeNo).First(topUp).Error
		if err != nil {
			return errors.New("充值订单不存在")
		}

		if topUp.PaymentProvider != PaymentProviderWaffo {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status == common.TopUpStatusSuccess {
			return nil // 幂等：已成功直接返回
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("充值订单状态错误")
		}

		dAmount := decimal.NewFromInt(topUp.Amount)
		dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
		quotaToAdd = int(dAmount.Mul(dQuotaPerUnit).IntPart())
		if quotaToAdd <= 0 {
			return errors.New("无效的充值额度")
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}

		if err := tx.Model(&User{}).Where("id = ?", topUp.UserId).Update("quota", gorm.Expr("quota + ?", quotaToAdd)).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		common.SysError("waffo topup failed: " + err.Error())
		return errors.New("充值失败，请稍后重试")
	}

	if quotaToAdd > 0 {
		RecordTopupLog(topUp.UserId, fmt.Sprintf("Waffo充值成功，充值额度: %v，支付金额: %.2f", logger.FormatQuota(quotaToAdd), topUp.Money), callerIp, topUp.PaymentMethod, PaymentMethodWaffo)
	}

	return nil
}

func RechargeWaffoPancake(tradeNo string) (err error) {
	if tradeNo == "" {
		return errors.New("未提供支付单号")
	}

	var quotaToAdd int
	topUp := &TopUp{}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(refCol+" = ?", tradeNo).First(topUp).Error
		if err != nil {
			return errors.New("充值订单不存在")
		}

		if topUp.PaymentProvider != PaymentProviderWaffoPancake {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status == common.TopUpStatusSuccess {
			return nil
		}

		if topUp.Status != common.TopUpStatusPending {
			return errors.New("充值订单状态错误")
		}

		quotaToAdd = int(decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart())
		if quotaToAdd <= 0 {
			return errors.New("无效的充值额度")
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}

		if err := tx.Model(&User{}).Where("id = ?", topUp.UserId).Update("quota", gorm.Expr("quota + ?", quotaToAdd)).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		common.SysError("waffo pancake topup failed: " + err.Error())
		return errors.New("充值失败，请稍后重试")
	}

	if quotaToAdd > 0 {
		RecordLog(topUp.UserId, LogTypeTopup, fmt.Sprintf("Waffo Pancake充值成功，充值额度: %v，支付金额: %.2f", logger.FormatQuota(quotaToAdd), topUp.Money))
	}

	return nil
}
