package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The hourly settlement gives both sides the invite bonus after the invitee
// paid, while a channel's gift plan and a listed code's bonus arrive at
// sign-up.
func TestAffiliateSettlementPaysTheInviteBonusAfterPayment(t *testing.T) {
	tables := []any{&model.Affiliate{}, &model.AffiliateReferral{}, &model.AffiliateCommission{}, &model.AffiliateSignupGift{},
		&model.AffiliateInviteBonus{}, &model.AffiliateAddressExemption{}, &model.AffiliateRetiredCode{}}
	require.NoError(t, model.DB.AutoMigrate(tables...))
	clearUsers := func() {
		for _, table := range []any{&model.User{}, &model.TopUp{}, &model.UserSubscription{}, &model.SubscriptionPlan{}} {
			require.NoError(t, model.DB.Unscoped().Where("1 = 1").Delete(table).Error)
		}
	}
	clearUsers()
	setting := operation_setting.GetAffiliateSetting()
	previousSetting, previousPrice := *setting, operation_setting.Price
	t.Cleanup(func() {
		*setting, operation_setting.Price = previousSetting, previousPrice
		clearUsers()
		require.NoError(t, model.DB.Migrator().DropTable(tables...))
	})
	*setting = operation_setting.AffiliateSetting{Enabled: true, SelfServeRate: 10, MaxRate: 30, InviteBonus: 5, CodeBonuses: "listed 2"}
	operation_setting.Price = 1
	dollar := int(common.QuotaPerUnit)

	register := func(name string, inviterId int) *model.User {
		t.Helper()
		user := &model.User{Username: name, DisplayName: name, Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
		require.NoError(t, user.Insert(inviterId))
		_, _, err := model.GiveAffiliateSignupGift(user.Id, inviterId, "", true)
		require.NoError(t, err)
		return user
	}
	wallet := func(user *model.User) int {
		t.Helper()
		var row model.User
		require.NoError(t, model.DB.Select("quota").First(&row, user.Id).Error)
		return row.Quota
	}
	pay := func(user *model.User, money float64, tradeNo string) {
		t.Helper()
		require.NoError(t, model.DB.Create(&model.TopUp{UserId: user.Id, Money: money, Status: common.TopUpStatusSuccess,
			PaymentProvider: model.PaymentProviderEpay, TradeNo: tradeNo}).Error)
	}

	inviter := register("settle_inviter", 0)
	require.NoError(t, model.EnsureDefaultAffiliate(inviter.Id))
	invitee := register("settle_invitee", inviter.Id)
	RunAffiliateSettlementOnce()
	assert.Zero(t, wallet(invitee), "nothing at sign-up")

	pay(invitee, 4, "settle-1")
	RunAffiliateSettlementOnce()
	assert.Zero(t, wallet(invitee), "¥4 is below the bonus")
	assert.Zero(t, wallet(inviter))

	pay(invitee, 1, "settle-2")
	for range 2 {
		RunAffiliateSettlementOnce()
		assert.Equal(t, 5*dollar, wallet(invitee), "given once at ¥5")
		assert.Equal(t, 5*dollar, wallet(inviter), "the inviter's arrives with it")
	}

	plan := &model.SubscriptionPlan{Title: "retail trial", DurationUnit: model.SubscriptionDurationDay, DurationValue: 7, Enabled: true}
	require.NoError(t, model.DB.Create(plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	setting.RetailGiftPlanId = plan.Id
	channel := register("settle_channel", 0)
	_, err := model.SetAffiliate(channel.Id, 30, model.AffiliateTierRetail, 1)
	require.NoError(t, err)
	byChannel := register("settle_by_channel", channel.Id)
	var plans int64
	require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("user_id = ?", byChannel.Id).Count(&plans).Error)
	assert.EqualValues(t, 1, plans, "a channel's plan arrives at sign-up")

	owner := register("settle_owner", 0)
	require.NoError(t, model.DB.Model(owner).Update("aff_code", "listed").Error)
	assert.Equal(t, 2*dollar, wallet(register("settle_by_code", owner.Id)), "a listed code's bonus arrives at sign-up")
}
