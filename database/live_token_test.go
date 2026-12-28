package database

import (
	"fmt"
	"testing"
)

func testLiveTokenStore(t *testing.T, store Database) {
	t.Helper()
	deviceKey := "live-test-device-" + fmt.Sprintf("%p", store)
	otherKey := deviceKey + "-extra"
	defer store.DeleteLiveTokensByKey(deviceKey, "")
	defer store.DeleteLiveTokensByKey(otherKey, "")

	// push_to_start replaces previous
	if err := store.SaveLiveToken(deviceKey, LiveTokenKindPushToStart, "push-token-1", ""); err != nil {
		t.Fatalf("SaveLiveToken push_to_start: %v", err)
	}
	if err := store.SaveLiveToken(deviceKey, LiveTokenKindPushToStart, "push-token-2", ""); err != nil {
		t.Fatalf("SaveLiveToken push_to_start replace: %v", err)
	}
	tokens, err := store.LiveTokensByKey(deviceKey)
	if err != nil {
		t.Fatalf("LiveTokensByKey: %v", err)
	}
	pushCount := 0
	for _, tok := range tokens {
		if tok.Kind == LiveTokenKindPushToStart {
			pushCount++
			if tok.Token != "push-token-2" {
				t.Fatalf("expected push-token-2, got %s", tok.Token)
			}
		}
	}
	if pushCount != 1 {
		t.Fatalf("expected 1 push_to_start token, got %d", pushCount)
	}

	// activity tokens accumulate, trim to 8, dedupe by token
	for i := 0; i < 10; i++ {
		if err := store.SaveLiveToken(deviceKey, LiveTokenKindActivity, fmt.Sprintf("act-token-%02d", i), fmt.Sprintf("id-%d", i)); err != nil {
			t.Fatalf("SaveLiveToken activity: %v", err)
		}
	}
	// Another device key with a shared prefix must be isolated
	if err := store.SaveLiveToken(otherKey, LiveTokenKindActivity, "other-token-1", ""); err != nil {
		t.Fatalf("SaveLiveToken otherKey: %v", err)
	}

	tokens, err = store.LiveTokensByKey(deviceKey)
	if err != nil {
		t.Fatalf("LiveTokensByKey: %v", err)
	}
	actTokens := make(map[string]LiveToken)
	for _, tok := range tokens {
		if tok.Kind == LiveTokenKindActivity {
			actTokens[tok.Token] = tok
		}
	}
	if len(actTokens) != 8 {
		t.Fatalf("expected 8 activity tokens, got %d: %+v", len(actTokens), actTokens)
	}
	if _, exists := actTokens["act-token-00"]; exists {
		t.Fatalf("oldest token act-token-00 should have been trimmed")
	}
	if _, exists := actTokens["act-token-09"]; !exists {
		t.Fatalf("newest token act-token-09 should exist")
	}

	// Dedupe by token and update activity_id without adding a new token
	if err := store.SaveLiveToken(deviceKey, LiveTokenKindActivity, "act-token-05", "id-updated"); err != nil {
		t.Fatalf("SaveLiveToken dedupe: %v", err)
	}
	tokens, _ = store.LiveTokensByKey(deviceKey)
	actCount := 0
	for _, tok := range tokens {
		if tok.Kind == LiveTokenKindActivity {
			actCount++
			if tok.Token == "act-token-05" && tok.ActivityID != "id-updated" {
				t.Fatalf("expected activity_id updated, got %+v", tok)
			}
		}
	}
	if actCount != 8 {
		t.Fatalf("expected still 8 activity tokens after dedupe, got %d", actCount)
	}

	// DeleteLiveToken deletes by token for device only
	if err := store.DeleteLiveToken(deviceKey, "act-token-06"); err != nil {
		t.Fatalf("DeleteLiveToken: %v", err)
	}
	tokens, _ = store.LiveTokensByKey(deviceKey)
	for _, tok := range tokens {
		if tok.Token == "act-token-06" {
			t.Fatalf("act-token-06 should be deleted")
		}
	}
	otherTokens, _ := store.LiveTokensByKey(otherKey)
	if len(otherTokens) != 1 {
		t.Fatalf("other device tokens must not be affected: %+v", otherTokens)
	}

	// DeleteLiveTokensByKey by kind
	if err := store.DeleteLiveTokensByKey(deviceKey, LiveTokenKindActivity); err != nil {
		t.Fatalf("DeleteLiveTokensByKey activity: %v", err)
	}
	tokens, _ = store.LiveTokensByKey(deviceKey)
	if len(tokens) != 1 || tokens[0].Kind != LiveTokenKindPushToStart {
		t.Fatalf("expected only push_to_start left, got %+v", tokens)
	}

	// DeleteLiveTokensByKey empty kind deletes all
	if err := store.DeleteLiveTokensByKey(deviceKey, ""); err != nil {
		t.Fatalf("DeleteLiveTokensByKey all: %v", err)
	}
	tokens, _ = store.LiveTokensByKey(deviceKey)
	if len(tokens) != 0 {
		t.Fatalf("expected 0 tokens after deleting all, got %+v", tokens)
	}
}

func TestLiveTokenMemBase(t *testing.T) {
	testLiveTokenStore(t, NewMemBase())
}

func TestLiveTokenBbolt(t *testing.T) {
	boltDB := NewBboltdb(t.TempDir())
	defer boltDB.Close()
	testLiveTokenStore(t, boltDB)
}
