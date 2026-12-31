package model

import (
	"cmp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/bytedance/gopkg/util/gopool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CampaignLinkClick counts one promotion link's redirects in one Beijing day.
// It holds nothing about who clicked. Each server adds its own counts, so both
// colors of a release land in the same row.
type CampaignLinkClick struct {
	LinkId int `json:"link_id" gorm:"primaryKey;autoIncrement:false"`
	// Day is the Beijing date, YYYY-MM-DD, so it reads and sorts the same in
	// every database and for every viewer.
	Day    string `json:"day" gorm:"primaryKey;type:varchar(10)"`
	Clicks int64  `json:"clicks" gorm:"type:bigint;not null;default:0"`
}

func (CampaignLinkClick) TableName() string {
	return "campaign_link_clicks"
}

const campaignLinkClickFlushInterval = 30 * time.Second

type campaignLinkClickKey struct {
	linkID int
	day    string
}

// campaignLinkClicks holds the clicks not yet written. It has one entry per
// link and day, however many requests arrive, and the redirect only takes this
// lock, never the database's time.
var campaignLinkClicks = struct {
	sync.Mutex
	pending map[campaignLinkClickKey]int64
}{pending: map[campaignLinkClickKey]int64{}}

// campaignLinkClickWriting keeps the timer's flush and shutdown's apart.
var campaignLinkClickWriting sync.Mutex

func beijingDay(at time.Time) string {
	return at.In(beijing).Format(time.DateOnly)
}

// CountCampaignLinkClick counts one click in memory.
func CountCampaignLinkClick(linkID int, at time.Time) {
	key := campaignLinkClickKey{linkID: linkID, day: beijingDay(at)}
	campaignLinkClicks.Lock()
	defer campaignLinkClicks.Unlock()
	campaignLinkClicks.pending[key]++
}

// StartCampaignLinkClickFlush writes the counted clicks every 30 seconds.
// Shutdown calls FlushCampaignLinkClicks for the rest; a crash loses at most
// one interval.
func StartCampaignLinkClickFlush() {
	gopool.Go(func() {
		ticker := time.NewTicker(campaignLinkClickFlushInterval)
		defer ticker.Stop()
		for range ticker.C {
			FlushCampaignLinkClicks()
		}
	})
}

// addCampaignLinkClicks creates the row or adds to it in one statement, so two
// servers writing the same row at once lose nothing.
func addCampaignLinkClicks(key campaignLinkClickKey, clicks int64) error {
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "link_id"}, {Name: "day"}},
		DoUpdates: clause.Assignments(map[string]any{"clicks": gorm.Expr("campaign_link_clicks.clicks + ?", clicks)}),
	}).Create(&CampaignLinkClick{LinkId: key.linkID, Day: key.day, Clicks: clicks}).Error
}

// FlushCampaignLinkClicks adds the counted clicks to their rows, one statement
// per link and day. A count that fails to write is kept for the next flush.
func FlushCampaignLinkClicks() {
	campaignLinkClickWriting.Lock()
	defer campaignLinkClickWriting.Unlock()
	campaignLinkClicks.Lock()
	pending := campaignLinkClicks.pending
	campaignLinkClicks.pending = map[campaignLinkClickKey]int64{}
	campaignLinkClicks.Unlock()
	for key, clicks := range pending {
		err := addCampaignLinkClicks(key, clicks)
		if err == nil {
			continue
		}
		common.SysError(common.LogText("failed to record promotion link clicks: %s", err.Error()))
		campaignLinkClicks.Lock()
		campaignLinkClicks.pending[key] += clicks
		campaignLinkClicks.Unlock()
	}
}

// CampaignClickDay is a link's clicks in one Beijing day.
type CampaignClickDay struct {
	Day    string `json:"day"`
	Clicks int64  `json:"clicks"`
}

// CampaignClickRow is one link's clicks in the window: their total and the days
// that had any, newest first.
type CampaignClickRow struct {
	// Key is the link's id, as in CampaignLinkStats.ByLink.
	Key    string             `json:"key"`
	Clicks int64              `json:"clicks"`
	Days   []CampaignClickDay `json:"days"`
}

// CampaignLinkClicks is the clicks part of the promotion links page's figures.
type CampaignLinkClicks struct {
	// CountedSince is the first Beijing day with a counted click on any link,
	// or "" before one. Clicks before it are unknown, not zero.
	CountedSince string             `json:"counted_since"`
	ByLink       []CampaignClickRow `json:"by_link"`
}

// readCampaignLinkClicks reads the clicks of the Beijing days from the one that
// contains since on; 0 reads every day. A link without a click has no row.
func readCampaignLinkClicks(since int64) (*CampaignLinkClicks, error) {
	var first []CampaignLinkClick
	if err := DB.Order("day").Limit(1).Find(&first).Error; err != nil {
		return nil, err
	}
	result := &CampaignLinkClicks{ByLink: make([]CampaignClickRow, 0)}
	if len(first) == 0 {
		return result, nil
	}
	result.CountedSince = first[0].Day

	query := DB.Order("link_id, day DESC")
	if since > 0 {
		query = query.Where("day >= ?", beijingDay(time.Unix(since, 0)))
	}
	var rows []CampaignLinkClick
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		key := strconv.Itoa(row.LinkId)
		if last := len(result.ByLink) - 1; last < 0 || result.ByLink[last].Key != key {
			result.ByLink = append(result.ByLink, CampaignClickRow{Key: key})
		}
		link := &result.ByLink[len(result.ByLink)-1]
		link.Clicks += row.Clicks
		link.Days = append(link.Days, CampaignClickDay{Day: row.Day, Clicks: row.Clicks})
	}
	slices.SortStableFunc(result.ByLink, func(a, b CampaignClickRow) int { return cmp.Compare(b.Clicks, a.Clicks) })
	return result, nil
}
