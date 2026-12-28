package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/finb/bark-server/v2/apns"
	"github.com/finb/bark-server/v2/database"
	"github.com/gofiber/fiber/v2"
)

// sendLiveActivity is a variable so tests can stub APNs delivery without network access.
var sendLiveActivity = apns.PushLiveActivity

// LiveRegisterRequest is the request body for POST /register/live.
type LiveRegisterRequest struct {
	DeviceKey        string `json:"device_key"`
	PushToStartToken string `json:"push_to_start_token"`
	ActivityToken    string `json:"activity_token"`
	ActivityID       string `json:"activity_id"`
}

// LiveEventRequest is the request body for /live/start, /live/update and /live/end.
type LiveEventRequest struct {
	DeviceKey     string  `json:"device_key"`
	Style         string  `json:"style"`
	Title         string  `json:"title"`
	Subtitle      string  `json:"subtitle"`
	Progress      float64 `json:"progress"`
	StartAt       int64   `json:"startAt"`
	EndAt         int64   `json:"endAt"`
	Emoji         string  `json:"emoji"`
	ActivityToken string  `json:"activity_token"`
	DismissalDate int64   `json:"dismissalDate"`
}

func init() {
	registerRoute("live", func(router fiber.Router) {
		router.Post("/register/live", routeRegisterLive)
		router.Post("/live/start", routeLiveStart)
		router.Post("/live/update", routeLiveUpdate)
		router.Post("/live/end", routeLiveEnd)
	})
}

func bindLiveJSON(c *fiber.Ctx, out interface{}) error {
	if err := c.BodyParser(out); err != nil {
		if jsonErr := json.Unmarshal(c.Body(), out); jsonErr != nil {
			return err
		}
	}
	return nil
}

func routeRegisterLive(c *fiber.Ctx) error {
	var req LiveRegisterRequest
	if err := bindLiveJSON(c, &req); err != nil {
		return c.Status(400).JSON(failed(400, "request bind failed: %v", err))
	}

	activityTokens, code, err := saveLiveRegistration(&req)
	if err != nil {
		return c.Status(code).JSON(failed(code, "%s", err.Error()))
	}

	return c.Status(200).JSON(data(map[string]interface{}{
		"device_key":      req.DeviceKey,
		"activity_tokens": activityTokens,
	}))
}

func routeLiveStart(c *fiber.Ctx) error {
	var req LiveEventRequest
	if err := bindLiveJSON(c, &req); err != nil {
		return c.Status(400).JSON(failed(400, "request bind failed: %v", err))
	}

	code, err := sendLiveStart(&req)
	if err != nil {
		return c.Status(code).JSON(failed(code, "%s", err.Error()))
	}
	return c.Status(200).JSON(success())
}

func routeLiveUpdate(c *fiber.Ctx) error {
	var req LiveEventRequest
	if err := bindLiveJSON(c, &req); err != nil {
		return c.Status(400).JSON(failed(400, "request bind failed: %v", err))
	}

	code, err := sendLiveUpdate(&req)
	if err != nil {
		return c.Status(code).JSON(failed(code, "%s", err.Error()))
	}
	return c.Status(200).JSON(success())
}

func routeLiveEnd(c *fiber.Ctx) error {
	var req LiveEventRequest
	if err := bindLiveJSON(c, &req); err != nil {
		return c.Status(400).JSON(failed(400, "request bind failed: %v", err))
	}

	code, err := sendLiveEnd(&req)
	if err != nil {
		return c.Status(code).JSON(failed(code, "%s", err.Error()))
	}
	return c.Status(200).JSON(success())
}

func isHexLiveToken(s string) bool {
	if len(s) < 8 || len(s) > 160 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
			return false
		}
	}
	return true
}

