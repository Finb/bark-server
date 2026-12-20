package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func doRequest(t *testing.T, method, url string, headers map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	req.Host = "localhost" // fasthttp rejects requests without a Host header
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

var preflightHeaders = map[string]string{
	"Origin":                         "https://example.com",
	"Access-Control-Request-Method":  "POST",
	"Access-Control-Request-Headers": "content-type",
}

// Browser preflight for the V2 JSON endpoint and the V1 compatibility routes
// must be answered by the middleware with 204 and the CORS headers.
func TestCORSPreflight(t *testing.T) {
	for _, url := range []string{"/push", "/" + key + "/body", "/register", "/ping"} {
		res := doRequest(t, fiber.MethodOptions, url, preflightHeaders)
		if res.StatusCode != fiber.StatusNoContent {
			t.Fatalf("OPTIONS %s: want %d, got %d", url, fiber.StatusNoContent, res.StatusCode)
		}
		if got := res.Header.Get(fiber.HeaderAccessControlAllowOrigin); got != "*" {
			t.Fatalf("OPTIONS %s: access-control-allow-origin = %q, want *", url, got)
		}
		if got := res.Header.Get(fiber.HeaderAccessControlAllowMethods); !strings.Contains(got, "POST") || !strings.Contains(got, "GET") {
			t.Fatalf("OPTIONS %s: access-control-allow-methods = %q, want GET and POST", url, got)
		}
		if got := res.Header.Get(fiber.HeaderAccessControlAllowHeaders); !strings.Contains(strings.ToLower(got), "content-type") {
			t.Fatalf("OPTIONS %s: access-control-allow-headers = %q, want content-type", url, got)
		}
	}
}

// Actual (non-preflight) simple requests from a browser carry Origin and must get the
// CORS header on the real response, with the route behaviour unchanged.
func TestCORSSimpleRequest(t *testing.T) {
	res := doRequest(t, fiber.MethodGet, "/register?devicetoken="+deviceToken, map[string]string{
		"Origin": "https://example.com",
	})
	if res.StatusCode != fiber.StatusOK {
		t.Fatalf("GET /register with Origin: want 200, got %d", res.StatusCode)
	}
	if got := res.Header.Get(fiber.HeaderAccessControlAllowOrigin); got != "*" {
		t.Fatalf("GET /register: access-control-allow-origin = %q, want *", got)
	}
}

// Requests without Origin (curl, server-side callers, the apps) are outside the
// scope of CORS: no CORS headers and the previous status code.
func TestCORSNotAppliedWithoutOrigin(t *testing.T) {
	res := doRequest(t, fiber.MethodGet, "/register?devicetoken="+deviceToken, nil)
	if res.StatusCode != fiber.StatusOK {
		t.Fatalf("GET /register without Origin: want 200, got %d", res.StatusCode)
	}
	if got := res.Header.Get(fiber.HeaderAccessControlAllowOrigin); got != "" {
		t.Fatalf("GET /register without Origin: access-control-allow-origin = %q, want empty", got)
	}

	// OPTIONS without the preflight headers is not a CORS request and keeps
	// hitting the router, which has no OPTIONS route (405), as before.
	res = doRequest(t, fiber.MethodOptions, "/push", nil)
	if res.StatusCode != fiber.StatusMethodNotAllowed {
		t.Fatalf("OPTIONS /push without Origin: want 405, got %d", res.StatusCode)
	}
}

// The middleware alone, on a bare Fiber app without any bark route, must
// terminate the preflight before routing (otherwise Fiber would return 405).
func TestCORSMiddlewareStandalone(t *testing.T) {
	bare := fiber.New()
	bare.Use(corsMiddleware())
	bare.Post("/push", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusCreated) })

	req, _ := http.NewRequest(fiber.MethodOptions, "/push", nil)
	req.Host = "localhost"
	for k, v := range preflightHeaders {
		req.Header.Set(k, v)
	}
	res, err := bare.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != fiber.StatusNoContent {
		t.Fatalf("standalone preflight: want 204, got %d", res.StatusCode)
	}

	post, _ := http.NewRequest(fiber.MethodPost, "/push", nil)
	post.Host = "localhost"
	res, err = bare.Test(post)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != fiber.StatusCreated {
		t.Fatalf("standalone POST: want 201, got %d", res.StatusCode)
	}
}
