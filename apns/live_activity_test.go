package apns

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sideshow/apns2"
)

func decodeLivePayload(t *testing.T, raw []byte) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("failed to unmarshal payload: %v, raw: %s", err, string(raw))
	}
	return m
}

func getLiveAPS(t *testing.T, m map[string]interface{}) map[string]interface{} {
	t.Helper()
	aps, ok := m["aps"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing or invalid aps object: %v", m)
	}
	return aps
}

func assertContentStateSixKeys(t *testing.T, aps map[string]interface{}) map[string]interface{} {
	t.Helper()
	cs, ok := aps["content-state"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing or invalid content-state: %v", aps)
	}
	for _, key := range []string{"title", "subtitle", "progress", "startAt", "endAt", "emoji"} {
		if _, exists := cs[key]; !exists {
			t.Fatalf("content-state missing key %q: %v", key, cs)
		}
	}
	return cs
}

func TestLiveActivityPayloadStart(t *testing.T) {
	SetLiveActivityConfig("me.fin.bark", "LiveActivityAttributes")
	defer SetLiveActivityConfig("me.fin.bark", "LiveActivityAttributes")

	msg := &LiveActivityMessage{
		Token:    "abcdef0123456789",
		Event:    "start",
		Style:    "progress",
		Title:    "Package",
		Subtitle: "On the way",
		Progress: 0.45,
		StartAt:  1700000000,
		EndAt:    1700003600,
		Emoji:    "📦",
	}

	raw, err := BuildLiveActivityPayload(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityPayload error: %v", err)
	}
	aps := getLiveAPS(t, decodeLivePayload(t, raw))

	if _, ok := aps["timestamp"].(float64); !ok || aps["timestamp"].(float64) <= 0 {
		t.Fatalf("invalid timestamp: %v", aps["timestamp"])
	}
	if aps["event"] != "start" {
		t.Fatalf("expected event start, got %v", aps["event"])
	}
	if aps["attributes-type"] != "LiveActivityAttributes" {
		t.Fatalf("expected default attributes-type LiveActivityAttributes, got %v", aps["attributes-type"])
	}
	attrs, ok := aps["attributes"].(map[string]interface{})
	if !ok || attrs["style"] != "progress" {
		t.Fatalf("expected attributes.style progress, got %v", aps["attributes"])
	}

	cs := assertContentStateSixKeys(t, aps)
	if cs["title"] != "Package" || cs["subtitle"] != "On the way" || cs["emoji"] != "📦" {
		t.Fatalf("unexpected content-state strings: %v", cs)
	}
	if cs["progress"] != 0.45 || cs["startAt"] != float64(1700000000) || cs["endAt"] != float64(1700003600) {
		t.Fatalf("unexpected content-state numbers: %v", cs)
	}

	alert, ok := aps["alert"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected alert when title is non-empty, got %v", aps["alert"])
	}
	if alert["title"] != "Package" || alert["body"] != "On the way" {
		t.Fatalf("unexpected alert content: %v", alert)
	}

	// F1: start with endAt must set stale-date = endAt + 60
	staleDate, ok := aps["stale-date"].(float64)
	if !ok {
		t.Fatalf("expected stale-date for start event, got %v", aps["stale-date"])
	}
	if staleDate != float64(1700003660) {
		t.Fatalf("expected stale-date %d, got %v", 1700003660, aps["stale-date"])
	}

	// Empty title must still include alert with default title "Bark"
	msg.Title = ""
	msg.Subtitle = "Fallback body"
	raw, err = BuildLiveActivityPayload(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityPayload error: %v", err)
	}
	aps = getLiveAPS(t, decodeLivePayload(t, raw))
	alert, ok = aps["alert"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected alert when title is empty, got %v", aps["alert"])
	}
	if alert["title"] != "Bark" || alert["body"] != "Fallback body" {
		t.Fatalf("unexpected default alert content: %v", alert)
	}

	// Custom attributes type override on message
	msg.AttributesType = "CustomAttributes"
	raw, err = BuildLiveActivityPayload(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityPayload error: %v", err)
	}
	aps = getLiveAPS(t, decodeLivePayload(t, raw))
	if aps["attributes-type"] != "CustomAttributes" {
		t.Fatalf("expected custom attributes-type, got %v", aps["attributes-type"])
	}
}

func TestLiveActivityPayloadStartStaleDateWithoutEndAt(t *testing.T) {
	msg := &LiveActivityMessage{
		Token: "abcdef0123456789",
		Event: "start",
		Style: "timer",
		Title: "Timer",
		// EndAt intentionally 0
	}

	before := time.Now().Unix()
	raw, err := BuildLiveActivityPayload(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityPayload error: %v", err)
	}
	after := time.Now().Unix()

	aps := getLiveAPS(t, decodeLivePayload(t, raw))
	staleDate, ok := aps["stale-date"].(float64)
	if !ok {
		t.Fatalf("expected stale-date for start event, got %v", aps["stale-date"])
	}
	got := int64(staleDate)
	min := before + 900
	max := after + 900
	if got < min || got > max {
		t.Fatalf("expected stale-date in range [%d, %d], got %d", min, max, got)
	}
}

