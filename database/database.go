package database

import (
	"encoding/json"
	"sort"
)

// Supported device types
const (
	DeviceTypeIOS     = "ios"
	DeviceTypeWatchOS = "watchos"
)

// Live Activity token kinds
const (
	LiveTokenKindPushToStart = "push_to_start"
	LiveTokenKindActivity    = "activity"

	// maxLiveActivityTokens is the maximum number of activity tokens kept per device.
	maxLiveActivityTokens = 8
)

// LiveToken describes a Live Activity push token associated with a device.
type LiveToken struct {
	DeviceKey  string `json:"device_key"`
	Token      string `json:"token"`
	Kind       string `json:"kind"`
	ActivityID string `json:"activity_id,omitempty"`
	UpdatedAt  int64  `json:"updated_at"`
}

// DeviceRecord describes a registered device's APNs token and device type.
type DeviceRecord struct {
	Token     string `json:"token"`
	Type      string `json:"type"`
	UpdatedAt int64  `json:"updated_at"`
}

// normalizeDeviceType returns the default device type when it is empty.
func normalizeDeviceType(deviceType string) string {
	if deviceType == "" {
		return DeviceTypeIOS
	}
	return deviceType
}

// parseDeviceRecord parses a stored device record.
// Compatible with legacy raw token values, which are treated as iOS devices.
func parseDeviceRecord(raw string) *DeviceRecord {
	record := &DeviceRecord{}
	if err := json.Unmarshal([]byte(raw), record); err != nil {
		return &DeviceRecord{Token: raw, Type: DeviceTypeIOS}
	}
	record.Type = normalizeDeviceType(record.Type)
	return record
}

// sortLiveTokens sorts tokens with push-to-start tokens first and activity tokens
// ordered from newest to oldest.
func sortLiveTokens(tokens []LiveToken) {
	sort.Slice(tokens, func(i, j int) bool {
		if (tokens[i].Kind == LiveTokenKindPushToStart) != (tokens[j].Kind == LiveTokenKindPushToStart) {
			return tokens[i].Kind == LiveTokenKindPushToStart
		}
		if tokens[i].Kind != tokens[j].Kind {
			return tokens[i].Kind < tokens[j].Kind
		}
		if tokens[i].UpdatedAt != tokens[j].UpdatedAt {
			return tokens[i].UpdatedAt > tokens[j].UpdatedAt
		}
		return tokens[i].Token > tokens[j].Token
	})
}

// Database defines all of the db operation
type Database interface {
	CountAll() (int, error)                                             //Get db records count
	DeviceTokenByKey(key string) (*DeviceRecord, error)                 //Get specified device's token
	SaveDeviceTokenByKey(key, token, deviceType string) (string, error) //Create or update specified devices's token
	DeleteDeviceByKey(key string) error                                 //Delete specified device
	SaveLiveToken(deviceKey, kind, token, activityID string) error      //Save a Live Activity token
	LiveTokensByKey(deviceKey string) ([]LiveToken, error)              //Get Live Activity tokens for a device
	DeleteLiveToken(deviceKey, token string) error                      //Delete a specific Live Activity token
	DeleteLiveTokensByKey(deviceKey, kind string) error                 //Delete Live Activity tokens by device and kind (empty kind deletes all kinds)
	Close() error                                                       //Close the database
}
