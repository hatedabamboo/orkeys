package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeDI struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeDI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/api-tokens":
		_, _ = io.WriteString(w, `[{"token_id":"t1","name":"a","created_at":1700000000},{"token_id":"t2","name":"b","created_at":1700000000},`+
			`{"token_id":"t4","name":"c","created_at":1700000000,"disabled":true,"status_events":[{"action":"disable","at":1700000100,"by":"deepinfra","reason":"leaked"}]}]`)
	case r.Method == http.MethodGet && r.URL.Path == "/payment/key-limits":
		_, _ = io.WriteString(w, `[{"token_id":"t1","limit":50,"spend":12.5},{"token_id":"t2","limit":0,"spend":null},{"token_id":"t4","limit":null,"spend":1}]`)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/api-tokens":
		_, _ = io.WriteString(w, `{"token_id":"t3","name":"new","created_at":1700000000,"token":"sk-di-secret"}`)
	case r.Method == http.MethodPost && r.URL.Path == "/payment/key-limits":
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestDeepInfraList(t *testing.T) {
	srv := httptest.NewServer(&fakeDI{})
	defer srv.Close()
	p, _ := New("deepinfra", Config{BaseURL: srv.URL, Key: "k"})
	keys, err := p.List(context.Background())
	if err != nil || len(keys) != 3 {
		t.Fatal(keys, err)
	}
	if *keys[0].SpendMonthUSD != 12.5 || *keys[0].LimitUSD != 50 || keys[0].Disabled {
		t.Fatalf("t1: %+v", keys[0])
	}
	if !keys[1].Disabled || keys[1].SpendMonthUSD != nil {
		t.Fatalf("t2 with limit 0 must be disabled: %+v", keys[1])
	}
	if !keys[2].Disabled || keys[2].LimitUSD != nil {
		t.Fatalf("t4 disabled in the dashboard: %+v", keys[2])
	}
}

func TestDeepInfraCreate(t *testing.T) {
	f := &fakeDI{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	p, _ := New("deepinfra", Config{BaseURL: srv.URL, Key: "k"})
	limit := 25.0
	k, secret, err := p.Create(context.Background(), Spec{Name: "new", LimitUSD: &limit})
	if err != nil || secret != "sk-di-secret" || k.ID != "t3" {
		t.Fatal(k, secret, err)
	}
	var req map[string]any
	_ = json.Unmarshal([]byte(strings.SplitN(f.calls[0], " ", 3)[2]), &req)
	if req["scopes"].([]any)[0] != "inference" {
		t.Fatalf("default scope: %v", f.calls[0])
	}
	// DeepInfra refuses limit changes from API keys, so the budget is only a metric.
	if len(f.calls) != 1 || k.LimitUSD != nil {
		t.Fatalf("create made more calls than POST /v1/api-tokens: %v, key %+v", f.calls, k)
	}
	if _, ok := p.(Limiter); ok {
		t.Fatal("deepinfra must not be a Limiter")
	}
	if _, ok := p.(Disabler); ok {
		t.Fatal("deepinfra must not be a Disabler")
	}
}

func TestDeepInfraListWithoutTokenAccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/api-tokens" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `[{"token_id":"t1","name":"a","limit":10,"spend":2}]`)
	}))
	defer srv.Close()
	p, _ := New("deepinfra", Config{BaseURL: srv.URL, Key: "k"})
	keys, err := p.List(context.Background())
	if err != nil || len(keys) != 1 || keys[0].ID != "t1" || *keys[0].SpendMonthUSD != 2 || !keys[0].CreatedAt.IsZero() {
		t.Fatalf("fallback: %+v %v", keys, err)
	}
}

func TestDeepInfraDelete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"detail":{"error":"token not found"}}`)
	}))
	defer srv.Close()
	p, _ := New("deepinfra", Config{BaseURL: srv.URL, Key: "k"})
	if err := p.Delete(context.Background(), "gone"); err != nil {
		t.Fatalf("delete of a missing token: %v", err)
	}
}

func TestDeepInfraScopes(t *testing.T) {
	info, _ := Lookup("deepinfra")
	for _, bad := range [][]string{{"unrestricted"}, {"inference", "account_api_key"}} {
		if err := info.CheckScopes(bad); err == nil {
			t.Fatalf("scopes %v must be refused", bad)
		}
	}
	if err := info.CheckScopes([]string{"inference", "models:read"}); err != nil {
		t.Fatal(err)
	}
}
