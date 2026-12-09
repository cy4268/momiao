package rankings

import (
	"slices"
	"strings"
	"time"
)

type CacheStatus struct {
	GeneratedAt time.Time    `json:"generated_at"`
	SliceCount  int          `json:"slice_count"`
	Slices      []CacheSlice `json:"slices"`
}

type CacheSlice struct {
	Key       string    `json:"key"`
	Domain    string    `json:"domain"`
	Period    string    `json:"period"`
	CheckedAt time.Time `json:"checked_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Entries   int       `json:"entries"`
}

func (s *Service) OpsReadModel() CacheStatus {
	now := time.Now().UTC()
	result := CacheStatus{GeneratedAt: now, Slices: []CacheSlice{}}
	s.mu.RLock()
	for key, slice := range s.cache {
		if now.Before(slice.expiresAt) {
			entries := 0
			for _, rows := range slice.lists {
				entries += len(rows)
			}
			result.Slices = append(result.Slices, CacheSlice{key, slice.domain, slice.period, slice.checkedAt, slice.expiresAt, entries})
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(result.Slices, func(a, b CacheSlice) int { return strings.Compare(a.Key, b.Key) })
	result.SliceCount = len(result.Slices)
	return result
}

func (s *Service) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.cache)
	clear(s.loading)
}
