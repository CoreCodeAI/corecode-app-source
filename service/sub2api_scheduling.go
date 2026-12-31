package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
)

const sub2APISchedulingTimeout = 10 * time.Second

// Sub2APIAccountSchedule is the scheduling switch after a change, with the
// availability the raw Sub2API account reports at that moment.
type Sub2APIAccountSchedule struct {
	ID           int64      `json:"id"`
	Schedulable  bool       `json:"schedulable"`
	Available    bool       `json:"available"`
	Blocked      string     `json:"blocked,omitempty"`
	BlockedUntil *time.Time `json:"blocked_until,omitempty"`
}

func (c sub2APIQuotaClient) setAccountSchedulable(ctx context.Context, accountID int64, schedulable bool) (sub2APIInventoryAccount, error) {
	ctx, cancel := context.WithTimeout(ctx, sub2APISchedulingTimeout)
	defer cancel()
	body, err := common.Marshal(struct {
		Schedulable bool `json:"schedulable"`
	}{schedulable})
	if err != nil {
		return sub2APIInventoryAccount{}, err
	}
	var changed struct {
		ID int64 `json:"id"`
	}
	if err := c.call(ctx, http.MethodPost, fmt.Sprintf("/accounts/%d/schedulable", accountID), body, &changed); err != nil {
		return sub2APIInventoryAccount{}, err
	}
	if changed.ID != accountID {
		return sub2APIInventoryAccount{}, errors.New("Sub2API scheduling response named another account")
	}
	var account sub2APIInventoryAccount
	if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/accounts/%d", accountID), nil, &account); err != nil {
		return sub2APIInventoryAccount{}, err
	}
	if account.ID != accountID || account.Schedulable != schedulable {
		return sub2APIInventoryAccount{}, errors.New("Sub2API scheduling change was not confirmed")
	}
	return account, nil
}

func explainSub2APISchedulingError(err error) error {
	common.SysError("Sub2API scheduling request failed: " + err.Error())
	var status sub2APIStatusError
	if !errors.As(err, &status) {
		return common.NewMessage("Sub2API did not confirm the scheduling change. Check the scheduling state again before retrying.")
	}
	switch status {
	case http.StatusForbidden:
		return common.NewMessage("The Sub2API key cannot change scheduling. Grant it accounts.status in Sub2API.")
	case http.StatusNotFound:
		return common.NewMessage("Sub2API has no such account, or the key cannot change it.")
	default:
		return common.NewMessage("Sub2API refused the request (HTTP {{status}}).", map[string]any{"status": int(status)})
	}
}

// patchSub2APIQuotaScheduling reflects a confirmed switch in the shared
// snapshot so every open page and a reload see it before the next collection.
func patchSub2APIQuotaScheduling(ctx context.Context, schedule Sub2APIAccountSchedule) {
	if !common.RedisEnabled || common.RDB == nil {
		return
	}
	for range 3 {
		err := common.RDB.Watch(ctx, func(tx *redis.Tx) error {
			raw, err := tx.Get(ctx, sub2APIQuotaKey).Result()
			if errors.Is(err, redis.Nil) {
				return nil
			}
			if err != nil {
				return err
			}
			var snapshot sub2APIQuotaSnapshot
			if err := common.Unmarshal([]byte(raw), &snapshot); err != nil {
				return err
			}
			changed := false
			for i := range snapshot.Accounts {
				if snapshot.Accounts[i].ID != schedule.ID {
					continue
				}
				schedulable := schedule.Schedulable
				snapshot.Accounts[i].Schedulable = &schedulable
				snapshot.Accounts[i].Available = schedule.Available
				snapshot.Accounts[i].Blocked = schedule.Blocked
				snapshot.Accounts[i].BlockedTill = schedule.BlockedUntil
				changed = true
				break
			}
			if !changed {
				return nil
			}
			encoded, err := common.Marshal(&snapshot)
			if err != nil {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Set(ctx, sub2APIQuotaKey, encoded, 0)
				return nil
			})
			return err
		}, sub2APIQuotaKey)
		if errors.Is(err, redis.TxFailedErr) {
			continue
		}
		if err != nil {
			common.SysError("Sub2API quota snapshot scheduling update failed: " + err.Error())
		}
		return
	}
	common.SysError("Sub2API quota snapshot scheduling update conflicted")
}

// SetSub2APIAccountSchedulable flips Sub2API's raw scheduling switch and reads
// the account back before reporting the state the console should show.
func SetSub2APIAccountSchedulable(ctx context.Context, accountID int64, schedulable bool) (Sub2APIAccountSchedule, error) {
	client := newSub2APIQuotaClient(sub2APIQuotaCredential())
	if !strings.HasPrefix(client.key, "adm_sc_") {
		return Sub2APIAccountSchedule{}, common.NewMessage("Sub2API is not configured.")
	}
	account, err := client.setAccountSchedulable(ctx, accountID, schedulable)
	if err != nil {
		return Sub2APIAccountSchedule{}, explainSub2APISchedulingError(err)
	}
	reason, until := account.blocked(time.Now())
	schedule := Sub2APIAccountSchedule{
		ID: account.ID, Schedulable: account.Schedulable,
		Available: reason == "", Blocked: reason, BlockedUntil: until,
	}
	patchSub2APIQuotaScheduling(ctx, schedule)
	if common.RedisEnabled && common.RDB != nil {
		// Collect the full snapshot at the next tick instead of waiting out the
		// five-minute claim.
		common.RDB.Del(ctx, sub2APIQuotaKey+":claim")
	}
	return schedule, nil
}