func TestLiveActivityPayloadUpdate(t *testing.T) {
	msg := &LiveActivityMessage{
		Token: "abcdef0123456789",
		Event: "update",
		EndAt: 1700003600,
		// Other fields left zero-value to verify zero values are serialized
	}
	raw, err := BuildLiveActivityPayload(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityPayload error: %v", err)
	}
	aps := getLiveAPS(t, decodeLivePayload(t, raw))

	if aps["event"] != "update" {
		t.Fatalf("expected event update, got %v", aps["event"])
	}
	cs := assertContentStateSixKeys(t, aps)
	if cs["title"] != "" || cs["subtitle"] != "" || cs["emoji"] != "" {
		t.Fatalf("expected zero-value strings in content-state: %v", cs)
	}
	if cs["progress"] != float64(0) || cs["startAt"] != float64(0) || cs["endAt"] != float64(1700003600) {
		t.Fatalf("unexpected content-state numbers: %v", cs)
	}
	if _, exists := aps["attributes"]; exists {
		t.Fatalf("update payload must not contain attributes")
	}
	if _, exists := aps["attributes-type"]; exists {
		t.Fatalf("update payload must not contain attributes-type")
	}
	if _, exists := aps["alert"]; exists {
		t.Fatalf("update payload must not contain alert")
	}
	if _, exists := aps["dismissal-date"]; exists {
		t.Fatalf("update payload must not contain dismissal-date")
	}

	// F1: update with endAt must set stale-date = endAt + 60
	staleDate, ok := aps["stale-date"].(float64)
	if !ok {
		t.Fatalf("expected stale-date for update event, got %v", aps["stale-date"])
	}
	if staleDate != float64(1700003660) {
		t.Fatalf("expected stale-date %d, got %v", 1700003660, aps["stale-date"])
	}
}

func TestLiveActivityPayloadEnd(t *testing.T) {
	msg := &LiveActivityMessage{
		Token:         "abcdef0123456789",
		Event:         "end",
		Title:         "Done",
		DismissalDate: 1700003600,
	}
	raw, err := BuildLiveActivityPayload(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityPayload error: %v", err)
	}
	aps := getLiveAPS(t, decodeLivePayload(t, raw))
	if aps["event"] != "end" {
		t.Fatalf("expected event end, got %v", aps["event"])
	}
	if aps["dismissal-date"] != float64(1700003600) {
		t.Fatalf("expected dismissal-date 1700003600, got %v", aps["dismissal-date"])
	}
	assertContentStateSixKeys(t, aps)
	if _, exists := aps["attributes"]; exists {
		t.Fatalf("end payload must not contain attributes")
	}
	// F1: end must not contain stale-date
	if _, exists := aps["stale-date"]; exists {
		t.Fatalf("end payload must not contain stale-date")
	}

	// Without dismissal date
	msg.DismissalDate = 0
	raw, err = BuildLiveActivityPayload(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityPayload error: %v", err)
	}
	aps = getLiveAPS(t, decodeLivePayload(t, raw))
	if _, exists := aps["dismissal-date"]; exists {
		t.Fatalf("dismissal-date must be omitted when 0")
	}
	if _, exists := aps["stale-date"]; exists {
		t.Fatalf("end payload must not contain stale-date when dismissal-date omitted")
	}
}

func TestLiveActivityNotification(t *testing.T) {
	SetLiveActivityConfig("me.fin.bark", "LiveActivityAttributes")
	defer SetLiveActivityConfig("me.fin.bark", "LiveActivityAttributes")

	msg := &LiveActivityMessage{
		Token: "abcdef0123456789",
		Event: "start",
		Style: "timer",
		Title: "Timer",
	}
	n, err := BuildLiveActivityNotification(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityNotification error: %v", err)
	}
	if n.Topic != "me.fin.bark.push-type.liveactivity" {
		t.Fatalf("unexpected topic: %s", n.Topic)
	}
	if n.PushType != apns2.PushTypeLiveActivity {
		t.Fatalf("unexpected push type: %s", n.PushType)
	}
	if n.Priority != 10 {
		t.Fatalf("unexpected priority: %d", n.Priority)
	}
	if n.DeviceToken != msg.Token {
		t.Fatalf("unexpected device token: %s", n.DeviceToken)
	}
	// Notification MarshalJSON must emit the raw payload JSON (not base64)
	marshaled, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("failed to marshal notification: %v", err)
	}
	aps := getLiveAPS(t, decodeLivePayload(t, marshaled))
	if aps["event"] != "start" {
		t.Fatalf("unexpected marshaled payload: %s", string(marshaled))
	}

	// Custom bundle ID via SetLiveActivityConfig
	SetLiveActivityConfig("com.example.custom", "CustomAttributes")
	n, err = BuildLiveActivityNotification(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityNotification error: %v", err)
	}
	if n.Topic != "com.example.custom.push-type.liveactivity" {
		t.Fatalf("unexpected custom topic: %s", n.Topic)
	}
	rawPayload, ok := n.Payload.([]byte)
	if !ok {
		t.Fatalf("expected []byte payload, got %T", n.Payload)
	}
	aps = getLiveAPS(t, decodeLivePayload(t, rawPayload))
	if aps["attributes-type"] != "CustomAttributes" {
		t.Fatalf("unexpected attributes-type after config: %v", aps["attributes-type"])
	}

	// Per-message BundleID override
	msg.BundleID = "org.override.app"
	n, err = BuildLiveActivityNotification(msg)
	if err != nil {
		t.Fatalf("BuildLiveActivityNotification error: %v", err)
	}
	if n.Topic != "org.override.app.push-type.liveactivity" {
		t.Fatalf("unexpected per-message override topic: %s", n.Topic)
	}
}
