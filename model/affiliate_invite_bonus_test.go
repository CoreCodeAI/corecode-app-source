package model

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAffiliateRewardMigrationDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			useAffiliateTestDB(t, dialect)

			// Rows from before rewards: a channel, an administrator's grant,
			// a default-rate user who invited someone, and two who did not.
			channel := registerAffiliateTestUser(t, "aff_channel", "")
			granted := registerAffiliateTestUser(t, "aff_granted", "")
			inviter := registerAffiliateTestUser(t, "aff_inviter", "")
			idle := registerAffiliateTestUser(t, "aff_idle", "")
			revoked := registerAffiliateTestUser(t, "aff_revoked", "")
			for _, row := range []Affiliate{
				{UserId: channel.Id, Rate: 30, Channel: true, Tier: AffiliateTierRetail},
				{UserId: granted.Id, Rate: 15, GrantedBy: 1},
				{UserId: inviter.Id, Rate: 5},
				{UserId: idle.Id, Rate: 5},
				{UserId: revoked.Id, Rate: 0},
			} {
				require.NoError(t, DB.Create(&row).Error)
			}
			invitee := registerAffiliateTestUser(t, "aff_invitee", "")
			require.NoError(t, DB.Model(&User{}).Where("id = ?", invitee.Id).Update("inviter_id", inviter.Id).Error)

			require.NoError(t, MigrateAffiliateRewards())
			reward := func(user *User) string {
				t.Helper()
				affiliate, err := GetAffiliate(user.Id)
				require.NoError(t, err)
				return affiliate.Reward
			}
			assert.Equal(t, AffiliateRewardCommission, reward(channel))
			assert.Equal(t, AffiliateRewardCommission, reward(granted))
			assert.Equal(t, AffiliateRewardCommission, reward(inviter), "a user who had invited someone keeps the commission")
			assert.Equal(t, AffiliateRewardBonus, reward(idle))
			assert.Equal(t, AffiliateRewardBonus, reward(revoked))

			// The reward is fixed once set: inviting later does not move the
			// user, and migrating again changes nothing.
			later := registerAffiliateTestUser(t, "aff_later", idle.AffCode)
			assert.Equal(t, idle.Id, later.InviterId)
			require.NoError(t, MigrateAffiliateRewards())
			assert.Equal(t, AffiliateRewardBonus, reward(idle))

			// An administrator's grant puts a user on the commission.
			_, err := SetAffiliate(idle.Id, 10, "", 1)
			require.NoError(t, err)
			assert.Equal(t, AffiliateRewardCommission, reward(idle))
		})
	}
}

func TestAffiliateInviteBonusDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			useAffiliateTestDB(t, dialect)
			setting := operation_setting.GetAffiliateSetting()
			setting.InviteBonus, setting.GiftIpLimit = 5, 2
			bonus := 5 * affiliateDollar
			wallet := func(user *User) int {
				t.Helper()
				var row User
				require.NoError(t, DB.Select("quota").First(&row, user.Id).Error)
				return row.Quota
			}
			bonusStatus := func(user *User) string {
				t.Helper()
				var row AffiliateInviteBonus
				if err := DB.Where("user_id = ?", user.Id).First(&row).Error; err != nil {
					return ""
				}
				return row.Status
			}
			due := func() []int {
				t.Helper()
				ids, err := AffiliateInviteBonusesDue(0, 100)
				require.NoError(t, err)
				return ids
			}

			// O invites on the bonus; L kept the commission; R is a retail
			// channel with a gift plan.
			o := registerAffiliateTestUser(t, "aff_o", "")
			require.NoError(t, EnsureDefaultAffiliate(o.Id))
			l := registerAffiliateTestUser(t, "aff_l", "")
			keepAffiliateTestCommission(t, l)
			r := registerAffiliateTestUser(t, "aff_r", "")
			_, err := SetAffiliate(r.Id, 30, AffiliateTierRetail, 1)
			require.NoError(t, err)
			retailTrial := &SubscriptionPlan{Title: "retail trial", DurationUnit: SubscriptionDurationDay, DurationValue: 7, Enabled: true}
			require.NoError(t, DB.Create(retailTrial).Error)
			InvalidateSubscriptionPlanCache(retailTrial.Id)
			t.Cleanup(func() { InvalidateSubscriptionPlanCache(retailTrial.Id) })
			setting.RetailGiftPlanId = retailTrial.Id

			// O's invitee receives nothing at sign-up: the bonus waits for
			// their payment.
			a := registerAffiliateTestUser(t, "aff_a", o.AffCode)
			plan, _, err := GiveAffiliateSignupGift(a.Id, o.Id, "198.51.100.1", true)
			require.NoError(t, err)
			assert.Nil(t, plan)
			assert.Zero(t, wallet(a))
			var gift AffiliateSignupGift
			require.NoError(t, DB.Where("user_id = ?", a.Id).First(&gift).Error)
			assert.Equal(t, AffiliateSignupGiftPending, gift.Status)
			assert.EqualValues(t, bonus, gift.Quota)
			assert.Zero(t, gift.PlanId)

			// An email sign-up receives nothing, nor does L's invitee.
			byEmail := registerAffiliateTestUser(t, "aff_mail", o.AffCode)
			_, _, err = GiveAffiliateSignupGift(byEmail.Id, o.Id, "198.51.100.2", false)
			require.NoError(t, err)
			assert.Zero(t, wallet(byEmail))
			b := registerAffiliateTestUser(t, "aff_b", l.AffCode)
			_, _, err = GiveAffiliateSignupGift(b.Id, l.Id, "198.51.100.3", true)
			require.NoError(t, err)
			assert.Zero(t, wallet(b), "an inviter on the commission gives no bonus")

			// The address limit counts the channel's plan, given at sign-up,
			// and the bonuses given after payment together: after a plan and a
			// bonus, the address's third sign-up receives nothing.
			shared := "198.51.100.50"
			c1 := registerAffiliateTestUser(t, "aff_c1", r.AffCode)
			plan, _, err = GiveAffiliateSignupGift(c1.Id, r.Id, shared, true)
			require.NoError(t, err)
			require.NotNil(t, plan)
			c2 := registerAffiliateTestUser(t, "aff_c2", o.AffCode)
			_, _, err = GiveAffiliateSignupGift(c2.Id, o.Id, shared, true)
			require.NoError(t, err)
			c3 := registerAffiliateTestUser(t, "aff_c3", o.AffCode)
			_, _, err = GiveAffiliateSignupGift(c3.Id, o.Id, shared, true)
			require.NoError(t, err)
			for _, user := range []*User{c2, c3} {
				assert.Zero(t, wallet(user))
				payAffiliateTestTopUp(t, user.Id, 10, PaymentProviderEpay)
				_, err = PayInviteeBonus(user.Id)
				require.NoError(t, err)
			}
			assert.Equal(t, bonus, wallet(c2))
			assert.Zero(t, wallet(c3))
			var withheld AffiliateSignupGift
			require.NoError(t, DB.Where("user_id = ?", c3.Id).First(&withheld).Error)
			assert.Equal(t, AffiliateSignupGiftIpUsed, withheld.Status)

			// O earns no commission on A, and no bonus until A has paid at
			// least the bonus: ¥3 is not enough, ¥3 more is.
			payAffiliateTestTopUp(t, a.Id, 3, PaymentProviderEpay)
			consumeAffiliateTestQuota(t, a.Id, 3)
			settleAffiliateTestUser(t, a.Id)
			assert.Empty(t, affiliateTestCredits(t, a.Id), "an inviter on the bonus earns no commission")
			assert.Equal(t, []int{a.Id, c2.Id, c3.Id}, due())
			given, err := PayAffiliateInviteBonus(a.Id)
			require.NoError(t, err)
			assert.False(t, given)
			assert.Zero(t, wallet(o))
			payAffiliateTestTopUp(t, a.Id, 9, PaymentProviderOffline)
			given, err = PayAffiliateInviteBonus(a.Id)
			require.NoError(t, err)
			assert.False(t, given, "an offline payment from before they counted does not count")
			payAffiliateTestTopUp(t, a.Id, 3, PaymentProviderEpay)

			// Concurrent runs pay once.
			var wg sync.WaitGroup
			var paid sync.Map
			for i := range 6 {
				wg.Go(func() {
					given, err := PayAffiliateInviteBonus(a.Id)
					assert.NoError(t, err)
					paid.Store(i, given)
				})
			}
			wg.Wait()
			count := 0
			paid.Range(func(_, value any) bool {
				if value.(bool) {
					count++
				}
				return true
			})
			assert.Equal(t, 1, count)
			assert.Equal(t, bonus, wallet(o))
			assert.Equal(t, AffiliateInviteBonusGiven, bonusStatus(a))
			assert.Equal(t, []int{c2.Id, c3.Id}, due(), "A is paid and B's inviter is on the commission")

			// An inviter who shares an address with the invitee gets nothing,
			// for good; an exempt inviter is paid.
			for i, user := range []*User{o, c2} {
				require.NoError(t, DB.Create(&UserSession{
					SID: fmt.Sprintf("aff-session-%d", i), UserID: user.Id, Status: "active", RefreshHash: common.GetRandomString(64),
					LoginMethod: "password", IP: "192.0.2.77",
				}).Error)
			}
			given, err = PayAffiliateInviteBonus(c2.Id)
			require.NoError(t, err)
			assert.False(t, given)
			assert.Equal(t, AffiliateInviteBonusSelfInvited, bonusStatus(c2))
			assert.Equal(t, bonus, wallet(o))
			require.NoError(t, SetAffiliateAddressExemption(o.Id, true, 1))
			given, err = PayAffiliateInviteBonus(c2.Id)
			require.NoError(t, err)
			assert.False(t, given, "a withheld bonus is never paid later")
			payAffiliateTestTopUp(t, byEmail.Id, 5, PaymentProviderEpay)
			given, err = PayAffiliateInviteBonus(byEmail.Id)
			require.NoError(t, err)
			assert.True(t, given, "the inviter's bonus does not depend on the invitee's")
			assert.Equal(t, 2*bonus, wallet(o))
			earned, err := SumAffiliateInviteBonuses(o.Id)
			require.NoError(t, err)
			assert.EqualValues(t, 2*bonus, earned, "the withheld bonus is not counted")

			// With the program off, or the bonus at 0, nothing is given.
			c4 := registerAffiliateTestUser(t, "aff_c4", o.AffCode)
			payAffiliateTestTopUp(t, c4.Id, 10, PaymentProviderEpay)
			setting.Enabled = false
			given, err = PayAffiliateInviteBonus(c4.Id)
			require.NoError(t, err)
			assert.False(t, given)
			setting.Enabled = true
			setting.InviteBonus = 0
			given, err = PayAffiliateInviteBonus(c4.Id)
			require.NoError(t, err)
			assert.False(t, given)
			c5 := registerAffiliateTestUser(t, "aff_c5", o.AffCode)
			_, _, err = GiveAffiliateSignupGift(c5.Id, o.Id, "198.51.100.60", true)
			require.NoError(t, err)
			assert.Zero(t, wallet(c5))
			assert.Empty(t, bonusStatus(c4))
		})
	}
}

