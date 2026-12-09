package rankings

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type metricKey struct{ metric, model string }

type userEntry struct {
	id    int64
	entry Entry
	value *big.Int
}

type cachedSlice struct {
	domain, period       string
	end                  *time.Time
	checkedAt, expiresAt time.Time
	lists                map[metricKey][]userEntry
	byUser               map[metricKey]map[int64]Entry
}

type sliceLoad struct {
	done  chan struct{}
	slice *cachedSlice
	err   error
}

func (s *Service) readSlice(ctx context.Context, domain, period string, start time.Time, end *time.Time, now time.Time) (*cachedSlice, error) {
	key := domain + "|" + period + "|" + start.UTC().Format(time.RFC3339)
	s.mu.RLock()
	cached := s.cache[key]
	s.mu.RUnlock()
	if cached != nil && now.Before(cached.expiresAt) {
		return cached, nil
	}

	s.mu.Lock()
	if cached = s.cache[key]; cached != nil && now.Before(cached.expiresAt) {
		s.mu.Unlock()
		return cached, nil
	}
	if load := s.loading[key]; load != nil {
		s.mu.Unlock()
		select {
		case <-load.done:
			return load.slice, load.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	load := &sliceLoad{done: make(chan struct{})}
	s.loading[key] = load
	s.mu.Unlock()

	load.slice, load.err = s.loadSlice(ctx, domain, period, start, end, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer close(load.done)
	if s.loading[key] == load {
		delete(s.loading, key)
		if load.err == nil {
			s.cache[key] = load.slice
			s.pruneCache(key, time.Now().UTC())
		}
	}
	return load.slice, load.err
}

func (s *Service) loadSlice(ctx context.Context, domain, period string, start time.Time, end *time.Time, now time.Time) (*cachedSlice, error) {
	slice := &cachedSlice{domain: domain, period: period, end: end, checkedAt: now,
		lists: make(map[metricKey][]userEntry), byUser: make(map[metricKey]map[int64]Entry)}
	var err error
	if domain == "ASSETS" {
		err = s.readAssets(ctx, slice)
	} else {
		if start.Before(s.activation) {
			start = s.activation
		}
		err = s.readSource(ctx, slice, start)
	}
	if err != nil {
		return nil, err
	}
	slice.rank()
	ttl := 30 * time.Second
	if end != nil && !end.After(now) {
		ttl = time.Hour
	}
	slice.expiresAt = time.Now().UTC().Add(ttl)
	return slice, nil
}

// pruneCache is called with the cache lock held.
func (s *Service) pruneCache(key string, now time.Time) {
	if len(s.cache) <= 128 {
		return
	}
	for cacheKey, slice := range s.cache {
		if !now.Before(slice.expiresAt) {
			delete(s.cache, cacheKey)
		}
	}
	if len(s.cache) > 128 {
		for cacheKey, slice := range s.cache {
			if cacheKey != key && slice.end != nil && !slice.end.After(now) {
				delete(s.cache, cacheKey)
			}
		}
	}
}

func (s *Service) readSource(ctx context.Context, slice *cachedSlice, start time.Time) error {
	query := gameRowsSQL
	if slice.domain == "RP" {
		query = rpRowsSQL
	}
	return s.store.WithTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, query, start, slice.end)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key metricKey
			var user userEntry
			var scope string
			var models []byte
			var badge bool
			entry := &user.entry
			if err := rows.Scan(&key.metric, &scope, &key.model, &user.id, &entry.DisplayName, &entry.AvatarID,
				&entry.Value, &entry.Calls, &entry.Errors, &entry.CreditsUnits, &models, &badge); err != nil {
				return err
			}
			if scope == "ALL" {
				key.model = ""
			}
			if err := json.Unmarshal(models, &entry.Models); err != nil {
				return err
			}
			entry.Badges = publicBadges(badge)
			if err := slice.add(key, user); err != nil {
				return err
			}
		}
		return rows.Err()
	})
}

func (s *Service) readAssets(ctx context.Context, slice *cachedSlice) error {
	if s.assets == nil {
		return ErrUnavailable
	}
	var users []userEntry
	err := s.store.WithTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, assetProfilesSQL)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			user := userEntry{entry: Entry{Calls: "0", Errors: "0", CreditsUnits: "0"}}
			var badge bool
			if err := rows.Scan(&user.id, &user.entry.DisplayName, &user.entry.AvatarID, &badge); err != nil {
				return err
			}
			user.entry.Badges = publicBadges(badge)
			users = append(users, user)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	now := slice.checkedAt
	for _, user := range users {
		value, observed, err := s.assets.ReadRankingAssets(ctx, user.id)
		number, valid := new(big.Int).SetString(value, 10)
		if err != nil || !valid || number.Sign() < 0 || len(value) > 38 || observed.IsZero() ||
			now.Sub(observed) > 5*time.Minute || observed.After(now.Add(time.Minute)) {
			return ErrUnavailable
		}
		if observed.Before(slice.checkedAt) {
			slice.checkedAt = observed.UTC()
		}
		user.entry.Value = number.String()
		user.value = number
		if err := slice.add(metricKey{metric: "TOTAL_ASSETS"}, user); err != nil {
			return err
		}
	}
	return nil
}

func (slice *cachedSlice) add(key metricKey, user userEntry) error {
	if user.value == nil {
		var ok bool
		user.value, ok = new(big.Int).SetString(user.entry.Value, 10)
		if !ok {
			return fmt.Errorf("invalid ranking value for %s", key.metric)
		}
	}
	if user.value.Sign() != 0 {
		if user.entry.Models == nil {
			user.entry.Models = []Model{}
		}
		slice.lists[key] = append(slice.lists[key], user)
	}
	return nil
}

func (slice *cachedSlice) rank() {
	for key, rows := range slice.lists {
		slices.SortFunc(rows, func(a, b userEntry) int {
			if byValue := b.value.Cmp(a.value); byValue != 0 {
				return byValue
			}
			if a.id < b.id {
				return -1
			}
			if a.id > b.id {
				return 1
			}
			return 0
		})
		index := make(map[int64]Entry, len(rows))
		var rank int64
		for i := range rows {
			if i == 0 || rows[i].value.Cmp(rows[i-1].value) != 0 {
				rank = int64(i + 1)
			}
			rows[i].entry.Rank = rank
			index[rows[i].id] = rows[i].entry
		}
		slice.byUser[key] = index
	}
}

func publicBadges(gambler bool) []PublicBadge {
	if gambler {
		return []PublicBadge{{"gambler-ruler-202609", "赌怪", "ui/badges/gambler-ruler.e0c69ec268a86ee0.png", "纪念资产调整前总资产超过十亿的御主"}}
	}
	return []PublicBadge{}
}

const gameRowsSQL = "SELECT metric, 'ALL', '', newapi_user_id, display_name, avatar_id, round(value)::text, '0', '0', '0', '[]'::jsonb, has_gambler_badge FROM rankings.read_game_entries($1, $2)"
const rpRowsSQL = "SELECT metric, model_scope, model_id, newapi_user_id, display_name, avatar_id, round(value)::text, round(calls)::text, round(errors)::text, round(credits_units)::text, models, has_gambler_badge FROM rankings.read_rp_entries($1, $2)"
const assetProfilesSQL = "SELECT p.newapi_user_id,p.display_name,p.avatar_id, EXISTS(SELECT 1 FROM identity.account_badges b WHERE b.newapi_user_id=p.newapi_user_id AND b.badge_code='gambler-ruler-202609') FROM identity.master_profiles p ORDER BY p.newapi_user_id"
