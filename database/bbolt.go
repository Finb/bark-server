package database

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/lithammer/shortuuid/v3"
	"github.com/mritd/logger"
	"go.etcd.io/bbolt"
)

// BboltDB implement Database interface with ETCD's bbolt
type BboltDB struct {
}

var dbOnce sync.Once
var db *bbolt.DB

const (
	bucketName          = "device"
	liveTokenBucketName = "live_token"
)

func NewBboltdb(dataDir string) Database {
	bboltSetup(dataDir)

	return &BboltDB{}
}

// CountAll Fetch records count
func (d *BboltDB) CountAll() (int, error) {
	var keypairCount int
	err := db.View(func(tx *bbolt.Tx) error {
		keypairCount = tx.Bucket([]byte(bucketName)).Stats().KeyN
		return nil
	})

	if err != nil {
		return 0, err
	}

	return keypairCount, nil
}

// Close close the db file
func (d *BboltDB) Close() error {
	return db.Close()
}

// DeviceTokenByKey get device token of specified key
func (d *BboltDB) DeviceTokenByKey(key string) (*DeviceRecord, error) {
	var record *DeviceRecord
	err := db.View(func(tx *bbolt.Tx) error {
		if bs := tx.Bucket([]byte(bucketName)).Get([]byte(key)); bs == nil {
			return fmt.Errorf("failed to get [%s] device token from database", key)
		} else {
			record = parseDeviceRecord(string(bs))
			if record.Token == "" {
				return fmt.Errorf("device token invalid")
			}
			return nil
		}
	})
	if err != nil {
		return nil, err
	}

	return record, nil
}

// SaveDeviceToken create or update device token of specified key
func (d *BboltDB) SaveDeviceTokenByKey(key, deviceToken, deviceType string) (string, error) {
	record := DeviceRecord{Token: deviceToken, Type: normalizeDeviceType(deviceType), UpdatedAt: time.Now().Unix()}
	data, err := json.Marshal(record)
	if err != nil {
		return "", err
	}

	err = db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketName))

		// If the deviceKey is empty or the corresponding deviceToken cannot be obtained from the database,
		// it is considered as a new device registration
		if key == "" || bucket.Get([]byte(key)) == nil {
			// Generate a new UUID as the deviceKey when a new device register
			key = shortuuid.New()
		}

		// update the deviceToken
		return bucket.Put([]byte(key), data)
	})

	if err != nil {
		return "", err
	}

	return key, nil
}

// DeleteDeviceByKey delete device of specified key
func (d *BboltDB) DeleteDeviceByKey(key string) error {
	err := db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketName))
		return bucket.Delete([]byte(key))
	})
	return err
}

var (
	bboltLiveTokenSeqMu sync.Mutex
	bboltLiveTokenSeq   = make(map[string]uint64)
	bboltLiveTokenCount uint64
)

func nextLiveTokenSeq(k string) uint64 {
	bboltLiveTokenSeqMu.Lock()
	defer bboltLiveTokenSeqMu.Unlock()
	bboltLiveTokenCount++
	bboltLiveTokenSeq[k] = bboltLiveTokenCount
	return bboltLiveTokenCount
}

func getLiveTokenSeq(k string) uint64 {
	bboltLiveTokenSeqMu.Lock()
	defer bboltLiveTokenSeqMu.Unlock()
	return bboltLiveTokenSeq[k]
}

// liveTokenKey builds the bbolt key for a Live Activity token.
func liveTokenKey(deviceKey, kind, token string) []byte {
	return []byte(deviceKey + "\x00" + kind + "\x00" + token)
}

