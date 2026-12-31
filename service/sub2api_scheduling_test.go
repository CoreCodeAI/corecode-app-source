package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func routeSchedulingTestTransport(t *testing.T, rawURL string) {
	t.Helper()
	target, err := url.Parse(rawURL)
	require.NoError(t, err)
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = &http.Transport{Proxy: http.ProxyURL(target)}
}

func TestSub2APIAccountSchedulableUpdatesRosterAndSnapshot(t *testing.T) {
	redisServer, redisClient := useSub2APIQuotaTestRedis(t)
	setSub2APIQuotaTestOption(t, sub2APIQuotaTestKey)
	ctx := context.Background()
	oldSchedulable := true
	seed := sub2APIQuotaSnapshot{
		CollectedAt: time.Now().UTC(),
		Accounts: []sub2APIQuotaAccount{{
			ID: 25, Name: "example", Platform: "anthropic", Type: "apikey",
			Available: true, Schedulable: &oldSchedulable, Concurrency: 2,
		}},
	}
	encoded, err := common.Marshal(&seed)
	require.NoError(t, err)
	require.NoError(t, redisClient.Set(ctx, sub2APIQuotaKey, encoded, 0).Err())
	require.NoError(t, redisClient.Set(ctx, sub2APIQuotaKey+":claim", "1", sub2APIQuotaInterval).Err())

	var calls []string
	server, _ := startSub2APIQuotaTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		assert.Equal(t, sub2APIQuotaTestKey, r.Header.Get("x-api-key"))
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/accounts/25/schedulable":
			var body struct {
				Schedulable *bool `json:"schedulable"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.NotNil(t, body.Schedulable)
			assert.False(t, *body.Schedulable)
			writeSub2APIQuotaTestEnvelope(w, map[string]any{"id": 25, "status": "active"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/accounts/25":
			writeSub2APIQuotaTestEnvelope(w, map[string]any{
				"id": 25, "name": "example", "platform": "anthropic", "type": "apikey",
				"status": "active", "schedulable": false, "concurrency": 2,
			})
		default:
			http.NotFound(w, r)
		}
	})
	routeSchedulingTestTransport(t, server.URL)

	schedule, err := SetSub2APIAccountSchedulable(ctx, 25, false)
	require.NoError(t, err)
	assert.Equal(t, Sub2APIAccountSchedule{
		ID: 25, Schedulable: false, Available: false, Blocked: "unschedulable",
	}, schedule)
	assert.Equal(t, []string{
		"POST /api/v1/admin/accounts/25/schedulable",
		"GET /api/v1/admin/accounts/25",
	}, calls)
	assert.False(t, redisServer.Exists(sub2APIQuotaKey+":claim"))

	raw, err := redisClient.Get(ctx, sub2APIQuotaKey).Result()
	require.NoError(t, err)
	var snapshot sub2APIQuotaSnapshot
	require.NoError(t, common.Unmarshal([]byte(raw), &snapshot))
	require.Len(t, snapshot.Accounts, 1)
	account := snapshot.Accounts[0]
	require.NotNil(t, account.Schedulable)
	assert.False(t, *account.Schedulable)
	assert.False(t, account.Available)
	assert.Equal(t, "unschedulable", account.Blocked)
	assert.Nil(t, account.BlockedTill)
	assert.Equal(t, 2, account.Concurrency, "other account fields stay as collected")
}

func TestSub2APIAccountSchedulableReportsOtherBlockers(t *testing.T) {
	setSub2APIQuotaTestOption(t, sub2APIQuotaTestKey)
	until := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	server, _ := startSub2APIQuotaTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/accounts/7/schedulable":
			writeSub2APIQuotaTestEnvelope(w, map[string]any{"id": 7, "status": "active"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/accounts/7":
			writeSub2APIQuotaTestEnvelope(w, map[string]any{
				"id": 7, "status": "active", "schedulable": true,
				"rate_limit_reset_at": until,
			})
		default:
			http.NotFound(w, r)
		}
	})
	routeSchedulingTestTransport(t, server.URL)

	schedule, err := SetSub2APIAccountSchedulable(context.Background(), 7, true)
	require.NoError(t, err)
	assert.True(t, schedule.Schedulable)
	assert.False(t, schedule.Available)
	assert.Equal(t, "rate_limited", schedule.Blocked)
	require.NotNil(t, schedule.BlockedUntil)
	assert.True(t, schedule.BlockedUntil.Equal(until))
}

func TestSub2APIAccountSchedulableExplainsRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{"key without the scheduling permission", http.StatusForbidden, "The Sub2API key cannot change scheduling."},
		{"account the key cannot reach", http.StatusNotFound, "Sub2API has no such account"},
		{"other refusal", http.StatusBadRequest, "Sub2API refused the request (HTTP 400)."},
		{"lost connection", 0, "Sub2API did not confirm the scheduling change."},
		{"unconfirmed read back", http.StatusOK, "Sub2API did not confirm the scheduling change."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setSub2APIQuotaTestOption(t, sub2APIQuotaTestKey)
			server, _ := startSub2APIQuotaTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 0 {
					panic(http.ErrAbortHandler)
				}
				if tc.status != http.StatusOK {
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, `{"code":1,"message":"PRIVATE"}`)
					return
				}
				if r.Method == http.MethodPost {
					writeSub2APIQuotaTestEnvelope(w, map[string]any{"id": 25, "status": "active"})
					return
				}
				writeSub2APIQuotaTestEnvelope(w, map[string]any{
					"id": 25, "status": "active", "schedulable": true,
				})
			})
			routeSchedulingTestTransport(t, server.URL)

			_, err := SetSub2APIAccountSchedulable(context.Background(), 25, false)
			require.ErrorContains(t, err, tc.want)
			assert.NotContains(t, err.Error(), "PRIVATE")
			var message *common.Message
			assert.ErrorAs(t, err, &message, "the console translates the answer")
		})
	}
}
