package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/finb/bark-server/v2/apns"
	"github.com/finb/bark-server/v2/database"
)

const (
	liveTestPushToStartToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	liveTestActivityToken    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func resetLiveTokensForTest(t *testing.T) {
	t.Helper()
	if err := db.DeleteLiveTokensByKey(key, ""); err != nil {
		t.Fatalf("failed to reset live tokens: %v", err)
	}
	t.Cleanup(func() {
		_ = db.DeleteLiveTokensByKey(key, "")
	})
}

func stubSendLiveActivity(t *testing.T, fn func(*apns.LiveActivityMessage) (int, error)) {
	t.Helper()
	orig := sendLiveActivity
	sendLiveActivity = fn
	t.Cleanup(func() {
		sendLiveActivity = orig
	})
}

func postLiveJSON(t *testing.T, path, body string) (int, map[string]interface{}) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	req.Host = "localhost"
	req.Header.Set("Content-Type", "application/json")

	res, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("failed to read response body: %v", err)
	}
	var respMap map[string]interface{}
	if err := json.Unmarshal(raw, &respMap); err != nil {
		t.Fatalf("response is not valid JSON (status %d): %s", res.StatusCode, string(raw))
	}
	if _, ok := respMap["code"]; !ok {
		t.Fatalf("response missing code field: %s", string(raw))
	}
	if _, ok := respMap["timestamp"]; !ok {
		t.Fatalf("response missing timestamp field: %s", string(raw))
	}
	return res.StatusCode, respMap
}

func mustRegisterLiveToken(t *testing.T, pushToStart, activity, activityID string) {
	t.Helper()
	bodyMap := map[string]interface{}{"device_key": key}
	if pushToStart != "" {
		bodyMap["push_to_start_token"] = pushToStart
	}
	if activity != "" {
		bodyMap["activity_token"] = activity
	}
	if activityID != "" {
		bodyMap["activity_id"] = activityID
	}
	raw, _ := json.Marshal(bodyMap)
	status, resp := postLiveJSON(t, "/register/live", string(raw))
	if status != 200 {
		t.Fatalf("failed to register live token: status=%d resp=%v", status, resp)
	}
}

