package controller

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	firstByteLimit = 200 * time.Millisecond
	slowFirstByte  = 1200 * time.Millisecond
)

// newStalledPoolRelay answers from the pool only after slowFirstByte, under a
// policy that waits firstByteLimit.
func newStalledPoolRelay(t *testing.T, retryTimes int) *refusalRelay {
	r := newRefusalRelay(t, retryTimes)
	r.delay["pool:"+opus55] = slowFirstByte
	r.prepare = func(c *gin.Context) { service.RequestPolicy(c).StreamFirstByteTimeout = firstByteLimit }
	return r
}

func TestRelayLeavesAStreamingChannelThatSendsNothing(t *testing.T) {
	r := newStalledPoolRelay(t, 3)

	started := time.Now()
	response, calls := r.send("hello", true)

	assert.Less(t, time.Since(started), slowFirstByte, "the answer does not wait for the stalled channel")
	assert.Equal(t, []string{"pool:" + opus55, "backup:" + opus55}, calls)
	assert.Contains(t, response.Body.String(), "ANSWER")
	assert.NotContains(t, response.Body.String(), "event: error")
	log, _ := r.consumeLog()
	assert.Equal(t, r.channels["backup"].Id, log.ChannelId)
	assert.Equal(t, log.Quota, r.spent(), "only the answer is charged")
}

// A slow answer beats none: the limit applies only while another channel can
// take the request over.
func TestRelayWaitsForASlowChannelNothingCanReplace(t *testing.T) {
	for name, test := range map[string]struct {
		retryTimes int
		stream     bool
		prepare    func(r *refusalRelay)
	}{
		"no other channel": {retryTimes: 3, stream: true, prepare: func(r *refusalRelay) {
			r.channels["backup"].Status = common.ChannelStatusManuallyDisabled
			r.reload()
		}},
		"no retry left": {retryTimes: 0, stream: true},
		"attempt limit reached": {retryTimes: 3, stream: true, prepare: func(r *refusalRelay) {
			limit := r.prepare
			r.prepare = func(c *gin.Context) {
				limit(c)
				service.RequestPolicy(c).RelayMaxAttempts = 1
			}
		}},
		"not streaming": {retryTimes: 3},
	} {
		t.Run(name, func(t *testing.T) {
			r := newStalledPoolRelay(t, test.retryTimes)
			if test.prepare != nil {
				test.prepare(r)
			}

			response, calls := r.send("hello", test.stream)

			assert.Equal(t, []string{"pool:" + opus55}, calls)
			assert.Contains(t, response.Body.String(), "ANSWER")
		})
	}
}

// Once every channel was tried, the last one is waited for.
func TestRelayWaitsForTheLastUntriedChannel(t *testing.T) {
	r := newStalledPoolRelay(t, 3)
	r.delay["backup:"+opus55] = 2 * firstByteLimit

	response, calls := r.send("hello", true)

	assert.Equal(t, []string{"pool:" + opus55, "backup:" + opus55}, calls)
	assert.Contains(t, response.Body.String(), "ANSWER")
}

// An exclusive channel's conversation never returns once it moves, so a slow
// answer does not move it.
func TestRelayWaitsForTheExclusiveChannelThatOwnsTheConversation(t *testing.T) {
	r := newStalledPoolRelay(t, 3)
	r.makePoolExclusive()
	r.stream = true
	pool, session := "pool:"+opus55, uuid.NewString()
	delete(r.delay, pool)
	_, calls := r.turn(911, session, openingTurn)
	assert.Equal(t, []string{pool}, calls)

	r.delay[pool] = slowFirstByte
	response, calls := r.turn(911, session, laterTurn)

	assert.Equal(t, []string{pool}, calls)
	assert.Contains(t, response.Body.String(), "ANSWER")
}

// Leaving a slow channel is a routing decision, not a reason to disable it.
func TestRelayKeepsTheChannelItLeft(t *testing.T) {
	previous := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previous })
	r := newStalledPoolRelay(t, 3)

	r.send("hello", true)

	var pool model.Channel
	assert.NoError(t, r.db.First(&pool, r.channels["pool"].Id).Error)
	assert.Equal(t, common.ChannelStatusEnabled, pool.Status)
}