// The invitee's own bonus waits for the payment that earns their inviter's,
// and is given once.
func TestInviteeBonusWaitsForPaymentDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			useAffiliateTestDB(t, dialect)
			setting := operation_setting.GetAffiliateSetting()
			setting.InviteBonus = 5
			bonus := 5 * affiliateDollar
			inviter := registerAffiliateTestUser(t, "aff_inviter", "")
			require.NoError(t, EnsureDefaultAffiliate(inviter.Id))
			signUp := func(name string, viaOAuth bool) *User {
				t.Helper()
				user := registerAffiliateTestUser(t, name, inviter.AffCode)
				_, _, err := GiveAffiliateSignupGift(user.Id, inviter.Id, "198.51.100.1", viaOAuth)
				require.NoError(t, err)
				return user
			}
			// settle runs the invitee's side and returns their wallet and the
			// gift's status.
			settle := func(user *User) (int, string) {
				t.Helper()
				_, err := PayInviteeBonus(user.Id)
				require.NoError(t, err)
				var row User
				require.NoError(t, DB.Select("quota").First(&row, user.Id).Error)
				var gift AffiliateSignupGift
				require.NoError(t, DB.Where("user_id = ?", user.Id).Limit(1).Find(&gift).Error)
				return row.Quota, gift.Status
			}
			assertSettles := func(user *User, wantQuota int, wantStatus string, reason string) {
				t.Helper()
				quota, status := settle(user)
				assert.Equal(t, wantQuota, quota, reason)
				assert.Equal(t, wantStatus, status, reason)
			}
			due := func() []int {
				t.Helper()
				ids, err := InviteeBonusesDue(0, 100)
				require.NoError(t, err)
				return ids
			}

			// Nothing at sign-up, below the amount, or for a refunded order.
			a := signUp("aff_a", true)
			assertSettles(a, 0, AffiliateSignupGiftPending, "no payment")
			assert.Empty(t, due())
			payAffiliateTestTopUp(t, a.Id, 4.99, PaymentProviderEpay)
			require.NoError(t, DB.Create(&TopUp{UserId: a.Id, Money: 100, Status: common.TopUpStatusRefunded, PaymentProvider: PaymentProviderEpay, TradeNo: "aff-refunded"}).Error)
			assert.Equal(t, []int{a.Id}, due())
			assertSettles(a, 0, AffiliateSignupGiftPending, "¥4.99 kept is below ¥5")

			// At ¥5 in total, concurrent runs give it once; so do later
			// payments and a repeated sign-up.
			payAffiliateTestTopUp(t, a.Id, 0.01, PaymentProviderEpay)
			signedUp := common.GetTimestamp() - 40*24*60*60
			require.NoError(t, DB.Model(&AffiliateSignupGift{}).Where("user_id = ?", a.Id).Update("created_at", signedUp).Error)
			var wg sync.WaitGroup
			var paid atomic.Int32
			for range 6 {
				wg.Go(func() {
					given, err := PayInviteeBonus(a.Id)
					assert.NoError(t, err)
					if given {
						paid.Add(1)
					}
				})
			}
			wg.Wait()
			assert.EqualValues(t, 1, paid.Load())
			assertSettles(a, bonus, AffiliateSignupGiftGiven, "given once")
			payAffiliateTestTopUp(t, a.Id, 50, PaymentProviderEpay)
			_, _, err := GiveAffiliateSignupGift(a.Id, inviter.Id, "198.51.100.2", true)
			require.NoError(t, err)
			assertSettles(a, bonus, AffiliateSignupGiftGiven, "never again")
			assert.Empty(t, due())

			// A refund after it was given leaves it, as it leaves the
			// inviter's.
			require.NoError(t, DB.Model(&TopUp{}).Where("user_id = ?", a.Id).Update("status", common.TopUpStatusRefunded).Error)
			assertSettles(a, bonus, AffiliateSignupGiftGiven, "a later refund")

			// Sign-ups from before the bonus waited: one that received it, one
			// it was withheld from, and one without a row get nothing more.
			for _, old := range []struct{ name, status string }{
				{"aff_given", AffiliateSignupGiftGiven}, {"aff_withheld", AffiliateSignupGiftIpUsed}, {"aff_norow", ""},
			} {
				user := registerAffiliateTestUser(t, old.name, inviter.AffCode)
				if old.status != "" {
					require.NoError(t, DB.Create(&AffiliateSignupGift{UserId: user.Id, InviterId: inviter.Id, Quota: int64(bonus), Status: old.status}).Error)
				}
				payAffiliateTestTopUp(t, user.Id, 10, PaymentProviderEpay)
				assertSettles(user, 0, old.status, old.name)
			}

			// An email sign-up who pays still receives nothing.
			byEmail := signUp("aff_mail", false)
			payAffiliateTestTopUp(t, byEmail.Id, 10, PaymentProviderEpay)
			assertSettles(byEmail, 0, AffiliateSignupGiftEmailSignup, "an email sign-up")

			// A domain blocked after the sign-up withholds it for good.
			blocked := signUp("aff_blocked", true)
			require.NoError(t, DB.Model(&User{}).Where("id = ?", blocked.Id).Update("email", "x@farm.example.com").Error)
			payAffiliateTestTopUp(t, blocked.Id, 10, PaymentProviderEpay)
			setting.GiftBlockedEmailDomains = "farm.example.com"
			assertSettles(blocked, 0, AffiliateSignupGiftEmailBlocked, "a blocked domain")
			setting.GiftBlockedEmailDomains = ""
			assertSettles(blocked, 0, AffiliateSignupGiftEmailBlocked, "unblocked later")

			// The limits count gifts by when they were given, not by the
			// sign-up: A signed up 40 days ago and was paid just now, which,
			// with aff_given's, fills an address limit and a daily cap of 2.
			require.NoError(t, DB.Model(&AffiliateSignupGift{}).Where("status = ?", AffiliateSignupGiftGiven).Update("ip", "198.51.100.1").Error)
			for _, limit := range []struct {
				name, status string
				value        *int
			}{
				{"aff_ip", AffiliateSignupGiftIpUsed, &setting.GiftIpLimit},
				{"aff_cap", AffiliateSignupGiftCapReached, &setting.GiftDailyCap},
			} {
				user := signUp(limit.name, true)
				payAffiliateTestTopUp(t, user.Id, 10, PaymentProviderEpay)
				*limit.value = 2
				assertSettles(user, 0, limit.status, limit.name)
				*limit.value = 0
			}

			// Concurrent payments of one inviter's invitees count the cap one
			// at a time: two were given above, so two of six are.
			setting.GiftDailyCap = 4
			users := make([]*User, 6)
			for i := range users {
				users[i] = signUp(fmt.Sprintf("aff_cap%d", i), true)
				payAffiliateTestTopUp(t, users[i].Id, 10, PaymentProviderEpay)
			}
			paid.Store(0)
			for _, user := range users {
				wg.Go(func() {
					given, err := PayInviteeBonus(user.Id)
					assert.NoError(t, err)
					if given {
						paid.Add(1)
					}
				})
			}
			wg.Wait()
			assert.EqualValues(t, 2, paid.Load())
			setting.GiftDailyCap = 0

			// While the program or the bonus is off, the inviter is disabled
			// or has no invite rights, or the invitee is disabled, it waits.
			c := signUp("aff_c", true)
			payAffiliateTestTopUp(t, c.Id, 10, PaymentProviderEpay)
			setting.Enabled = false
			assertSettles(c, 0, AffiliateSignupGiftPending, "the program is off")
			setting.Enabled, setting.InviteBonus = true, 0
			assertSettles(c, 0, AffiliateSignupGiftPending, "the bonus is off")
			setting.InviteBonus = 5
			for _, user := range []*User{inviter, c} {
				require.NoError(t, DB.Model(&User{}).Where("id = ?", user.Id).Update("status", common.UserStatusDisabled).Error)
				assertSettles(c, 0, AffiliateSignupGiftPending, "a disabled account")
				require.NoError(t, DB.Model(&User{}).Where("id = ?", user.Id).Update("status", common.UserStatusEnabled).Error)
			}
			require.NoError(t, DB.Model(&Affiliate{}).Where("user_id = ?", inviter.Id).Update("rate", 0).Error)
			assertSettles(c, 0, AffiliateSignupGiftPending, "no invite rights")
			require.NoError(t, DB.Model(&Affiliate{}).Where("user_id = ?", inviter.Id).Update("rate", 10).Error)
			assertSettles(c, bonus, AffiliateSignupGiftGiven, "all restored")
		})
	}
}

func TestAffiliateCodeBonusDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			useAffiliateTestDB(t, dialect)
			// Iskra's terms: the program is off and a unit of quota display
			// currency costs 82 rubles.
			setting := operation_setting.GetAffiliateSetting()
			setting.Enabled, setting.InviteBonus, setting.GiftIpLimit = false, 5, 2
			setting.GiftBlockedEmailDomains = "mailinator.com"
			setting.CodeBonuses = "wang 50"
			operation_setting.Price = 82
			const fiftyRubles = 304879 // 50 / 82 * 500000, rounded up

			wang := registerAffiliateTestUser(t, "aff_wang", "")
			_, err := SetUserAffCode(wang.Id, "wang")
			require.NoError(t, err)
			other := registerAffiliateTestUser(t, "aff_other", "")
			signUp := func(name string, inviter *User, ip string, viaOAuth bool) (int, string) {
				t.Helper()
				require.NoError(t, DB.First(inviter, inviter.Id).Error)
				user := registerAffiliateTestUser(t, name, inviter.AffCode)
				require.Equal(t, inviter.Id, user.InviterId)
				for range 2 {
					plan, _, err := GiveAffiliateSignupGift(user.Id, inviter.Id, ip, viaOAuth)
					require.NoError(t, err)
					require.Nil(t, plan)
				}
				require.NoError(t, DB.First(user, user.Id).Error)
				var gift AffiliateSignupGift
				if err := DB.Where("user_id = ?", user.Id).First(&gift).Error; err != nil {
					return user.Quota, ""
				}
				return user.Quota, gift.Status
			}

			// An email sign-up with the listed code receives its amount once;
			// another code gives nothing.
			quota, status := signUp("aff_mail", wang, "198.51.100.1", false)
			assert.Equal(t, fiftyRubles, quota)
			assert.Equal(t, AffiliateSignupGiftGiven, status)
			quota, status = signUp("aff_none", other, "198.51.100.2", true)
			assert.Zero(t, quota)
			assert.Empty(t, status)

			// The address limit holds.
			quota, _ = signUp("aff_same1", wang, "198.51.100.1", true)
			assert.Equal(t, fiftyRubles, quota)
			quota, status = signUp("aff_same2", wang, "198.51.100.1", false)
			assert.Zero(t, quota)
			assert.Equal(t, AffiliateSignupGiftIpUsed, status)

			// With the program on, the code's amount replaces the invite bonus
			// and the rule against email sign-ups; other codes keep both.
			setting.Enabled = true
			quota, _ = signUp("aff_on", wang, "198.51.100.3", false)
			assert.Equal(t, fiftyRubles, quota)
			quota, status = signUp("aff_on_mail", other, "198.51.100.4", false)
			assert.Zero(t, quota)
			assert.Equal(t, AffiliateSignupGiftEmailSignup, status)

			// Concurrent sign-ups count the daily cap one at a time: three were
			// given above, so two of six are.
			setting.Enabled, setting.GiftDailyCap = false, 5
			users := make([]*User, 6)
			for i := range users {
				users[i] = registerAffiliateTestUser(t, fmt.Sprintf("aff_cap%d", i), "wang")
			}
			var wg sync.WaitGroup
			for i, user := range users {
				wg.Go(func() {
					_, _, err := GiveAffiliateSignupGift(user.Id, wang.Id, fmt.Sprintf("203.0.113.%d", i), false)
					assert.NoError(t, err)
				})
			}
			wg.Wait()
			var given int64
			require.NoError(t, DB.Model(&AffiliateSignupGift{}).Where("inviter_id = ? AND status = ?", wang.Id, AffiliateSignupGiftGiven).Count(&given).Error)
			assert.EqualValues(t, 5, given)

			// A disabled owner's code gives nothing.
			setting.GiftDailyCap = 0
			require.NoError(t, DB.Model(&User{}).Where("id = ?", wang.Id).Update("status", common.UserStatusDisabled).Error)
			quota, status = signUp("aff_disabled", wang, "198.51.100.5", false)
			assert.Zero(t, quota)
			assert.Empty(t, status)
		})
	}
}
