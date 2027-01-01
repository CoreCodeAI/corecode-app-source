package model

import (
	"errors"
	"net"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AffiliateSignupGift records what an invitee's sign-up earned them: a
// channel's gift plan or the code's own bonus was given, the invite bonus
// waits for their payment or was given after it, or why any of them was
// withheld.
// One row per invitee keeps a user from receiving any of them twice, and the
// rows are what the per-address and per-inviter limits count.
type AffiliateSignupGift struct {
	Id        int `json:"id"`
	UserId    int `json:"user_id" gorm:"uniqueIndex"`
	InviterId int `json:"inviter_id" gorm:"index"`
	PlanId    int `json:"plan_id"` // 0 for a bonus
	// Quota is the bonus put in the invitee's wallet, 0 for a plan.
	Quota int64  `json:"quota" gorm:"type:bigint;not null;default:0"`
	Ip    string `json:"ip" gorm:"type:varchar(64);index"`
	// Network is the address's IPv4 /24 or IPv6 /64, recorded for looking
	// into farms; the per-address limit counts Ip.
	Network string `json:"network" gorm:"type:varchar(64);index"`
	Status  string `json:"status" gorm:"type:varchar(16);not null"`
	// CreatedAt is when the gift was given or withheld: the sign-up, or for
	// an invite bonus that waited, its settlement. The limits and the
	// statistics count gifts by it.
	CreatedAt int64 `json:"created_at" gorm:"autoCreateTime;index"`
}

const (
	AffiliateSignupGiftGiven = "gifted"
	// AffiliateSignupGiftPending is an invite bonus waiting for the invitee
	// to pay (PayInviteeBonus).
	AffiliateSignupGiftPending      = "pending"
	AffiliateSignupGiftIpUsed       = "ip_used"
	AffiliateSignupGiftCapReached   = "cap_reached"
	AffiliateSignupGiftEmailBlocked = "email_blocked"
	AffiliateSignupGiftEmailSignup  = "email_signup"

	// affiliateSignupGiftWindow is how far back the per-inviter daily cap
	// looks.
	affiliateSignupGiftWindow = 24 * 60 * 60
	// affiliateGiftAddressWindow is how far back the per-address limit looks.
	affiliateGiftAddressWindow = 30 * 24 * 60 * 60
)

// GiveAffiliateSignupGift gives a user who just signed up with an invite
// code their inviter's sign-up gift: a promotion channel tier's gift plan,
// free. For an inviter on the bonus reward it records InviteBonus as pending,
// and PayInviteeBonus gives it once the user has paid. It returns the plan and
// the subscription when a plan was given, and nils otherwise: a bonus was
// given or recorded, the inviter has nothing to give, the user was already
// handled, or a limit withheld the gift.
//
// A code on CodeBonuses gives its own amount instead, whatever its owner's
// terms and with the program off.
//
// Only a sign-up through an OAuth provider, such as Google or linux.do,
// receives an inviter's gift: an email address costs a farm far less than one
// of those accounts. A code's own bonus goes to email sign-ups too, because an
// administrator listed the code and its amount. The other limits hold for
// both. They are an address that already received
// GiftIpLimit gifts of any kind in the last 30 days, an inviter whose
// invitees already received GiftDailyCap gifts in the last 24 hours, and an
// address domain on GiftBlockedEmailDomains. The first two count gifts given,
// so a pending bonus meets them when it is paid. A withheld gift is recorded with
// its reason and never given later. The inviter's affiliate row, or their user
// row for a code's bonus, is locked first, so concurrent sign-ups through one
// inviter count the cap one at a time.
func GiveAffiliateSignupGift(userId int, inviterId int, ip string, viaOAuth bool) (*SubscriptionPlan, *UserSubscription, error) {
	setting := operation_setting.GetAffiliateSetting()
	if userId <= 0 || inviterId <= 0 || !setting.Enabled && setting.CodeBonuses == "" {
		return nil, nil, nil
	}
	if len(ip) > 64 {
		ip = ip[:64]
	}
	var plan *SubscriptionPlan
	var subscription *UserSubscription
	var bonus int
	var invitee User
	var inviter User
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		if bonus, err = lockCodeBonusWithTx(tx, inviterId); err != nil {
			return err
		}
		codeBonus := bonus > 0
		if !codeBonus {
			if !setting.Enabled {
				return nil
			}
			var affiliate Affiliate
			if err := lockForUpdate(tx).Where("user_id = ?", inviterId).First(&affiliate).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				return err
			}
			plan, err = affiliateGiftPlanWithTx(tx, inviterId)
			if err != nil {
				return err
			}
			if plan == nil {
				if affiliate.Tier != "" || affiliate.Reward == AffiliateRewardCommission || affiliate.Rate <= 0 {
					return nil
				}
				if bonus, err = AffiliateInviteBonusQuota(); err != nil || bonus <= 0 {
					return err
				}
			}
		}
		if err := tx.Select("id", "username", "status").Where("id = ?", inviterId).First(&inviter).Error; err != nil {
			return err
		}
		if inviter.Status != common.UserStatusEnabled {
			plan, bonus = nil, 0
			return nil
		}
		if err := lockForUpdate(tx).Select("id", "username", "email", "inviter_id").Where("id = ?", userId).First(&invitee).Error; err != nil {
			return err
		}
		if invitee.InviterId != inviterId {
			plan, bonus = nil, 0
			return nil
		}

		var status string
		switch {
		case !viaOAuth && !codeBonus:
			status = AffiliateSignupGiftEmailSignup
		case setting.GiftEmailDomainBlocked(invitee.Email):
			status = AffiliateSignupGiftEmailBlocked
		case plan == nil && !codeBonus:
			status = AffiliateSignupGiftPending
		default:
			if status, err = signupGiftLimitWithTx(tx, inviterId, ip); err != nil {
				return err
			}
		}

		gift := AffiliateSignupGift{
			UserId:    userId,
			InviterId: inviterId,
			Ip:        ip,
			Network:   signupGiftNetwork(ip),
			Status:    status,
		}
		if plan != nil {
			gift.PlanId = plan.Id
		} else {
			gift.Quota = int64(bonus)
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&gift)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || status != AffiliateSignupGiftGiven {
			if result.RowsAffected == 1 && status != AffiliateSignupGiftPending {
				common.SysLog(common.LogText("withheld the sign-up gift of user %d invited by %d: %s", userId, inviterId, status))
			}
			plan, bonus = nil, 0
			return nil
		}
		if plan == nil {
			return creditTopUpQuota(tx, userId, bonus, nil)
		}
		subscription, err = CreateUserSubscriptionFromPlanTx(tx, userId, plan, SubscriptionSourceAffiliateGift)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if bonus > 0 {
		syncCreditUserQuotaCache(userId, bonus, common.LogText("invite bonus"))
		RecordLog(userId, LogTypeSystem, common.NewMessage("Invitation bonus {{quota}}", map[string]any{"quota": logger.FormatQuota(bonus)}))
		return nil, nil, nil
	}
	if plan == nil || subscription == nil {
		return nil, nil, nil
	}
	if subscription.PrevUserGroup != "" {
		refreshSubscriptionUserGroupCache(userId, common.LogText("affiliate sign-up gift"))
	}
	RecordLog(userId, LogTypeSystem, common.NewMessage("Your inviter gave you the plan {{plan}}", map[string]any{"plan": plan.Title}))
	RecordLog(inviterId, LogTypeSystem, common.NewMessage("You gave {{user}} the plan {{plan}}", map[string]any{"user": invitee.Username, "plan": plan.Title}))
	return plan, subscription, nil
}

