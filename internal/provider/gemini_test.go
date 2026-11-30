package provider

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// GoogleServiceAccountJSON returns a service account key file whose token endpoint is tokenURL. The contract test
// in package provider_test uses it too.
func GoogleServiceAccountJSON(t *testing.T, tokenURL string) string {
	t.Helper()
	pk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(pk)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{
		"type":         "service_account",
		"private_key":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"client_email": "orkeys@p1.iam.gserviceaccount.com",
		"token_uri":    tokenURL,
	})
	return string(b)
}

const geminiKeys = "/v2/projects/p1/locations/global/keys"

type fakeGemini struct {
	mu     sync.Mutex
	calls  []string
	bodies []string
	// get answers GET of one key by ID. A missing ID is a 404.
	get map[string]string
	// createStatus, when set, answers the create request.
	createStatus int
	// createOp answers the create request with this operation.
	createOp string
	// monitoring answers the time series requests. Empty: no series.
	monitoring       string
	monitoringStatus int
}

func (f *fakeGemini) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/token" {
		_, _ = io.WriteString(w, `{"access_token":"tok","token_type":"Bearer","expires_in":3600}`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.bodies = append(f.bodies, string(body))
	id, one := strings.CutPrefix(r.URL.Path, geminiKeys+"/")
	switch {
	case r.URL.Path == "/v3/projects/p1/timeSeries":
		if f.monitoringStatus != 0 {
			w.WriteHeader(f.monitoringStatus)
			return
		}
		if f.monitoring == "" || r.URL.Query().Get("aggregation.alignmentPeriod") != "300s" {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		_, _ = io.WriteString(w, f.monitoring)
	case r.Method == http.MethodGet && r.URL.Path == geminiKeys:
		_, _ = io.WriteString(w, `{"keys":[
			{"name":"projects/1/locations/global/keys/k1","uid":"uid-1","displayName":"one","createTime":"2026-11-01T10:00:00Z",
			 "restrictions":{"apiTargets":[{"service":"generativelanguage.googleapis.com"}]}},
			{"name":"projects/1/locations/global/keys/k2","uid":"uid-2","displayName":"two","createTime":"2026-11-02T10:00:00Z",
			 "restrictions":{"apiTargets":[{"service":"generativelanguage.googleapis.com"}]}},
			{"name":"projects/1/locations/global/keys/maps","uid":"uid-m","displayName":"maps",
			 "restrictions":{"apiTargets":[{"service":"maps-backend.googleapis.com"}]}},
			{"name":"projects/1/locations/global/keys/open","uid":"uid-o","displayName":"unrestricted"}]}`)
	case r.Method == http.MethodPost && r.URL.Path == geminiKeys:
		if f.createStatus != 0 {
			w.WriteHeader(f.createStatus)
			return
		}
		_, _ = io.WriteString(w, f.createOp)
	case one && r.Method == http.MethodGet && strings.HasSuffix(id, "/keyString"):
		_, _ = io.WriteString(w, `{"keyString":"AIza-read"}`)
	case one && r.Method == http.MethodGet:
		k, ok := f.get[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, k)
	case one && r.Method == http.MethodDelete:
		_, _ = io.WriteString(w, `{"name":"operations/del","done":true,"response":{}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newTestGemini(t *testing.T, f *fakeGemini, opts map[string]string) *geminiAI {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	if opts == nil {
		opts = map[string]string{OptProject: "p1"}
	}
	p, err := New("gemini", Config{BaseURL: srv.URL, Key: GoogleServiceAccountJSON(t, srv.URL+"/token"), Options: opts})
	if err != nil {
		t.Fatal(err)
	}
	return p.(*geminiAI)
}

func TestGeminiListFiltersAndLastUse(t *testing.T) {
	f := &fakeGemini{monitoring: `{"timeSeries":[
		{"resource":{"labels":{"credential_id":"apikey:uid-1"}},"points":[{"interval":{"endTime":"2026-11-30T10:05:00Z"},"value":{"int64Value":"4"}}]},
		{"resource":{"labels":{"credential_id":"apikey:k2"}},"points":[{"interval":{"endTime":"2026-11-29T08:00:00Z"},"value":{"int64Value":"1"}}]},
		{"resource":{"labels":{"credential_id":"apikey:UNKNOWN"}},"points":[{"interval":{"endTime":"2026-11-30T11:00:00Z"},"value":{"int64Value":"7"}}]},
		{"resource":{"labels":{"credential_id":"apikey:uid-m"}},"points":[{"interval":{"endTime":"2026-11-30T10:00:00Z"},"value":{"int64Value":"1"}}]}]}`}
	g := newTestGemini(t, f, nil)
	keys, err := g.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0].ID != "k1" || keys[1].ID != "k2" {
		t.Fatalf("keys = %+v; keys of other APIs and unrestricted keys must not be listed", keys)
	}
	if keys[0].Name != "one" || !keys[0].CreatedAt.Equal(time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("key = %+v", keys[0])
	}
	if keys[0].LastUsedAt == nil || !keys[0].LastUsedAt.Equal(time.Date(2026, 11, 30, 10, 5, 0, 0, time.UTC)) {
		t.Fatalf("k1 last use (by UID) = %v", keys[0].LastUsedAt)
	}
	// Cloud Monitoring names a key apikey:<uid>, never apikey:<key id>.
	if keys[1].LastUsedAt != nil {
		t.Fatalf("k2 last use = %v; the key ID must not match", keys[1].LastUsedAt)
	}
	if keys[0].UsageUSD != nil || keys[0].SpendMonthUSD != nil || keys[0].LimitUSD != nil {
		t.Fatalf("gemini has no spend and no limit: %+v", keys[0])
	}
}

func TestGeminiListNeedsMonitoring(t *testing.T) {
	g := newTestGemini(t, &fakeGemini{monitoringStatus: http.StatusForbidden}, nil)
	if _, err := g.List(context.Background()); err == nil || !strings.Contains(err.Error(), "roles/monitoring.viewer") {
		t.Fatalf("err = %v", err)
	}
}

func TestGeminiCreate(t *testing.T) {
	f := &fakeGemini{createOp: `{"name":"operations/c","done":true,"response":{"name":"projects/1/locations/global/keys/ID","displayName":"prod-a.20261130","keyString":"AIza-new","createTime":"2026-11-30T10:00:00Z"}}`}
	g := newTestGemini(t, f, map[string]string{OptProject: "p1", OptServiceAccount: "gemini@p1.iam.gserviceaccount.com"})
	// The fake returns a fixed key name, so the adapter must refuse it: the key ID is random.
	_, _, err := g.Create(context.Background(), Spec{Name: "prod-a.20261130"})
	if err == nil || !strings.Contains(err.Error(), "want key id orkeys-") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(f.bodies[0], `"serviceAccountEmail":"gemini@p1.iam.gserviceaccount.com"`) ||
		!strings.Contains(f.bodies[0], `"apiTargets":[{"service":"generativelanguage.googleapis.com"}]`) ||
		!strings.Contains(f.bodies[0], `"displayName":"prod-a.20261130"`) {
		t.Fatalf("create body = %s", f.bodies[0])
	}
	if last := f.calls[len(f.calls)-1]; !strings.HasPrefix(last, "DELETE "+geminiKeys+"/orkeys-") {
		t.Fatalf("a failed create must delete the key; calls = %v", f.calls)
	}
}

func TestGeminiCreateNoUndoOn4xx(t *testing.T) {
	f := &fakeGemini{createStatus: http.StatusForbidden}
	g := newTestGemini(t, f, nil)
	if _, _, err := g.Create(context.Background(), Spec{Name: "n"}); err == nil {
		t.Fatal("want an error")
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "DELETE") {
			t.Fatalf("a refused create made no key; calls = %v", f.calls)
		}
	}
}

func TestGeminiCreateNameTooLong(t *testing.T) {
	f := &fakeGemini{}
	g := newTestGemini(t, f, nil)
	_, _, err := g.Create(context.Background(), Spec{Name: strings.Repeat("a", 64)})
	if err == nil || !strings.Contains(err.Error(), "at most 63") || len(f.calls) != 0 {
		t.Fatalf("err = %v, calls = %v", err, f.calls)
	}
}

func TestGeminiCreateRefusesExpiryAndScopes(t *testing.T) {
	f := &fakeGemini{}
	g := newTestGemini(t, f, nil)
	exp := time.Now().Add(time.Hour)
	if _, _, err := g.Create(context.Background(), Spec{Name: "n", ExpiresAt: &exp}); err == nil || !strings.Contains(err.Error(), "no expiry") {
		t.Fatalf("expiry: %v", err)
	}
	if _, _, err := g.Create(context.Background(), Spec{Name: "n", Scopes: []string{"x"}}); err == nil || !strings.Contains(err.Error(), "no scopes") {
		t.Fatalf("scopes: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestGeminiDelete(t *testing.T) {
	f := &fakeGemini{get: map[string]string{
		"k1":   `{"name":"projects/1/locations/global/keys/k1","restrictions":{"apiTargets":[{"service":"generativelanguage.googleapis.com"}]}}`,
		"gone": `{"name":"projects/1/locations/global/keys/gone","deleteTime":"2026-11-29T00:00:00Z","restrictions":{"apiTargets":[{"service":"generativelanguage.googleapis.com"}]}}`,
		"maps": `{"name":"projects/1/locations/global/keys/maps","restrictions":{"apiTargets":[{"service":"maps-backend.googleapis.com"}]}}`,
	}}
	g := newTestGemini(t, f, nil)
	ctx := context.Background()
	if err := g.Delete(ctx, "k1"); err != nil {
		t.Fatal(err)
	}
	if err := g.Delete(ctx, "gone"); err != nil {
		t.Fatalf("deleted key: %v", err)
	}
	if err := g.Delete(ctx, "missing"); err != nil {
		t.Fatalf("missing key: %v", err)
	}
	if err := g.Delete(ctx, "maps"); err == nil || !strings.Contains(err.Error(), "not restricted to generativelanguage.googleapis.com") {
		t.Fatalf("key of another API: %v", err)
	}
	var deletes []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "DELETE") {
			deletes = append(deletes, c)
		}
	}
	if len(deletes) != 1 || deletes[0] != "DELETE "+geminiKeys+"/k1" {
		t.Fatalf("deletes = %v", deletes)
	}
}

func TestGeminiNeedsProject(t *testing.T) {
	g := newTestGemini(t, &fakeGemini{}, map[string]string{})
	ctx := context.Background()
	if _, err := g.List(ctx); err == nil || !strings.Contains(err.Error(), "option project") {
		t.Fatalf("list: %v", err)
	}
	if _, _, err := g.Create(ctx, Spec{Name: "n"}); err == nil {
		t.Fatal("create without project must fail")
	}
	if err := g.Delete(ctx, "k"); err == nil {
		t.Fatal("delete without project must fail")
	}
}

func TestDatedName(t *testing.T) {
	got := DatedName("prod-a", time.Date(2026, 11, 30, 23, 0, 0, 0, time.FixedZone("x", -3600)))
	if got != "prod-a.20261201" || len(got)-len("prod-a") != DatedNameSuffixLen {
		t.Fatalf("DatedName = %q", got)
	}
}