func TestLiveRegisterEndpoint(t *testing.T) {
	resetLiveTokensForTest(t)

	t.Run("valid push_to_start token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		body := fmt.Sprintf(`{"device_key":%q,"push_to_start_token":%q}`, key, liveTestPushToStartToken)
		status, resp := postLiveJSON(t, "/register/live", body)
		if status != 200 {
			t.Fatalf("want 200, got %d: %v", status, resp)
		}
		dataMap, ok := resp["data"].(map[string]interface{})
		if !ok || dataMap["device_key"] != key {
			t.Fatalf("unexpected data in response: %v", resp)
		}
		tokens, err := db.LiveTokensByKey(key)
		if err != nil || len(tokens) != 1 || tokens[0].Kind != database.LiveTokenKindPushToStart || tokens[0].Token != liveTestPushToStartToken {
			t.Fatalf("unexpected stored tokens: %v err=%v", tokens, err)
		}
	})

	t.Run("valid activity token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		body := fmt.Sprintf(`{"device_key":%q,"activity_token":%q,"activity_id":"act-1"}`, key, liveTestActivityToken)
		status, resp := postLiveJSON(t, "/register/live", body)
		if status != 200 {
			t.Fatalf("want 200, got %d: %v", status, resp)
		}
		dataMap := resp["data"].(map[string]interface{})
		actTokens, ok := dataMap["activity_tokens"].([]interface{})
		if !ok || len(actTokens) != 1 || actTokens[0] != liveTestActivityToken {
			t.Fatalf("unexpected activity_tokens in response: %v", dataMap)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 1 || tokens[0].ActivityID != "act-1" {
			t.Fatalf("expected activity_id stored, got %+v", tokens)
		}
	})

	t.Run("missing device_key", func(t *testing.T) {
		status, _ := postLiveJSON(t, "/register/live", `{"push_to_start_token":"`+liveTestPushToStartToken+`"}`)
		if status != 400 {
			t.Fatalf("want 400, got %d", status)
		}
	})

	t.Run("unknown device", func(t *testing.T) {
		status, _ := postLiveJSON(t, "/register/live", `{"device_key":"nonexistent-device-key","push_to_start_token":"`+liveTestPushToStartToken+`"}`)
		if status != 400 {
			t.Fatalf("want 400, got %d", status)
		}
	})

	t.Run("no tokens", func(t *testing.T) {
		status, resp := postLiveJSON(t, "/register/live", fmt.Sprintf(`{"device_key":%q}`, key))
		if status != 400 {
			t.Fatalf("want 400, got %d: %v", status, resp)
		}
	})

	t.Run("invalid hex token", func(t *testing.T) {
		for _, tok := range []string{"zzzzzzzz", "1234567g", "abcd-1234", "abcd_1234"} {
			status, _ := postLiveJSON(t, "/register/live", fmt.Sprintf(`{"device_key":%q,"push_to_start_token":%q}`, key, tok))
			if status != 400 {
				t.Fatalf("token %q: want 400, got %d", tok, status)
			}
			status, _ = postLiveJSON(t, "/register/live", fmt.Sprintf(`{"device_key":%q,"activity_token":%q}`, key, tok))
			if status != 400 {
				t.Fatalf("activity token %q: want 400, got %d", tok, status)
			}
		}
	})

	t.Run("too-short and too-long token", func(t *testing.T) {
		shortTok := "abcdef1" // 7 chars
		status, _ := postLiveJSON(t, "/register/live", fmt.Sprintf(`{"device_key":%q,"push_to_start_token":%q}`, key, shortTok))
		if status != 400 {
			t.Fatalf("short token: want 400, got %d", status)
		}
		longTok := strings.Repeat("a", 161)
		status, _ = postLiveJSON(t, "/register/live", fmt.Sprintf(`{"device_key":%q,"push_to_start_token":%q}`, key, longTok))
		if status != 400 {
			t.Fatalf("too-long token: want 400, got %d", status)
		}
	})

	t.Run("combined request stores both and replaces push_to_start", func(t *testing.T) {
		resetLiveTokensForTest(t)
		body := fmt.Sprintf(`{"device_key":%q,"push_to_start_token":%q,"activity_token":%q,"activity_id":"act-combo"}`,
			key, liveTestPushToStartToken, liveTestActivityToken)
		status, resp := postLiveJSON(t, "/register/live", body)
		if status != 200 {
			t.Fatalf("want 200, got %d: %v", status, resp)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 2 {
			t.Fatalf("expected 2 stored tokens, got %d: %+v", len(tokens), tokens)
		}

		// Replace push_to_start token
		newPushToken := strings.Repeat("c", 64)
		body = fmt.Sprintf(`{"device_key":%q,"push_to_start_token":%q}`, key, newPushToken)
		status, _ = postLiveJSON(t, "/register/live", body)
		if status != 200 {
			t.Fatalf("replace push_to_start: want 200, got %d", status)
		}
		tokens, _ = db.LiveTokensByKey(key)
		pushCount := 0
		actCount := 0
		for _, tok := range tokens {
			if tok.Kind == database.LiveTokenKindPushToStart {
				pushCount++
				if tok.Token != newPushToken {
					t.Fatalf("push_to_start token was not replaced: %s", tok.Token)
				}
			}
			if tok.Kind == database.LiveTokenKindActivity {
				actCount++
			}
		}
		if pushCount != 1 || actCount != 1 {
			t.Fatalf("expected 1 push_to_start and 1 activity token, got %d/%d", pushCount, actCount)
		}
	})

	t.Run("activity tokens trim to most recent 8 and dedupe", func(t *testing.T) {
		resetLiveTokensForTest(t)
		for i := 0; i < 10; i++ {
			tok := fmt.Sprintf("%064x", i+1)
			mustRegisterLiveToken(t, "", tok, fmt.Sprintf("id-%d", i))
		}
		// Re-register an existing one with a new activity_id -> dedupe
		repeatTok := fmt.Sprintf("%064x", 3)
		mustRegisterLiveToken(t, "", repeatTok, "id-updated")

		tokens, err := db.LiveTokensByKey(key)
		if err != nil || len(tokens) != 8 {
			t.Fatalf("expected 8 activity tokens, got %d (err=%v)", len(tokens), err)
		}
		for _, tok := range tokens {
			if tok.Token == repeatTok && tok.ActivityID != "id-updated" {
				t.Fatalf("activity_id not updated on duplicate token: %+v", tok)
			}
		}
	})
}

