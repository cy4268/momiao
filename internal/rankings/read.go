package rankings

import (
	"context"
	"errors"
	"strings"
	"time"
)

type Model struct {
	ModelID      string `json:"model_id"`
	DisplayName  string `json:"display_name"`
	Calls        string `json:"calls"`
	Errors       string `json:"errors"`
	CreditsUnits string `json:"credits_units"`
}
type PublicBadge struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	IconPath    string `json:"icon_path"`
	Description string `json:"description"`
}
type Entry struct {
	Badges       []PublicBadge `json:"badges"`
	Rank         int64         `json:"rank,string"`
	DisplayName  string        `json:"display_name"`
	AvatarID     string        `json:"avatar_id"`
	Value        string        `json:"value"`
	Calls        string        `json:"calls"`
	Errors       string        `json:"errors"`
	CreditsUnits string        `json:"credits_units"`
	Models       []Model       `json:"models"`
}
type Page struct {
	State             string     `json:"state"`
	Metric            string     `json:"metric"`
	Period            string     `json:"period"`
	PeriodStart       time.Time  `json:"period_start"`
	PeriodEnd         *time.Time `json:"period_end"`
	LastUpdated       *time.Time `json:"last_updated"`
	Items             []Entry    `json:"items"`
	Total             int64      `json:"total,string"`
	Page              int        `json:"page"`
	PageSize          int        `json:"page_size"`
	HistoricalPeriods []string   `json:"historical_periods"`
	MyRank            *Entry     `json:"my_rank,omitempty"`
}

func metricDomain(metric string) string {
	if metric == "TOTAL_ASSETS" {
		return "ASSETS"
	}
	if strings.HasPrefix(metric, "RP_") {
		return "RP"
	}
	return "GAMES"
}

// ownUser is taken from the verified session on /me. IDs stay internal.
func (s *Service) Read(ctx context.Context, q Query, ownUser int64) (Page, error) {
	result := Page{State: "UNAVAILABLE", Metric: q.Metric, Period: q.Period,
		Items: []Entry{}, HistoricalPeriods: []string{}, Page: q.Page, PageSize: 50}
	if !q.valid() || ownUser < 0 {
		return result, ErrQuery
	}
	now := time.Now().UTC()
	if s == nil || s.store == nil || s.activation.IsZero() || s.activation.After(now) {
		return result, nil
	}
	start, end, err := periodBounds(q.Period, q.Date, now, s.activation)
	if err != nil {
		return result, err
	}
	result.PeriodStart, result.PeriodEnd = start, end
	if q.Period == "DAY" || q.Period == "WEEK" {
		result.HistoricalPeriods = historicalPeriods(q.Period, now, s.activation)
	}
	slice, err := s.readSlice(ctx, metricDomain(q.Metric), q.Period, start, end, now)
	if errors.Is(err, ErrUnavailable) {
		return result, nil
	}
	if err != nil {
		return Page{}, err
	}
	key := metricKey{q.Metric, q.Model}
	entries := slice.lists[key]
	result.State, result.LastUpdated = "READY", &slice.checkedAt
	result.Total = int64(len(entries))
	offset := (q.Page - 1) * result.PageSize
	for i := offset; i < min(offset+result.PageSize, len(entries)); i++ {
		result.Items = append(result.Items, entries[i].entry)
	}
	if own, ok := slice.byUser[key][ownUser]; ownUser > 0 && ok {
		result.MyRank = &own
	}
	return result, nil
}

func historicalPeriods(period string, now, activation time.Time) []string {
	start, end, _ := periodBounds(period, "", now, activation)
	days := 1
	if period == "WEEK" {
		days = 7
	}
	dates := []string{}
	for end.After(activation) {
		dates = append(dates, start.In(rankingZone).Format("2006-01-02"))
		*end = start
		start = start.AddDate(0, 0, -days)
	}
	return dates
}
