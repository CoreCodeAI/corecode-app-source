package controller

import (
	"cmp"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func useCampaignLinkTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.CampaignLink{}, &model.CampaignLinkClick{}))
	model.DB = db
	t.Cleanup(func() {
		// Leave no counted click behind for the next database.
		model.FlushCampaignLinkClicks()
		model.DB = previousDB
	})
	return db
}

func serveCampaignLink(target string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/c/:slug", RedirectCampaignLink)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
	return recorder
}

func TestRedirectCampaignLink(t *testing.T) {
	db := useCampaignLinkTestDB(t)
	_, err := model.CreateCampaignLink(model.CampaignLinkInput{
		Slug: "launch-x", Source: "x", Medium: "social", Campaign: "launch", Term: "claude api", TargetPath: "/en/",
	}, 1)
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.CampaignLink{
		Slug: "kol-x", Source: "x", Medium: "social", Campaign: "kol", TargetPath: "/sign-up", AffCode: "Magpie",
	}).Error)

	for name, tc := range map[string]struct {
		target   string
		location string
	}{
		"known slug":           {"/c/launch-x", "/en/?utm_source=x&utm_medium=social&utm_campaign=launch&utm_term=claude+api"},
		"slug in another case": {"/c/LAUNCH-X", "/en/?utm_source=x&utm_medium=social&utm_campaign=launch&utm_term=claude+api"},
		// The link's tags replace the request's; an invite code passes through.
		"passes other parameters": {"/c/launch-x?aff=magpie&utm_source=evil&UTM_Campaign=other",
			"/en/?aff=magpie&utm_source=x&utm_medium=social&utm_campaign=launch&utm_term=claude+api"},
		"carries its own invite code":        {"/c/kol-x", "/sign-up?aff=Magpie&utm_source=x&utm_medium=social&utm_campaign=kol"},
		"its invite code replaces another's": {"/c/kol-x?aff=other&ref=third&from=chat", "/sign-up?from=chat&aff=Magpie&utm_source=x&utm_medium=social&utm_campaign=kol"},
		"unknown slug":                       {"/c/nobody", "/"},
		"invalid slug":                       {"/c/-x", "/"},
		"overlong slug":                      {"/c/a2345678901234567890123456789012345678901", "/"},
	} {
		t.Run(name, func(t *testing.T) {
			recorder := serveCampaignLink(tc.target)
			assert.Equal(t, http.StatusFound, recorder.Code)
			assert.Equal(t, tc.location, recorder.Header().Get("Location"))
			assert.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
			assert.Empty(t, recorder.Header().Values("Set-Cookie"), "the redirect writes no touch")
		})
	}

	t.Run("archived link still redirects", func(t *testing.T) {
		link, err := model.FindCampaignLinkBySlug("launch-x")
		require.NoError(t, err)
		_, err = model.SetCampaignLinkArchived(link.Id, true)
		require.NoError(t, err)
		recorder := serveCampaignLink("/c/launch-x")
		assert.Equal(t, http.StatusFound, recorder.Code)
		assert.Contains(t, recorder.Header().Get("Location"), "utm_campaign=launch")
	})

	t.Run("database error answers 503, not the home page", func(t *testing.T) {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
		recorder := serveCampaignLink("/c/launch-x")
		assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		assert.Equal(t, campaignLinkRetryAfter, recorder.Header().Get("Retry-After"))
		assert.Empty(t, recorder.Header().Get("Location"))
	})
}