func TestRegisterLiveAliasCheck(t *testing.T) {
	// Ensure TestMain initialized db/app as expected
	if db == nil || app == nil {
		t.Fatal("db or app is nil; expected TestMain to initialize them")
	}
}

func TestLiveStartEndpoint(t *testing.T) {
	stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
		return 200, nil
	})

	t.Run("validation errors", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, liveTestPushToStartToken, "", "")

		cases := []string{
			`{"style":"progress","progress":0.5}`,                                    // missing device_key
			fmt.Sprintf(`{"device_key":%q}`, key),                                    // missing style
			fmt.Sprintf(`{"device_key":%q,"style":"invalid"}`, key),                  // invalid style
			fmt.Sprintf(`{"device_key":%q,"style":"countdown"}`, key),                // countdown missing endAt
			fmt.Sprintf(`{"device_key":%q,"style":"timer"}`, key),                    // timer without startAt/endAt
			fmt.Sprintf(`{"device_key":%q,"style":"progress","progress":-0.1}`, key), // progress < 0
			fmt.Sprintf(`{"device_key":%q,"style":"progress","progress":1.01}`, key), // progress > 1
			fmt.Sprintf(`{"device_key":%q,"style":"text","startAt":-10}`, key),       // negative startAt
			fmt.Sprintf(`{"device_key":%q,"style":"text","endAt":-10}`, key),         // negative endAt
		}
		for _, body := range cases {
			status, resp := postLiveJSON(t, "/live/start", body)
			if status != 400 {
				t.Fatalf("body %s: want 400, got %d (%v)", body, status, resp)
			}
		}
	})

	t.Run("valid start captures message and builds payload", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, liveTestPushToStartToken, "", "")

		var captured []*apns.LiveActivityMessage
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			captured = append(captured, msg)
			return 200, nil
		})

		body := fmt.Sprintf(`{"device_key":%q,"style":"progress","title":"Delivery","subtitle":"Arriving soon","progress":0.45,"startAt":1700000000,"endAt":1700003600,"emoji":"📦"}`,
			key)
		status, resp := postLiveJSON(t, "/live/start", body)
		if status != 200 {
			t.Fatalf("want 200, got %d: %v", status, resp)
		}
		if len(captured) != 1 {
			t.Fatalf("expected 1 push, got %d", len(captured))
		}
		msg := captured[0]
		if msg.Event != "start" || msg.Token != liveTestPushToStartToken || msg.Style != "progress" ||
			msg.Title != "Delivery" || msg.Subtitle != "Arriving soon" || msg.Progress != 0.45 ||
			msg.Emoji != "📦" || msg.EndAt != 1700003600 || msg.StartAt != 1700000000 {
			t.Fatalf("unexpected captured message: %+v", msg)
		}

		payloadBytes, err := apns.BuildLiveActivityPayload(msg)
		if err != nil {
			t.Fatalf("BuildLiveActivityPayload failed: %v", err)
		}
		var payloadMap map[string]interface{}
		_ = json.Unmarshal(payloadBytes, &payloadMap)
		aps := payloadMap["aps"].(map[string]interface{})
		if aps["event"] != "start" || aps["attributes-type"] != "LiveActivityAttributes" {
			t.Fatalf("unexpected aps payload: %v", aps)
		}
		attrs := aps["attributes"].(map[string]interface{})
		if attrs["style"] != "progress" {
			t.Fatalf("unexpected attributes: %v", attrs)
		}
	})

	t.Run("progress accepts int and float", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, liveTestPushToStartToken, "", "")

		for _, tc := range []struct {
			raw  string
			want float64
		}{
			{`1`, 1},
			{`0`, 0},
			{`0.75`, 0.75},
		} {
			var captured *apns.LiveActivityMessage
			stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
				captured = msg
				return 200, nil
			})
			body := fmt.Sprintf(`{"device_key":%q,"style":"progress","progress":%s}`, key, tc.raw)
			status, _ := postLiveJSON(t, "/live/start", body)
			if status != 200 || captured == nil || captured.Progress != tc.want {
				t.Fatalf("progress %s: status=%d captured=%+v", tc.raw, status, captured)
			}
		}

		// Missing progress defaults to 0
		var captured *apns.LiveActivityMessage
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			captured = msg
			return 200, nil
		})
		status, _ := postLiveJSON(t, "/live/start", fmt.Sprintf(`{"device_key":%q,"style":"text"}`, key))
		if status != 200 || captured.Progress != 0 {
			t.Fatalf("missing progress: status=%d captured=%+v", status, captured)
		}
	})

	t.Run("timer and countdown valid styles", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, liveTestPushToStartToken, "", "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) { return 200, nil })

		for _, body := range []string{
			fmt.Sprintf(`{"device_key":%q,"style":"timer","startAt":1700000000}`, key),
			fmt.Sprintf(`{"device_key":%q,"style":"timer","endAt":1700003600}`, key),
			fmt.Sprintf(`{"device_key":%q,"style":"countdown","endAt":1700003600}`, key),
			fmt.Sprintf(`{"device_key":%q,"style":"text"}`, key),
		} {
			status, _ := postLiveJSON(t, "/live/start", body)
			if status != 200 {
				t.Fatalf("body %s: want 200, got %d", body, status)
			}
		}
	})

	t.Run("missing push-to-start token returns 404", func(t *testing.T) {
		resetLiveTokensForTest(t)
		body := fmt.Sprintf(`{"device_key":%q,"style":"progress","progress":0.5}`, key)
		status, resp := postLiveJSON(t, "/live/start", body)
		if status != 404 {
			t.Fatalf("want 404, got %d: %v", status, resp)
		}
	})

	t.Run("invalid push-to-start token deletes stored token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, liveTestPushToStartToken, "", "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			return 410, fmt.Errorf("Unregistered")
		})
		body := fmt.Sprintf(`{"device_key":%q,"style":"progress","progress":0.5}`, key)
		status, _ := postLiveJSON(t, "/live/start", body)
		if status != 410 && status != 404 {
			t.Fatalf("want APNs status or 404, got %d", status)
		}
		tokens, _ := db.LiveTokensByKey(key)
		for _, tok := range tokens {
			if tok.Kind == database.LiveTokenKindPushToStart {
				t.Fatalf("expected push_to_start token deleted, got %+v", tokens)
			}
		}
	})
}

