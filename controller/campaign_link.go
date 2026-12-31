package controller

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// campaignLinkRetryAfter is how long a visitor's browser waits before trying a
// promotion link again when the database could not be read.
const campaignLinkRetryAfter = "30"

// RedirectCampaignLink answers /c/<slug>: a 302 to the link's landing page
// with its utm tags and its invite code. The link's tags replace any utm tag on
// the request, and its invite code, when it has one, any ?aff= or ?ref=; every
// other parameter passes through. An unknown slug goes
// to the home page with no tags; an archived link still redirects, since a
// printed QR code may point at it. A database error answers 503 rather than the
// home page, which would lose the campaign's visitors. The Location is a path,
// so it stays on the host the visitor used. This hop writes no touch: the
// landing page's first-touch script does. A click is counted in memory, so
// counting can neither fail the redirect nor wait on the database.
func RedirectCampaignLink(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Robots-Tag", "noindex")
	link, err := model.FindCampaignLinkBySlug(c.Param("slug"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.Redirect(http.StatusFound, "/")
		return
	}
	if err != nil {
		common.SysError(common.LogText("failed to read promotion link %q: %s", c.Param("slug"), err.Error()))
		c.Header("Retry-After", campaignLinkRetryAfter)
		c.String(http.StatusServiceUnavailable, "Service temporarily unavailable, please retry shortly.")
		return
	}
	if isCampaignLinkClick(c.Request) {
		model.CountCampaignLinkClick(link.Id, time.Now())
	}
	c.Redirect(http.StatusFound, campaignLinkLocation(link, c.Request.URL.Query()))
}

// campaignLinkBotAgents are the lowercase parts of a User-Agent that name a
// crawler, a link preview or a script rather than a browser.
var campaignLinkBotAgents = []string{
	"bot", "crawl", "spider", "slurp", "preview", "facebookexternalhit", "facebookcatalog", "meta-external",
	"whatsapp/", "vkshare", "embedly", "mediapartners", "google-inspectiontool", "googleother", "google-read-aloud",
	"headless", "lighthouse", "monitor", "uptime", "curl/", "wget/", "python", "go-http-client", "okhttp", "java/",
	"node-fetch", "axios/", "libwww", "httpclient",
}

// isCampaignLinkClick says whether a request looks like a person opening the
// link. It reads the headers and keeps none of them. A client that sends a
// browser's headers passes, as some chat previews and mail scanners do, so the
// count can run high.
func isCampaignLinkClick(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	// Browsers that send this header mark an opened link as a navigation; an
	// embedded image or a script's fetch is not one.
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" && mode != "navigate" {
		return false
	}
	for _, name := range []string{"Sec-Purpose", "Purpose", "X-Purpose", "X-Moz"} {
		purpose := strings.ToLower(r.Header.Get(name))
		if strings.Contains(purpose, "prefetch") || strings.Contains(purpose, "preview") {
			return false
		}
	}
	// Cubot is a phone brand, not a bot.
	agent := strings.ReplaceAll(strings.ToLower(r.UserAgent()), "cubot", "")
	return agent != "" && !slices.ContainsFunc(campaignLinkBotAgents, func(part string) bool { return strings.Contains(agent, part) })
}

// campaignLinkLocation is the landing path with the incoming parameters, less
// the ones the link sets, followed by the link's invite code and tags.
func campaignLinkLocation(link *model.CampaignLink, incoming url.Values) string {
	query := url.Values{}
	for key, values := range incoming {
		if strings.HasPrefix(strings.ToLower(key), "utm_") {
			continue
		}
		if link.AffCode != "" && (key == "aff" || key == "ref") {
			continue
		}
		query[key] = values
	}
	var parts []string
	if encoded := query.Encode(); encoded != "" {
		parts = append(parts, encoded)
	}
	if link.AffCode != "" {
		parts = append(parts, "aff="+url.QueryEscape(link.AffCode))
	}
	// The link's tags last, in a fixed order.
	for _, tag := range link.UTM() {
		parts = append(parts, url.QueryEscape(tag[0])+"="+url.QueryEscape(tag[1]))
	}
	if len(parts) == 0 {
		return link.TargetPath
	}
	return link.TargetPath + "?" + strings.Join(parts, "&")
}

// campaignLinksPage is the generator's list: every link, archived ones too,
// and the values the form offers.
type campaignLinksPage struct {
	Links       []model.CampaignLink            `json:"links"`
	Sources     []model.CampaignVocabularyEntry `json:"sources"`
	Media       []model.CampaignVocabularyEntry `json:"media"`
	TargetPaths []string                        `json:"target_paths"`
	Campaigns   []string                        `json:"campaigns"`
	AffCodes    []string                        `json:"aff_codes"`
}

// ListCampaignLinks answers the promotion links page.
func ListCampaignLinks(c *gin.Context) {
	links, err := model.ListCampaignLinks()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	affCodes, err := model.ListPromotionChannelCodes()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	seen := make(map[string]bool)
	campaigns := make([]string, 0)
	for _, link := range links {
		if !seen[link.Campaign] {
			seen[link.Campaign] = true
			campaigns = append(campaigns, link.Campaign)
		}
	}
	common.ApiSuccess(c, campaignLinksPage{
		Links:       links,
		Sources:     model.CampaignSources,
		Media:       model.CampaignMedia,
		TargetPaths: model.CampaignTargetPaths(),
		Campaigns:   campaigns,
		AffCodes:    affCodes,
	})
}

// CreateCampaignLink stores a link from the generator's form.
func CreateCampaignLink(c *gin.Context) {
	var input model.CampaignLinkInput
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	link, err := model.CreateCampaignLink(input, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, link)
}

// SetCampaignLinkArchived archives a link or brings it back.
func SetCampaignLinkArchived(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var body struct {
		Archived *bool `json:"archived"`
	}
	if err := common.DecodeJson(c.Request.Body, &body); err != nil || body.Archived == nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	link, err := model.SetCampaignLinkArchived(id, *body.Archived)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, link)
}

// campaignLinkStatsDays are the windows the page offers; 0 is all time.
var campaignLinkStatsDays = map[int64]bool{0: true, 7: true, 30: true, 90: true}

// GetCampaignLinkStats answers the page's figures for the customers created in
// the last ?days= days (7, 30 or 90; 0 or none for all time).
func GetCampaignLinkStats(c *gin.Context) {
	days, err := strconv.ParseInt(c.DefaultQuery("days", "0"), 10, 64)
	if err != nil || !campaignLinkStatsDays[days] {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	since := int64(0)
	if days > 0 {
		since = common.GetTimestamp() - days*86400
	}
	stats, err := model.GetCampaignLinkStats(since)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, stats)
}
