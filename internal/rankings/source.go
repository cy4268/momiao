package rankings

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/cy4268/momiao/internal/platform"
)

var ErrUnavailable = errors.New("rankings unavailable")
var ErrQuery = errors.New("invalid ranking query")

type AssetReader interface {
	ReadRankingAssets(context.Context, int64) (string, time.Time, error)
}

type Service struct {
	store      *platform.Store
	activation time.Time
	assets     AssetReader

	mu      sync.RWMutex
	cache   map[string]*cachedSlice
	loading map[string]*sliceLoad
}
type Options struct {
	ActivationTime time.Time
	Assets         AssetReader
}

// Zero activation deliberately keeps public aggregation off. No historical log
// inference or deployment timestamp is substituted for the cutover decision.
func NewService(store *platform.Store, options Options) *Service {
	return &Service{store: store, activation: options.ActivationTime.UTC(), assets: options.Assets, cache: make(map[string]*cachedSlice), loading: make(map[string]*sliceLoad)}
}

type Query struct {
	Metric string
	Period string
	Date   string
	Model  string
	Page   int
}

func (q Query) valid() bool {
	switch q.Metric {
	case "TOTAL_ASSETS", "GAME_PROFIT", "BIGGEST_WIN", "TOTAL_WAGERED", "POKER_PROFIT", "RP_CALLS", "RP_ERRORS", "RP_CREDITS":
	default:
		return false
	}
	if q.Page < 1 || q.Page > 10000 || len(q.Model) > 256 {
		return false
	}
	if q.Model != "" && q.Metric != "RP_CALLS" && q.Metric != "RP_ERRORS" && q.Metric != "RP_CREDITS" {
		return false
	}
	if q.Metric == "TOTAL_ASSETS" {
		return q.Period == "CURRENT" && q.Date == ""
	}
	return q.Period == "DAY" || q.Period == "WEEK" || q.Period == "ALL_TIME" && q.Date == ""
}

var rankingZone = time.FixedZone("Asia/Shanghai", 8*60*60)

func periodBounds(period, date string, now, activation time.Time) (time.Time, *time.Time, error) {
	if period == "ALL_TIME" || period == "CURRENT" {
		return activation, nil, nil
	}
	anchor := now.In(rankingZone)
	if date != "" {
		var err error
		anchor, err = time.ParseInLocation("2006-01-02", date, rankingZone)
		if err != nil {
			return time.Time{}, nil, ErrQuery
		}
	}
	start := time.Date(anchor.Year(), anchor.Month(), anchor.Day(), 0, 0, 0, 0, rankingZone)
	days := 1
	if period == "WEEK" {
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
		days = 7
	} else if period != "DAY" {
		return time.Time{}, nil, ErrQuery
	}
	end := start.AddDate(0, 0, days)
	if start.After(now) || !end.After(activation) {
		return time.Time{}, nil, ErrQuery
	}
	return start.UTC(), &end, nil
}