func TestLiveUpdateEndpoint(t *testing.T) {
	t.Run("no activity token returns 404", func(t *testing.T) {
		resetLiveTokensForTest(t)
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) { return 200, nil })
		status, resp := postLiveJSON(t, "/live/update", fmt.Sprintf(`{"device_key":%q,"title":"T"}`, key))
		if status != 404 {
			t.Fatalf("want 404, got %d: %v", status, resp)
		}
	})

	t.Run("update sends event update to all activity tokens and ignores style", func(t *testing.T) {
		resetLiveTokensForTest(t)
		tok1 := fmt.Sprintf("%064x", 101)
		tok2 := fmt.Sprintf("%064x", 102)
		tok3 := fmt.Sprintf("%064x", 103)
		mustRegisterLiveToken(t, "", tok1, "")
		mustRegisterLiveToken(t, "", tok2, "")
		mustRegisterLiveToken(t, "", tok3, "")

		var captured []*apns.LiveActivityMessage
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			captured = append(captured, msg)
			return 200, nil
		})

		body := fmt.Sprintf(`{"device_key":%q,"title":"Updated","subtitle":"Halfway","progress":0.5,"emoji":"🚚","style":"bogus-ignored"}`, key)
		status, resp := postLiveJSON(t, "/live/update", body)
		if status != 200 {
			t.Fatalf("want 200, got %d: %v", status, resp)
		}
		if len(captured) != 3 {
			t.Fatalf("expected updates sent to all 3 tokens, got %d", len(captured))
		}
		gotTokens := map[string]bool{}
		for _, m := range captured {
			if m.Event != "update" || m.Title != "Updated" || m.Subtitle != "Halfway" || m.Progress != 0.5 || m.Emoji != "🚚" {
				t.Fatalf("unexpected update message: %+v", m)
			}
			gotTokens[m.Token] = true
		}
		if !gotTokens[tok1] || !gotTokens[tok2] || !gotTokens[tok3] {
			t.Fatalf("did not send to all registered tokens: %v", gotTokens)
		}

		// Payload built from update has no attributes or alert
		payloadBytes, err := apns.BuildLiveActivityPayload(captured[0])
		if err != nil {
			t.Fatal(err)
		}
		var pm map[string]interface{}
		_ = json.Unmarshal(payloadBytes, &pm)
		aps := pm["aps"].(map[string]interface{})
		if _, ok := aps["attributes"]; ok {
			t.Fatalf("update payload should not have attributes: %v", aps)
		}
		if _, ok := aps["alert"]; ok {
			t.Fatalf("update payload should not have alert: %v", aps)
		}
	})

	t.Run("target specific activity_token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		tok1 := fmt.Sprintf("%064x", 201)
		tok2 := fmt.Sprintf("%064x", 202)
		mustRegisterLiveToken(t, "", tok1, "")
		mustRegisterLiveToken(t, "", tok2, "")

		var captured []*apns.LiveActivityMessage
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			captured = append(captured, msg)
			return 200, nil
		})
		status, _ := postLiveJSON(t, "/live/update", fmt.Sprintf(`{"device_key":%q,"activity_token":%q,"title":"Only2"}`, key, tok2))
		if status != 200 || len(captured) != 1 || captured[0].Token != tok2 {
			t.Fatalf("expected only token2 updated, status=%d captured=%+v", status, captured)
		}

		// Unknown specific activity_token returns 404
		status, _ = postLiveJSON(t, "/live/update", fmt.Sprintf(`{"device_key":%q,"activity_token":%q}`, key, strings.Repeat("f", 64)))
		if status != 404 {
			t.Fatalf("unknown activity_token: want 404, got %d", status)
		}
	})

	t.Run("invalid token response deletes token and returns 404 when all invalid", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, "", liveTestActivityToken, "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			return 410, fmt.Errorf("Unregistered")
		})

		status, resp := postLiveJSON(t, "/live/update", fmt.Sprintf(`{"device_key":%q,"title":"T"}`, key))
		if status != 404 {
			t.Fatalf("want 404, got %d: %v", status, resp)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 0 {
			t.Fatalf("expected token deleted, got %+v", tokens)
		}
	})

	t.Run("partial success returns 200 and keeps valid token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		badTok := fmt.Sprintf("%064x", 301)
		goodTok := fmt.Sprintf("%064x", 302)
		mustRegisterLiveToken(t, "", badTok, "")
		mustRegisterLiveToken(t, "", goodTok, "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			if msg.Token == badTok {
				return 400, fmt.Errorf("BadDeviceToken")
			}
			return 200, nil
		})

		status, _ := postLiveJSON(t, "/live/update", fmt.Sprintf(`{"device_key":%q,"title":"T"}`, key))
		if status != 200 {
			t.Fatalf("want 200, got %d", status)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 1 || tokens[0].Token != goodTok {
			t.Fatalf("expected only good token remaining, got %+v", tokens)
		}
	})

	t.Run("non-invalid error returns 500 with push failed", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, "", liveTestActivityToken, "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			return 500, fmt.Errorf("connection reset")
		})

		status, resp := postLiveJSON(t, "/live/update", fmt.Sprintf(`{"device_key":%q}`, key))
		if status != 500 {
			t.Fatalf("want 500, got %d: %v", status, resp)
		}
		if msg, _ := resp["message"].(string); !strings.Contains(msg, "push failed") {
			t.Fatalf("expected push failed message, got %v", msg)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 1 {
			t.Fatalf("token should not be deleted on transient error: %+v", tokens)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		resetLiveTokensForTest(t)
		for _, body := range []string{
			`{"progress":0.5}`,
			`{"device_key":"` + key + `","progress":2}`,
			`{"device_key":"` + key + `","startAt":-1}`,
		} {
			status, _ := postLiveJSON(t, "/live/update", body)
			if status != 400 {
				t.Fatalf("body %s: want 400, got %d", body, status)
			}
		}
	})
}

