package database

import (
	"fmt"
	"os"
)

type EnvBase struct {
}

func NewEnvBase() Database {
	return &EnvBase{}
}

func (d *EnvBase) CountAll() (int, error) {
	return 1, nil
}

func (d *EnvBase) DeviceTokenByKey(key string) (*DeviceRecord, error) {
	if key == os.Getenv("BARK_KEY") {
		return &DeviceRecord{
			Token: os.Getenv("BARK_DEVICE_TOKEN"),
			Type:  normalizeDeviceType(os.Getenv("BARK_DEVICE_TYPE")),
		}, nil
	}
	return nil, fmt.Errorf("key not found")
}

func (d *EnvBase) SaveDeviceTokenByKey(key, token, deviceType string) (string, error) {
	if token == os.Getenv("BARK_DEVICE_TOKEN") {
		return os.Getenv("BARK_KEY"), nil
	}
	return "nil", fmt.Errorf("device token is invalid")
}

func (d *EnvBase) DeleteDeviceByKey(key string) error {
	return fmt.Errorf("not supported")
}

func (d *EnvBase) SaveLiveToken(deviceKey, kind, token, activityID string) error {
	return fmt.Errorf("not supported")
}

func (d *EnvBase) LiveTokensByKey(deviceKey string) ([]LiveToken, error) {
	return []LiveToken{}, nil
}

func (d *EnvBase) DeleteLiveToken(deviceKey, token string) error {
	return fmt.Errorf("not supported")
}

func (d *EnvBase) DeleteLiveTokensByKey(deviceKey, kind string) error {
	return fmt.Errorf("not supported")
}

func (d *EnvBase) Close() error {
	return nil
}
