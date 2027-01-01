package model

import (
	"fmt"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"

	"gorm.io/gorm"
)

// CoreCode addition: card testers register throwaway accounts and try stolen
// cards on their checkout pages, so an account that has never paid may hold
// only a few unpaid bank card orders a day.

const (
	unpaidCardOrderLimit  = 3
	unpaidCardOrderWindow = 24 * 60 * 60
)

// ErrUnpaidCardOrderLimit refuses a card order over the limit.
var ErrUnpaidCardOrderLimit error = common.NewMessage(
	"You have {{count}} unpaid bank card orders from the last 24 hours, so another one cannot be opened. Pay with Alipay or WeChat Pay instead, or try again later.",
	map[string]any{"count": unpaidCardOrderLimit})

// cardPaymentMethods lists the order payment methods whose checkout page can
// take a bank card. Plain "stripe" offers every method Stripe enables, cards
// among them. Dodo counts unless DodoPaymentsMethodTypes leaves cards out.
func cardPaymentMethods() []string {
	methods := []string{PaymentMethodStripe, PaymentMethodStripeCard, PaymentMethodCreem, PaymentMethodWaffo, PaymentMethodWaffoPancake}
	types := setting.GetDodoPaymentsMethodTypes()
	if len(types) == 0 || slices.Contains(types, "credit") || slices.Contains(types, "debit") {
		methods = append(methods, PaymentMethodDodoPayments)
	}
	return methods
}

// InsertTopUpWithinCardLimit inserts a pending top-up, or returns
// ErrUnpaidCardOrderLimit. Call it before the customer can reach the order's
// checkout page.
func InsertTopUpWithinCardLimit(topUp *TopUp) error {
	return insertWithinCardLimit(topUp.UserId, topUp.PaymentMethod, topUp)
}

// InsertSubscriptionOrderWithinCardLimit is InsertTopUpWithinCardLimit for a
// plan order.
func InsertSubscriptionOrderWithinCardLimit(order *SubscriptionOrder) error {
	if order.CreateTime == 0 {
		order.CreateTime = common.GetTimestamp()
	}
	return insertWithinCardLimit(order.UserId, order.PaymentMethod, order)
}

// DeleteUnopened removes a pending order whose checkout page was never
// created, so it takes no place in the card limit.
func (topUp *TopUp) DeleteUnopened() error {
	return DB.Where("status = ?", common.TopUpStatusPending).Delete(topUp).Error
}

// DeleteUnopened removes a pending plan order whose checkout page was never
// created.
func (o *SubscriptionOrder) DeleteUnopened() error {
	return DB.Where("status = ?", common.TopUpStatusPending).Delete(o).Error
}

// insertWithinCardLimit counts and inserts in one transaction holding the
// user's row, so concurrent requests, on either server of a release, cannot
// both take the last place.
func insertWithinCardLimit(userId int, paymentMethod string, order any) error {
	methods := cardPaymentMethods()
	if !slices.Contains(methods, paymentMethod) {
		return DB.Create(order).Error
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id").Where("id = ?", userId).First(&user).Error; err != nil {
			return fmt.Errorf("lock user %d: %w", userId, err)
		}

		// A refunded order was paid. A plan bought with balance is not a
		// payment: the balance may have been a gift.
		paidStatuses := []string{common.TopUpStatusSuccess, common.TopUpStatusRefunded}
		orderTables := []any{&TopUp{}, &SubscriptionOrder{}}
		for _, table := range orderTables {
			var paid int64
			if err := tx.Model(table).
				Where("user_id = ? AND status IN ? AND (payment_provider IS NULL OR payment_provider <> ?)", userId, paidStatuses, PaymentProviderBalance).
				Count(&paid).Error; err != nil {
				return err
			}
			if paid > 0 {
				return tx.Create(order).Error
			}
		}

		cutoff := common.GetTimestamp() - unpaidCardOrderWindow
		var unpaid int64
		for _, table := range orderTables {
			var count int64
			if err := tx.Model(table).
				Where("user_id = ? AND create_time > ? AND payment_method IN ? AND status NOT IN ?", userId, cutoff, methods, paidStatuses).
				Count(&count).Error; err != nil {
				return err
			}
			unpaid += count
		}
		if unpaid >= unpaidCardOrderLimit {
			return ErrUnpaidCardOrderLimit
		}
		return tx.Create(order).Error
	})
}