func TestCampaignLinkClickCounting(t *testing.T) {
	db := useCampaignLinkTestDB(t)
	_, err := model.CreateCampaignLink(model.CampaignLinkInput{Slug: "yt", Source: "youtube", Medium: "video", Campaign: "ep1", TargetPath: "/"}, 1)
	require.NoError(t, err)
	archived, err := model.CreateCampaignLink(model.CampaignLinkInput{Slug: "old", Source: "youtube", Medium: "video", Campaign: "ep0", TargetPath: "/"}, 1)
	require.NoError(t, err)
	_, err = model.SetCampaignLinkArchived(archived.Id, true)
	require.NoError(t, err)

	const chrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/c/:slug", RedirectCampaignLink)
	engine.HEAD("/c/:slug", RedirectCampaignLink)
	stored := func() (total int64) {
		model.FlushCampaignLinkClicks()
		require.NoError(t, db.Model(&model.CampaignLinkClick{}).Select("COALESCE(SUM(clicks), 0)").Scan(&total).Error)
		return total
	}

	for name, tc := range map[string]struct {
		method  string
		path    string
		agent   string
		headers map[string]string
		want    int64
	}{
		"browser":                  {path: "/c/yt", agent: chrome, want: 1},
		"browser navigation":       {path: "/c/YT", agent: chrome, headers: map[string]string{"Sec-Fetch-Mode": "navigate"}, want: 1},
		"in-app browser":           {path: "/c/yt", agent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 MicroMessenger/8.0.60", want: 1},
		"phone named Cubot":        {path: "/c/yt", agent: "Mozilla/5.0 (Linux; Android 13; CUBOT X70) AppleWebKit/537.36 Chrome/143.0.0.0 Mobile Safari/537.36", want: 1},
		"archived link":            {path: "/c/old", agent: chrome, want: 1},
		"unknown slug":             {path: "/c/nobody", agent: chrome},
		"HEAD":                     {method: http.MethodHead, path: "/c/yt", agent: chrome},
		"no user agent":            {path: "/c/yt"},
		"crawler":                  {path: "/c/yt", agent: "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"},
		"chat preview":             {path: "/c/yt", agent: "TelegramBot (like TwitterBot)"},
		"preview without bot":      {path: "/c/yt", agent: "facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)"},
		"script":                   {path: "/c/yt", agent: "curl/8.7.1"},
		"browser prefetch":         {path: "/c/yt", agent: chrome, headers: map[string]string{"Sec-Purpose": "prefetch;prerender"}},
		"embedded as a page image": {path: "/c/yt", agent: chrome, headers: map[string]string{"Sec-Fetch-Mode": "no-cors"}},
	} {
		t.Run(name, func(t *testing.T) {
			before := stored()
			request := httptest.NewRequest(cmp.Or(tc.method, http.MethodGet), tc.path, nil)
			request.Header.Set("User-Agent", tc.agent)
			for key, value := range tc.headers {
				request.Header.Set(key, value)
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			assert.Equal(t, http.StatusFound, recorder.Code, "every request is redirected, counted or not")
			assert.Equal(t, tc.want, stored()-before)
		})
	}

	t.Run("a click that cannot be written still redirects", func(t *testing.T) {
		require.NoError(t, db.Migrator().DropTable(&model.CampaignLinkClick{}))
		request := httptest.NewRequest(http.MethodGet, "/c/yt", nil)
		request.Header.Set("User-Agent", chrome)
		for range 2 {
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			assert.Equal(t, http.StatusFound, recorder.Code)
			assert.Contains(t, recorder.Header().Get("Location"), "utm_source=youtube")
			model.FlushCampaignLinkClicks()
		}
		require.NoError(t, db.AutoMigrate(&model.CampaignLinkClick{}))
		assert.Equal(t, int64(2), stored(), "both clicks are written once the table is back")
	})
}

func TestFirstTouchAcquisitionReadsLastTouch(t *testing.T) {
	cookie := func(value string) string { return url.PathEscape(value) }
	read := func(cookies ...*http.Cookie) *model.UserAcquisition {
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/user/register", nil)
		for _, value := range cookies {
			c.Request.AddCookie(value)
		}
		return firstTouchAcquisition(c)
	}
	first := &http.Cookie{Name: model.FirstTouchCookieName, Value: cookie(`{"l":"/","a":100}`)}
	last := &http.Cookie{Name: model.LastTouchCookieName, Value: cookie(`{"s":"x","m":"social","c":"launch","r":"t.co","l":"/en/","a":200}`)}

	touch := read(first, last)
	require.NotNil(t, touch)
	assert.Empty(t, touch.Source)
	assert.Equal(t, "x", touch.LastSource)
	assert.Equal(t, "t.co", touch.LastReferrerHost)
	assert.Equal(t, "/en/", touch.LastLandingPath)
	assert.Equal(t, int64(200), touch.LastSeenAt)

	// A broken cc_lt leaves the last touch equal to the first.
	touch = read(first, &http.Cookie{Name: model.LastTouchCookieName, Value: "%zz"})
	require.NotNil(t, touch)
	assert.Zero(t, touch.LastSeenAt)
	assert.Equal(t, "/", touch.LastTouch().LandingPath)

	// A cc_lt without a readable cc_ft records nothing: the first touch is unknown.
	assert.Nil(t, read(last))
	assert.Nil(t, read(&http.Cookie{Name: model.FirstTouchCookieName, Value: "[]"}, last))
}
