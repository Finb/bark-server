package apns

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/sideshow/apns2"
)

const (
	defaultLiveActivityBundleID      = "me.fin.bark"
	defaultLiveActivityAttributesTyp = "LiveActivityAttributes"
	liveActivityTopicSuffix          = ".push-type.liveactivity"
)

var (
	liveActivityConfigMu sync.RWMutex
	liveBundleID         = defaultLiveActivityBundleID
	liveAttributesType   = defaultLiveActivityAttributesTyp
)

// SetLiveActivityConfig updates the default bundle ID and attributes type used for
// Live Activity pushes. Empty values fall back to the defaults.
func SetLiveActivityConfig(bundleID, attributesType string) {
	liveActivityConfigMu.Lock()
	defer liveActivityConfigMu.Unlock()
	if bundleID == "" {
		bundleID = defaultLiveActivityBundleID
	}
	if attributesType == "" {
		attributesType = defaultLiveActivityAttributesTyp
	}
	liveBundleID = bundleID
	liveAttributesType = attributesType
}

func getLiveActivityConfig() (bundleID, attributesType string) {
	liveActivityConfigMu.RLock()
	defer liveActivityConfigMu.RUnlock()
	return liveBundleID, liveAttributesType
}

// LiveActivityMessage describes a Live Activity push to send via APNs.
type LiveActivityMessage struct {
	Token          string
	Event          string
	Style          string
	Title          string
	Subtitle       string
	Progress       float64
	StartAt        int64
	EndAt          int64
	Emoji          string
	DismissalDate  int64
	AttributesType string // optional override
	BundleID       string // optional override
}

// BuildLiveActivityPayload builds the APNs JSON payload for a Live Activity push.
func BuildLiveActivityPayload(msg *LiveActivityMessage) ([]byte, error) {
	if msg == nil {
		return nil, fmt.Errorf("live activity message is nil")
	}

	_, defaultAttributesType := getLiveActivityConfig()
	attributesType := msg.AttributesType
	if attributesType == "" {
		attributesType = defaultAttributesType
	}

	// Always include all six content-state keys (zero values included) so the
	// Swift ContentState decoder never sees a missing key.
	contentState := map[string]interface{}{
		"title":    msg.Title,
		"subtitle": msg.Subtitle,
		"progress": msg.Progress,
		"startAt":  msg.StartAt,
		"endAt":    msg.EndAt,
		"emoji":    msg.Emoji,
	}

	aps := map[string]interface{}{
		"timestamp":     time.Now().Unix(),
		"event":         msg.Event,
		"content-state": contentState,
	}

	switch msg.Event {
	case "start":
		aps["attributes-type"] = attributesType
		aps["attributes"] = map[string]interface{}{
			"style": msg.Style,
		}
		alertTitle := msg.Title
		if alertTitle == "" {
			alertTitle = "Bark"
		}
		aps["alert"] = map[string]interface{}{
			"title": alertTitle,
			"body":  msg.Subtitle,
		}
	case "end":
		if msg.DismissalDate > 0 {
			aps["dismissal-date"] = msg.DismissalDate
		}
	}

	if msg.Event == "start" || msg.Event == "update" {
		if msg.EndAt > 0 {
			aps["stale-date"] = msg.EndAt + 60
		} else {
			aps["stale-date"] = time.Now().Unix() + 900
		}
	}

	return json.Marshal(map[string]interface{}{
		"aps": aps,
	})
}

// BuildLiveActivityNotification builds an apns2 notification for a Live Activity push.
func BuildLiveActivityNotification(msg *LiveActivityMessage) (*apns2.Notification, error) {
	if msg == nil {
		return nil, fmt.Errorf("live activity message is nil")
	}
	payloadBytes, err := BuildLiveActivityPayload(msg)
	if err != nil {
		return nil, err
	}

	bundleID, _ := getLiveActivityConfig()
	if msg.BundleID != "" {
		bundleID = msg.BundleID
	}

	return &apns2.Notification{
		DeviceToken: msg.Token,
		Topic:       bundleID + liveActivityTopicSuffix,
		PushType:    apns2.PushTypeLiveActivity,
		Priority:    apns2.PriorityHigh,
		Payload:     payloadBytes,
	}, nil
}

// PushLiveActivity sends a Live Activity push notification through the APNs client pool.
func PushLiveActivity(msg *LiveActivityMessage) (code int, err error) {
	notification, err := BuildLiveActivityNotification(msg)
	if err != nil {
		return 500, err
	}
	notification.Expiration = time.Now().Add(time.Hour)

	client := <-clients // grab a client from the pool
	clients <- client   // add the client back to the pool

	resp, err := client.Push(notification)
	if err != nil {
		return 500, err
	}
	if resp.StatusCode != 200 {
		return resp.StatusCode, fmt.Errorf("%s", resp.Reason)
	}
	return 200, nil
}