func TestLiveEndEndpoint(t *testing.T) {
	t.Run("no token is idempotent 200", func(t *testing.T) {
		resetLiveTokensForTest(t)
		called := false
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			called = true
			return 200, nil
		})
		status, resp := postLiveJSON(t, "/live/end", fmt.Sprintf(`{"device_key":%q}`, key))
		if status != 200 {
			t.Fatalf("want 200, got %d: %v", status, resp)
		}
		if called {
			t.Fatal("sendLiveActivity should not be called when there are no tokens")
		}
	})

	t.Run("end sends event end and deletes tokens with dismissalDate", func(t *testing.T) {
		resetLiveTokensForTest(t)
		tok1 := fmt.Sprintf("%064x", 401)
		tok2 := fmt.Sprintf("%064x", 402)
		mustRegisterLiveToken(t, "", tok1, "")
		mustRegisterLiveToken(t, "", tok2, "")

		var captured []*apns.LiveActivityMessage
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			captured = append(captured, msg)
			return 200, nil
		})

		body := fmt.Sprintf(`{"device_key":%q,"title":"Finished","dismissalDate":1700003600}`, key)
		status, resp := postLiveJSON(t, "/live/end", body)
		if status != 200 {
			t.Fatalf("want 200, got %d: %v", status, resp)
		}
		if len(captured) != 2 {
			t.Fatalf("expected end sent to 2 tokens, got %d", len(captured))
		}
		for _, msg := range captured {
			if msg.Event != "end" {
				t.Fatalf("expected event end, got %+v", msg)
			}
			if msg.DismissalDate != 1700003600 {
				t.Fatalf("dismissalDate not passed through: %+v", msg)
			}
			payloadBytes, err := apns.BuildLiveActivityPayload(msg)
			if err != nil {
				t.Fatal(err)
			}
			var pm map[string]interface{}
			_ = json.Unmarshal(payloadBytes, &pm)
			aps := pm["aps"].(map[string]interface{})
			if aps["dismissal-date"] != float64(1700003600) {
				t.Fatalf("expected dismissal-date in payload, got %v", aps)
			}
		}

		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 0 {
			t.Fatalf("expected tokens deleted after end, got %+v", tokens)
		}
	})

	t.Run("invalid token 410 still returns 200 and deletes token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, "", liveTestActivityToken, "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			return 410, fmt.Errorf("Unregistered")
		})

		status, _ := postLiveJSON(t, "/live/end", fmt.Sprintf(`{"device_key":%q}`, key))
		if status != 200 {
			t.Fatalf("want 200, got %d", status)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 0 {
			t.Fatalf("expected invalid token deleted, got %+v", tokens)
		}
	})

	t.Run("transient error returns 500 and keeps token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		mustRegisterLiveToken(t, "", liveTestActivityToken, "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) {
			return 500, fmt.Errorf("network timeout")
		})

		status, _ := postLiveJSON(t, "/live/end", fmt.Sprintf(`{"device_key":%q}`, key))
		if status != 500 {
			t.Fatalf("want 500, got %d", status)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 1 {
			t.Fatalf("expected token kept on transient error, got %+v", tokens)
		}
	})

	t.Run("end specific activity_token only deletes that token", func(t *testing.T) {
		resetLiveTokensForTest(t)
		tok1 := fmt.Sprintf("%064x", 501)
		tok2 := fmt.Sprintf("%064x", 502)
		mustRegisterLiveToken(t, "", tok1, "")
		mustRegisterLiveToken(t, "", tok2, "")
		stubSendLiveActivity(t, func(msg *apns.LiveActivityMessage) (int, error) { return 200, nil })

		status, _ := postLiveJSON(t, "/live/end", fmt.Sprintf(`{"device_key":%q,"activity_token":%q}`, key, tok1))
		if status != 200 {
			t.Fatalf("want 200, got %d", status)
		}
		tokens, _ := db.LiveTokensByKey(key)
		if len(tokens) != 1 || tokens[0].Token != tok2 {
			t.Fatalf("expected only tok2 to remain, got %+v", tokens)
		}
	})
}
