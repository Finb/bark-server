package database

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	cacheKey          = "MemoryBaseKey"
	cacheDeviceRecord = &DeviceRecord{Type: DeviceTypeIOS}

	liveTokensMu     sync.Mutex
	liveTokens       = make(map[string]LiveToken)
	liveTokenSeq     = make(map[string]uint64)
	liveTokenCounter uint64
)

type MemBase struct {
}

func NewMemBase() Database {
	return &MemBase{}
}

func (d *MemBase) CountAll() (int, error) {
	return 1, nil
}

func (d *MemBase) DeviceTokenByKey(key string) (*DeviceRecord, error) {
	if cacheKey == key && cacheDeviceRecord.Token != "" {
		return &DeviceRecord{Token: cacheDeviceRecord.Token, Type: cacheDeviceRecord.Type, UpdatedAt: cacheDeviceRecord.UpdatedAt}, nil
	}
	return nil, fmt.Errorf("key not found")
}

func (d *MemBase) SaveDeviceTokenByKey(key, token, deviceType string) (string, error) {
	if key != "" && key != cacheKey {
		return "", fmt.Errorf("key not found")
	}
	// Deep copy prevents Fiber memory overwrite bugs.
	cacheDeviceRecord = &DeviceRecord{
		Token:     strings.Clone(token),
		Type:      normalizeDeviceType(deviceType),
		UpdatedAt: time.Now().Unix(),
	}
	return key, nil
}

func (d *MemBase) DeleteDeviceByKey(key string) error {
	if key != "" && key != cacheKey {
		return fmt.Errorf("key not found")
	}
	cacheDeviceRecord = &DeviceRecord{Type: DeviceTypeIOS}
	return nil
}

// SaveLiveToken saves a push-to-start or activity token for any device key.
func (d *MemBase) SaveLiveToken(deviceKey, kind, token, activityID string) error {
	liveTokensMu.Lock()
	defer liveTokensMu.Unlock()

	if kind == LiveTokenKindPushToStart {
		for k, t := range liveTokens {
			if t.DeviceKey == deviceKey && t.Kind == LiveTokenKindPushToStart {
				delete(liveTokens, k)
				delete(liveTokenSeq, k)
			}
		}
	}

	liveTokenCounter++
	mapKey := deviceKey + "\x00" + kind + "\x00" + token
	liveTokens[mapKey] = LiveToken{
		DeviceKey:  deviceKey,
		Token:      token,
		Kind:       kind,
		ActivityID: activityID,
		UpdatedAt:  time.Now().Unix(),
	}
	liveTokenSeq[mapKey] = liveTokenCounter

	if kind == LiveTokenKindActivity {
		type keyedToken struct {
			mapKey string
			token  LiveToken
			seq    uint64
		}
		var list []keyedToken
		for k, t := range liveTokens {
			if t.DeviceKey == deviceKey && t.Kind == LiveTokenKindActivity {
				list = append(list, keyedToken{mapKey: k, token: t, seq: liveTokenSeq[k]})
			}
		}
		if len(list) > maxLiveActivityTokens {
			sort.Slice(list, func(i, j int) bool {
				if list[i].token.UpdatedAt != list[j].token.UpdatedAt {
					return list[i].token.UpdatedAt > list[j].token.UpdatedAt
				}
				return list[i].seq > list[j].seq
			})
			for _, stale := range list[maxLiveActivityTokens:] {
				delete(liveTokens, stale.mapKey)
				delete(liveTokenSeq, stale.mapKey)
			}
		}
	}
	return nil
}

// LiveTokensByKey returns all Live Activity tokens stored for a device.
func (d *MemBase) LiveTokensByKey(deviceKey string) ([]LiveToken, error) {
	liveTokensMu.Lock()
	defer liveTokensMu.Unlock()

	type keyedToken struct {
		token LiveToken
		seq   uint64
	}
	var list []keyedToken
	for k, t := range liveTokens {
		if t.DeviceKey == deviceKey {
			list = append(list, keyedToken{token: t, seq: liveTokenSeq[k]})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i].token, list[j].token
		if (a.Kind == LiveTokenKindPushToStart) != (b.Kind == LiveTokenKindPushToStart) {
			return a.Kind == LiveTokenKindPushToStart
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt > b.UpdatedAt
		}
		return list[i].seq > list[j].seq
	})

	tokens := make([]LiveToken, 0, len(list))
	for _, item := range list {
		tokens = append(tokens, item.token)
	}
	return tokens, nil
}

// DeleteLiveToken deletes a specific token for a device regardless of kind.
func (d *MemBase) DeleteLiveToken(deviceKey, token string) error {
	liveTokensMu.Lock()
	defer liveTokensMu.Unlock()

	for k, t := range liveTokens {
		if t.DeviceKey == deviceKey && t.Token == token {
			delete(liveTokens, k)
			delete(liveTokenSeq, k)
		}
	}
	return nil
}

// DeleteLiveTokensByKey deletes tokens of a given kind for a device; empty kind deletes all kinds.
func (d *MemBase) DeleteLiveTokensByKey(deviceKey, kind string) error {
	liveTokensMu.Lock()
	defer liveTokensMu.Unlock()

	for k, t := range liveTokens {
		if t.DeviceKey == deviceKey && (kind == "" || t.Kind == kind) {
			delete(liveTokens, k)
			delete(liveTokenSeq, k)
		}
	}
	return nil
}

func (d *MemBase) Close() error {
	return nil
}
