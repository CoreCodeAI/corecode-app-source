package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/bytedance/gopkg/util/gopool"
)

const (
	affiliateSettleTickInterval = time.Hour
	affiliateSettleBatchSize    = 300
)

var (
	affiliateSettleOnce    sync.Once
	affiliateSettleRunning atomic.Bool
)

// StartAffiliateSettlementTask settles invite commission and invite bonuses
// every hour on the master node. Both are idempotent per invitee, so a second
// instance running it would pay nothing twice.
func StartAffiliateSettlementTask() {
	affiliateSettleOnce.Do(func() {
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			logger.LogInfo(context.Background(), common.LogText("affiliate settlement task started: tick=%s", affiliateSettleTickInterval))
			ticker := time.NewTicker(affiliateSettleTickInterval)
			defer ticker.Stop()

			RunAffiliateSettlementOnce()
			for range ticker.C {
				RunAffiliateSettlementOnce()
			}
		})
	})
}

// RunAffiliateSettlementOnce starts counting for invitees that have no
// referral yet, settles every invitee whose consumption grew, and gives the
// invite bonus to inviters whose invitees have paid and to those invitees. With the program off it
// still moves the marks, so consumption while it was off never earns
// commission later, and it gives no bonus.
func RunAffiliateSettlementOnce() {
	if !affiliateSettleRunning.CompareAndSwap(false, true) {
		return
	}
	defer affiliateSettleRunning.Store(false)

	ctx := context.Background()
	if operation_setting.GetAffiliateSetting().Enabled {
		for {
			started, err := model.StartMissingAffiliateReferrals(affiliateSettleBatchSize)
			if err != nil {
				logger.LogWarn(ctx, common.LogText("affiliate referral start failed: %v", err))
				return
			}
			if started < affiliateSettleBatchSize {
				break
			}
		}
	}
	settled, credited, afterId := 0, 0, 0
	for {
		userIds, next, err := model.AffiliateReferralsToSettle(afterId, affiliateSettleBatchSize)
		if err != nil {
			logger.LogWarn(ctx, common.LogText("affiliate settlement query failed: %v", err))
			return
		}
		for _, userId := range userIds {
			paid, err := model.SettleAffiliateReferral(userId)
			if err != nil {
				logger.LogWarn(ctx, common.LogText("affiliate settlement failed for user %d: %v", userId, err))
				continue
			}
			settled++
			if paid {
				credited++
			}
		}
		if len(userIds) < affiliateSettleBatchSize {
			break
		}
		afterId = next
	}
	if settled > 0 {
		logger.LogInfo(ctx, common.LogText("affiliate settlement: settled=%d credited=%d", settled, credited))
	}
	if !operation_setting.GetAffiliateSetting().Enabled {
		return
	}
	payInviteBonuses(ctx, "inviters", model.AffiliateInviteBonusesDue, model.PayAffiliateInviteBonus)
	payInviteBonuses(ctx, "invitees", model.InviteeBonusesDue, model.PayInviteeBonus)
}

// payInviteBonuses gives one side's invite bonus for every invitee due. The
// two sides run separately, so one side's failure leaves the other's paid and
// is retried the next hour.
func payInviteBonuses(ctx context.Context, side string, due func(afterId int, limit int) ([]int, error), pay func(userId int) (bool, error)) {
	bonuses, afterId := 0, 0
	for {
		userIds, err := due(afterId, affiliateSettleBatchSize)
		if err != nil {
			logger.LogWarn(ctx, common.LogText("affiliate invite bonus query failed: %v", err))
			return
		}
		for _, userId := range userIds {
			given, err := pay(userId)
			if err != nil {
				logger.LogWarn(ctx, common.LogText("affiliate invite bonus failed for user %d: %v", userId, err))
				continue
			}
			if given {
				bonuses++
			}
		}
		if len(userIds) < affiliateSettleBatchSize {
			break
		}
		afterId = userIds[len(userIds)-1]
	}
	if bonuses > 0 {
		logger.LogInfo(ctx, common.LogText("affiliate invite bonus: side=%s given=%d", side, bonuses))
	}
}