// saveLiveRegistration validates and stores push-to-start and/or activity tokens.
// Returns the device's activity tokens, an HTTP status code, and an error.
func saveLiveRegistration(req *LiveRegisterRequest) ([]string, int, error) {
	if req.DeviceKey == "" {
		return nil, 400, fmt.Errorf("device key is empty")
	}
	if _, err := db.DeviceTokenByKey(req.DeviceKey); err != nil {
		return nil, 400, fmt.Errorf("device not found: %v", err)
	}
	if req.PushToStartToken == "" && req.ActivityToken == "" {
		return nil, 400, fmt.Errorf("token is empty")
	}
	if req.PushToStartToken != "" && !isHexLiveToken(req.PushToStartToken) {
		return nil, 400, fmt.Errorf("invalid token")
	}
	if req.ActivityToken != "" && !isHexLiveToken(req.ActivityToken) {
		return nil, 400, fmt.Errorf("invalid token")
	}

	if req.PushToStartToken != "" {
		if err := db.SaveLiveToken(req.DeviceKey, database.LiveTokenKindPushToStart, req.PushToStartToken, ""); err != nil {
			return nil, 500, fmt.Errorf("failed to save push-to-start token: %v", err)
		}
	}
	if req.ActivityToken != "" {
		if err := db.SaveLiveToken(req.DeviceKey, database.LiveTokenKindActivity, req.ActivityToken, req.ActivityID); err != nil {
			return nil, 500, fmt.Errorf("failed to save activity token: %v", err)
		}
	}

	return listActivityTokens(req.DeviceKey)
}

func listActivityTokens(deviceKey string) ([]string, int, error) {
	stored, err := db.LiveTokensByKey(deviceKey)
	if err != nil {
		return nil, 500, fmt.Errorf("failed to list activity tokens: %v", err)
	}
	activityTokens := make([]string, 0)
	for _, t := range stored {
		if t.Kind == database.LiveTokenKindActivity {
			activityTokens = append(activityTokens, t.Token)
		}
	}
	return activityTokens, 200, nil
}

func isValidLiveStyle(style string) bool {
	switch style {
	case "progress", "timer", "text", "countdown":
		return true
	default:
		return false
	}
}

func validateLiveEvent(req *LiveEventRequest, isStart bool) (int, error) {
	if req.DeviceKey == "" {
		return 400, fmt.Errorf("device key is empty")
	}
	if isStart {
		if req.Style == "" {
			return 400, fmt.Errorf("style is required")
		}
		if !isValidLiveStyle(req.Style) {
			return 400, fmt.Errorf("invalid style: %s", req.Style)
		}
	}
	if req.Progress < 0 || req.Progress > 1 {
		return 400, fmt.Errorf("progress must be between 0 and 1")
	}
	if req.StartAt < 0 {
		return 400, fmt.Errorf("startAt must not be negative")
	}
	if req.EndAt < 0 {
		return 400, fmt.Errorf("endAt must not be negative")
	}
	if isStart {
		if req.Style == "countdown" && req.EndAt <= 0 {
			return 400, fmt.Errorf("endAt is required for countdown style")
		}
		if req.Style == "timer" && req.StartAt <= 0 && req.EndAt <= 0 {
			return 400, fmt.Errorf("startAt or endAt is required for timer style")
		}
	}
	return 200, nil
}

func isInvalidLiveTokenError(code int, err error) bool {
	if code == 410 {
		return true
	}
	if code == 400 && err != nil {
		reason := err.Error()
		if strings.Contains(reason, "BadDeviceToken") ||
			strings.Contains(reason, "Unregistered") ||
			strings.Contains(reason, "DeviceTokenNotForTopic") {
			return true
		}
	}
	return false
}

// sendLiveStart sends a push-to-start Live Activity push to the device's push-to-start token.
func sendLiveStart(req *LiveEventRequest) (int, error) {
	if code, err := validateLiveEvent(req, true); err != nil {
		return code, err
	}

	stored, err := db.LiveTokensByKey(req.DeviceKey)
	if err != nil {
		return 500, fmt.Errorf("failed to query live tokens: %v", err)
	}
	pushToStartToken := ""
	for _, t := range stored {
		if t.Kind == database.LiveTokenKindPushToStart && t.Token != "" {
			pushToStartToken = t.Token
			break
		}
	}
	if pushToStartToken == "" {
		return 404, fmt.Errorf("push-to-start token not found")
	}

	msg := &apns.LiveActivityMessage{
		Token:    pushToStartToken,
		Event:    "start",
		Style:    req.Style,
		Title:    req.Title,
		Subtitle: req.Subtitle,
		Progress: req.Progress,
		StartAt:  req.StartAt,
		EndAt:    req.EndAt,
		Emoji:    req.Emoji,
	}

	code, err := sendLiveActivity(msg)
	if isInvalidLiveTokenError(code, err) {
		_ = db.DeleteLiveToken(req.DeviceKey, pushToStartToken)
		if code == 0 {
			code = 410
		}
		if err != nil {
			return code, fmt.Errorf("%s", err.Error())
		}
		return code, fmt.Errorf("push-to-start token is invalid")
	}
	if err != nil {
		return 500, fmt.Errorf("push failed: %v", err)
	}
	if code != 200 {
		return 500, fmt.Errorf("push failed: unexpected status %d", code)
	}
	return 200, nil
}

