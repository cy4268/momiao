package rankings

import (
	"testing"
	"time"

	"github.com/cy4268/momiao/internal/platform"
)

func TestRankingsReadCachedSlice(t *testing.T) {
	now := time.Now().UTC()
	service := NewService(&platform.Store{}, Options{ActivationTime: now.Add(-time.Hour)})
	metric := metricKey{metric: "GAME_PROFIT"}
	slice := &cachedSlice{domain: "GAMES", period: "ALL_TIME", checkedAt: now, expiresAt: now.Add(30 * time.Second),
		lists: make(map[metricKey][]userEntry), byUser: make(map[metricKey]map[int64]Entry)}
	for _, row := range []struct {
		id          int64
		name, value string
	}{
		{3, "Third", "9007199254740992"},
		{2, "Second", "9007199254740993"},
		{1, "First", "9007199254740993"},
	} {
		if err := slice.add(metric, userEntry{id: row.id, entry: Entry{DisplayName: row.name, Value: row.value}}); err != nil {
			t.Fatal(err)
		}
	}
	slice.rank()
	service.cache["GAMES|ALL_TIME|"+service.activation.Format(time.RFC3339)] = slice
	page, err := service.Read(t.Context(), Query{Metric: metric.metric, Period: "ALL_TIME", Page: 1}, 3)
	if err != nil || page.State != "READY" || page.Total != 3 || page.LastUpdated == nil || !page.LastUpdated.Equal(now) {
		t.Fatalf("cached page: %#v, %v", page, err)
	}
	if page.Items[0].DisplayName != "First" || page.Items[0].Rank != 1 || page.Items[1].Rank != 1 ||
		page.Items[2].Rank != 3 || page.Items[0].Models == nil || page.MyRank == nil || page.MyRank.DisplayName != "Third" {
		t.Fatalf("ranking: %#v, own: %#v", page.Items, page.MyRank)
	}
	if got := service.OpsReadModel().SliceCount; got != 1 {
		t.Fatalf("cache slices: %d", got)
	}
	service.Flush()
	if got := service.OpsReadModel().SliceCount; got != 0 {
		t.Fatalf("cache after flush: %d", got)
	}
}