// SaveLiveToken saves a push-to-start or activity token for a device.
func (d *BboltDB) SaveLiveToken(deviceKey, kind, token, activityID string) error {
	record := LiveToken{
		DeviceKey:  deviceKey,
		Token:      token,
		Kind:       kind,
		ActivityID: activityID,
		UpdatedAt:  time.Now().Unix(),
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}

	return db.Update(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists([]byte(liveTokenBucketName))
		if err != nil {
			return err
		}

		if kind == LiveTokenKindPushToStart {
			// A device has at most one push-to-start token.
			if err := deleteLiveTokensInTx(bucket, deviceKey, LiveTokenKindPushToStart); err != nil {
				return err
			}
		}

		key := liveTokenKey(deviceKey, kind, token)
		if err := bucket.Put(key, data); err != nil {
			return err
		}
		nextLiveTokenSeq(string(key))

		if kind == LiveTokenKindActivity {
			prefix := []byte(deviceKey + "\x00" + LiveTokenKindActivity + "\x00")
			type seqToken struct {
				token LiveToken
				seq   uint64
			}
			var items []seqToken
			if err := bucket.ForEach(func(k, v []byte) error {
				if bytes.HasPrefix(k, prefix) {
					var t LiveToken
					if err := json.Unmarshal(v, &t); err == nil {
						items = append(items, seqToken{token: t, seq: getLiveTokenSeq(string(k))})
					}
				}
				return nil
			}); err != nil {
				return err
			}
			if len(items) > maxLiveActivityTokens {
				sort.Slice(items, func(i, j int) bool {
					if items[i].token.UpdatedAt != items[j].token.UpdatedAt {
						return items[i].token.UpdatedAt > items[j].token.UpdatedAt
					}
					if items[i].seq != items[j].seq {
						return items[i].seq > items[j].seq
					}
					return items[i].token.Token > items[j].token.Token
				})
				for _, stale := range items[maxLiveActivityTokens:] {
					if err := bucket.Delete(liveTokenKey(deviceKey, LiveTokenKindActivity, stale.token.Token)); err != nil {
						return err
					}
				}
			}
		}

		return nil
	})
}

// LiveTokensByKey returns all Live Activity tokens stored for a device.
func (d *BboltDB) LiveTokensByKey(deviceKey string) ([]LiveToken, error) {
	tokens := make([]LiveToken, 0)
	prefix := []byte(deviceKey + "\x00")
	err := db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(liveTokenBucketName))
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(k, v []byte) error {
			if bytes.HasPrefix(k, prefix) {
				var t LiveToken
				if err := json.Unmarshal(v, &t); err != nil {
					return err
				}
				tokens = append(tokens, t)
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	sortLiveTokens(tokens)
	return tokens, nil
}

// DeleteLiveToken deletes a specific token for a device regardless of kind.
func (d *BboltDB) DeleteLiveToken(deviceKey, token string) error {
	return db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(liveTokenBucketName))
		if bucket == nil {
			return nil
		}
		prefix := []byte(deviceKey + "\x00")
		suffix := []byte("\x00" + token)
		var keysToDelete [][]byte
		if err := bucket.ForEach(func(k, v []byte) error {
			if bytes.HasPrefix(k, prefix) && bytes.HasSuffix(k, suffix) {
				keysToDelete = append(keysToDelete, append([]byte(nil), k...))
			}
			return nil
		}); err != nil {
			return err
		}
		for _, k := range keysToDelete {
			if err := bucket.Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteLiveTokensByKey deletes tokens of a given kind for a device; empty kind deletes all kinds.
func (d *BboltDB) DeleteLiveTokensByKey(deviceKey, kind string) error {
	return db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(liveTokenBucketName))
		if bucket == nil {
			return nil
		}
		return deleteLiveTokensInTx(bucket, deviceKey, kind)
	})
}

func deleteLiveTokensInTx(bucket *bbolt.Bucket, deviceKey, kind string) error {
	prefix := deviceKey + "\x00"
	if kind != "" {
		prefix += kind + "\x00"
	}
	prefixBytes := []byte(prefix)
	var keysToDelete [][]byte
	if err := bucket.ForEach(func(k, v []byte) error {
		if bytes.HasPrefix(k, prefixBytes) {
			keysToDelete = append(keysToDelete, append([]byte(nil), k...))
		}
		return nil
	}); err != nil {
		return err
	}
	for _, k := range keysToDelete {
		if err := bucket.Delete(k); err != nil {
			return err
		}
	}
	return nil
}

// bboltSetup setup the bbolt database
func bboltSetup(dataDir string) {
	dbOnce.Do(func() {
		logger.Infof("init database [%s]...", dataDir)
		if _, err := os.Stat(dataDir); os.IsNotExist(err) {
			if err = os.MkdirAll(dataDir, 0755); err != nil {
				logger.Fatalf("failed to create database storage dir(%s): %v", dataDir, err)
			}
		} else if err != nil {
			logger.Fatalf("failed to open database storage dir(%s): %v", dataDir, err)
		}

		bboltDB, err := bbolt.Open(filepath.Join(dataDir, "bark.db"), 0600, nil)
		if err != nil {
			logger.Fatalf("failed to create database file(%s): %v", filepath.Join(dataDir, "bark.db"), err)
		}
		err = bboltDB.Update(func(tx *bbolt.Tx) error {
			if _, err := tx.CreateBucketIfNotExists([]byte(bucketName)); err != nil {
				return err
			}
			_, err := tx.CreateBucketIfNotExists([]byte(liveTokenBucketName))
			return err
		})
		if err != nil {
			logger.Fatalf("failed to create database bucket: %v", err)
		}
		db = bboltDB
	})
}