func targetActivityTokens(deviceKey, activityToken string) ([]string, int, error) {
	stored, err := db.LiveTokensByKey(deviceKey)
	if err != nil {
		return nil, 500, fmt.Errorf("failed to query live tokens: %v", err)
	}
	seen := make(map[string]bool)
	tokens := make([]string, 0)
	for _, t := range stored {
		if t.Kind != database.LiveTokenKindActivity || t.Token == "" {
			continue
		}
		if activityToken != "" && t.Token != activityToken {
			continue
		}
		if !seen[t.Token] {
			seen[t.Token] = true
			tokens = append(tokens, t.Token)
		}
	}
	return tokens, 200, nil
}

// sendLiveUpdate sends an event=update push to the targeted activity tokens.
func sendLiveUpdate(req *LiveEventRequest) (int, error) {
	if code, err := validateLiveEvent(req, false); err != nil {
		return code, err
	}

	tokens, code, err := targetActivityTokens(req.DeviceKey, req.ActivityToken)
	if err != nil {
		return code, err
	}
	if len(tokens) == 0 {
		return 404, fmt.Errorf("activity not found")
	}

	succeeded := 0
	invalidCount := 0
	var transientErr error

	for _, token := range tokens {
		msg := &apns.LiveActivityMessage{
			Token:    token,
			Event:    "update",
			Title:    req.Title,
			Subtitle: req.Subtitle,
			Progress: req.Progress,
			StartAt:  req.StartAt,
			EndAt:    req.EndAt,
			Emoji:    req.Emoji,
		}
		code, err := sendLiveActivity(msg)
		if err == nil && code == 200 {
			succeeded++
			continue
		}
		if isInvalidLiveTokenError(code, err) {
			invalidCount++
			_ = db.DeleteLiveToken(req.DeviceKey, token)
			continue
		}
		if err != nil {
			transientErr = err
		} else {
			transientErr = fmt.Errorf("unexpected status %d", code)
		}
	}

	if succeeded > 0 {
		return 200, nil
	}
	if transientErr != nil {
		return 500, fmt.Errorf("push failed: %v", transientErr)
	}
	if invalidCount > 0 {
		return 404, fmt.Errorf("activity not found")
	}
	return 404, fmt.Errorf("activity not found")
}

// sendLiveEnd sends an event=end push to the targeted activity tokens and removes ended tokens.
func sendLiveEnd(req *LiveEventRequest) (int, error) {
	if code, err := validateLiveEvent(req, false); err != nil {
		return code, err
	}
	if req.DismissalDate < 0 {
		return 400, fmt.Errorf("dismissalDate must not be negative")
	}

	tokens, code, err := targetActivityTokens(req.DeviceKey, req.ActivityToken)
	if err != nil {
		return code, err
	}
	if len(tokens) == 0 {
		// Idempotent: ending an activity with no registered tokens succeeds.
		return 200, nil
	}

	var transientErr error
	for _, token := range tokens {
		msg := &apns.LiveActivityMessage{
			Token:         token,
			Event:         "end",
			Title:         req.Title,
			Subtitle:      req.Subtitle,
			Progress:      req.Progress,
			StartAt:       req.StartAt,
			EndAt:         req.EndAt,
			Emoji:         req.Emoji,
			DismissalDate: req.DismissalDate,
		}
		code, err := sendLiveActivity(msg)
		if (err == nil && code == 200) || isInvalidLiveTokenError(code, err) {
			_ = db.DeleteLiveToken(req.DeviceKey, token)
			continue
		}
		if err != nil {
			transientErr = err
		} else {
			transientErr = fmt.Errorf("unexpected status %d", code)
		}
	}

	if transientErr != nil {
		return 500, fmt.Errorf("push failed: %v", transientErr)
	}
	return 200, nil
}