// signupGiftLimitWithTx is AffiliateSignupGiftGiven when one more gift may be
// given now to a sign-up from ip through the inviter, or the limit that
// withholds it. The caller holds the inviter's lock.
func signupGiftLimitWithTx(tx *gorm.DB, inviterId int, ip string) (string, error) {
	setting := operation_setting.GetAffiliateSetting()
	if ip != "" && setting.GiftIpLimit > 0 {
		var sameAddress int64
		if err := tx.Model(&AffiliateSignupGift{}).Where("ip = ? AND status = ? AND created_at >= ?", ip, AffiliateSignupGiftGiven, common.GetTimestamp()-affiliateGiftAddressWindow).
			Count(&sameAddress).Error; err != nil {
			return "", err
		}
		if sameAddress >= int64(setting.GiftIpLimit) {
			return AffiliateSignupGiftIpUsed, nil
		}
	}
	if setting.GiftDailyCap > 0 {
		var given int64
		if err := tx.Model(&AffiliateSignupGift{}).Where("inviter_id = ? AND status = ? AND created_at >= ?", inviterId, AffiliateSignupGiftGiven, common.GetTimestamp()-affiliateSignupGiftWindow).
			Count(&given).Error; err != nil {
			return "", err
		}
		if given >= int64(setting.GiftDailyCap) {
			return AffiliateSignupGiftCapReached, nil
		}
	}
	return AffiliateSignupGiftGiven, nil
}

// lockCodeBonusWithTx is the quota CodeBonuses gives a sign-up with the
// inviter's code, 0 when the code is not listed. It locks the inviter's user
// row when the code is. The quota is rounded up, so the wallet never shows less
// than the listed amount.
func lockCodeBonusWithTx(tx *gorm.DB, inviterId int) (int, error) {
	setting := operation_setting.GetAffiliateSetting()
	if setting.CodeBonuses == "" {
		return 0, nil
	}
	var inviter User
	if err := tx.Select("id", "aff_code").Where("id = ?", inviterId).First(&inviter).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	amount := setting.CodeBonus(inviter.AffCode)
	if amount <= 0 {
		return 0, nil
	}
	if err := lockForUpdate(tx).Select("id").Where("id = ?", inviterId).First(&User{}).Error; err != nil {
		return 0, err
	}
	return common.WalletQuotaFromDecimalStrict(
		decimal.NewFromFloat(amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Div(affiliatePrice()).Ceil(),
	)
}

// signupGiftNetwork is an address's IPv4 /24 or IPv6 /64. An address that
// does not parse is its own network.
func signupGiftNetwork(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ip
	}
	if v4 := parsed.To4(); v4 != nil {
		return (&net.IPNet{IP: v4.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}).String()
	}
	return (&net.IPNet{IP: parsed.Mask(net.CIDRMask(64, 128)), Mask: net.CIDRMask(64, 128)}).String()
}