// newSlowlyFailingRelay makes the pool fail only after the time that counts as
// slow.
func newSlowlyFailingRelay(t *testing.T) *refusalRelay {
	previous, previousLog := service.SlowFailure, constant.ErrorLogEnabled
	service.SlowFailure, constant.ErrorLogEnabled = 100*time.Millisecond, true
	t.Cleanup(func() { service.SlowFailure, constant.ErrorLogEnabled = previous, previousLog })
	r := newRefusalRelay(t, 3)
	r.fail["pool:"+opus55] = http.StatusInternalServerError
	r.delay["pool:"+opus55] = 2 * service.SlowFailure
	return r
}

// inAutoGroups moves the backup channel to a group after the pool's, and sends
// requests with an auto token over both.
func (r *refusalRelay) inAutoGroups(crossGroup bool) {
	r.t.Helper()
	previousGroups, previousRatio := setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString()
	r.t.Cleanup(func() {
		require.NoError(r.t, setting.UpdateUserUsableGroupsByJSONString(previousGroups))
		require.NoError(r.t, ratio_setting.UpdateGroupRatioByJSONString(previousRatio))
	})
	require.NoError(r.t, setting.UpdateUserUsableGroupsByJSONString(`{"auto":"Auto","default":"Default","later":"Later"}`))
	require.NoError(r.t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"later":1}`))
	r.channels["backup"].Group = "later"
	r.reload()
	prepare := r.prepare
	r.prepare = func(c *gin.Context) {
		if prepare != nil {
			prepare(c)
		}
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "auto")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "auto")
		common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"default", "later"})
		common.SetContextKey(c, constant.ContextKeyTokenCrossGroupRetry, crossGroup)
		common.SetContextKey(c, constant.ContextKeyAutoGroup, "default")
		common.SetContextKey(c, constant.ContextKeyAutoGroupIndex, 0)
	}
}

func TestRelayAsksASlowlyFailingChannelOnceMoreAtMost(t *testing.T) {
	pool, backup := "pool:"+opus55, "backup:"+opus55
	alone := func(r *refusalRelay) {
		r.channels["backup"].Status = common.ChannelStatusManuallyDisabled
		r.reload()
	}
	for name, test := range map[string]struct {
		prepare  func(r *refusalRelay)
		want     []string
		answered bool
	}{
		"another channel in the group": {want: []string{pool, backup}, answered: true},
		"no other channel":             {prepare: alone, want: []string{pool, pool}},
		"a quick failure keeps every retry": {prepare: func(r *refusalRelay) {
			alone(r)
			delete(r.delay, pool)
		}, want: []string{pool, pool, pool, pool}},
		"another channel that fails slowly too": {prepare: func(r *refusalRelay) {
			r.fail[backup], r.delay[backup] = r.fail[pool], r.delay[pool]
		}, want: []string{pool, backup, backup}},
		"a later auto group": {prepare: func(r *refusalRelay) { r.inAutoGroups(true) }, want: []string{pool, backup}, answered: true},
		"an auto token that stays in its group": {
			prepare: func(r *refusalRelay) { r.inAutoGroups(false) }, want: []string{pool, pool},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSlowlyFailingRelay(t)
			if test.prepare != nil {
				test.prepare(r)
			}

			response, calls := r.send("hello", false)

			assert.Equal(t, test.want, calls)
			if test.answered {
				assert.Contains(t, response.Body.String(), "ANSWER")
				return
			}
			assert.Equal(t, http.StatusInternalServerError, response.Code)
			r.refundedTo(0, "a failed request costs nothing")
			var logs []model.Log
			require.NoError(t, r.db.Where("type = ?", model.LogTypeError).Order("id").Find(&logs).Error)
			require.Len(t, logs, len(calls))
			for i, log := range logs {
				assert.Equal(t, i < len(logs)-1, log.AdminOnly, "the user sees only the failure that ended the request")
			}
		})
	}
}

// The limit cuts an attempt short only when the retry can move on: to a later
// auto group, and only for a token allowed to change groups.
func TestRelayFirstByteLimitInAutoGroups(t *testing.T) {
	pool, backup := "pool:"+opus55, "backup:"+opus55
	for crossGroup, want := range map[bool][]string{true: {pool, backup}, false: {pool}} {
		t.Run(fmt.Sprintf("cross group=%t", crossGroup), func(t *testing.T) {
			previous := service.SlowFailure
			service.SlowFailure = firstByteLimit
			t.Cleanup(func() { service.SlowFailure = previous })
			r := newStalledPoolRelay(t, 3)
			r.inAutoGroups(crossGroup)

			response, calls := r.send("hello", true)

			assert.Equal(t, want, calls)
			assert.Contains(t, response.Body.String(), "ANSWER")
		})
	}
}
