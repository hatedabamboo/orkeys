package gemini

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

// serviceAccountJSON returns a service account key file whose token endpoint is tokenURL.
func serviceAccountJSON(t *testing.T, tokenURL string) string {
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
		"type":           "service_account",
		"project_id":     "p1",
		"private_key_id": "kid",
		"private_key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"client_email":   "orkeys@p1.iam.gserviceaccount.com",
		"client_id":      "1",
		"token_uri":      tokenURL,
	})
	return string(b)
}

type fakeAPI struct {
	mu      sync.Mutex
	calls   []string
	queries []string
	tokens  int
	handle  func(w http.ResponseWriter, r *http.Request, body string) bool
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/token" {
		f.tokens++
		_, _ = io.WriteString(w, `{"access_token":"tok","token_type":"Bearer","expires_in":3600}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.queries = append(f.queries, r.URL.RawQuery)
	if f.handle != nil && f.handle(w, r, string(body)) {
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func newTest(t *testing.T, f *fakeAPI) *Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return New(srv.URL, "p1", serviceAccountJSON(t, srv.URL+"/token"), 5*time.Second)
}

func fastOps(t *testing.T) {
	t.Helper()
	first, maxDelay, timeout := opPollFirst, opPollMax, opTimeout
	opPollFirst, opPollMax = time.Millisecond, time.Millisecond
	t.Cleanup(func() { opPollFirst, opPollMax, opTimeout = first, maxDelay, timeout })
}

func TestListKeysPagesAndToken(t *testing.T) {
	f := &fakeAPI{handle: func(w http.ResponseWriter, r *http.Request, _ string) bool {
		if r.URL.Path != "/v2/projects/p1/locations/global/keys" {
			return false
		}
		if r.URL.Query().Get("pageToken") == "" {
			_, _ = io.WriteString(w, `{"keys":[{"name":"projects/1/locations/global/keys/a","displayName":"A"}],"nextPageToken":"n2"}`)
		} else {
			_, _ = io.WriteString(w, `{"keys":[{"name":"projects/1/locations/global/keys/b","displayName":"B"}]}`)
		}
		return true
	}}
	c := newTest(t, f)
	keys, err := c.ListKeys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0].ID() != "a" || keys[1].ID() != "b" {
		t.Fatalf("keys = %+v", keys)
	}
	if f.tokens != 1 {
		t.Fatalf("token requests = %d, want 1: the token is reused", f.tokens)
	}
}

func TestCreateKeyPollsOperation(t *testing.T) {
	fastOps(t)
	polls := 0
	var created string
	f := &fakeAPI{handle: func(w http.ResponseWriter, r *http.Request, body string) bool {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/projects/p1/locations/global/keys":
			created = body
			_, _ = io.WriteString(w, `{"name":"operations/akmf.1","done":false}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/operations/akmf.1":
			polls++
			if polls < 2 {
				_, _ = io.WriteString(w, `{"name":"operations/akmf.1"}`)
				return true
			}
			_, _ = io.WriteString(w, `{"name":"operations/akmf.1","done":true,"response":{"@type":"type.googleapis.com/google.api.apikeys.v2.Key",
				"name":"projects/1/locations/global/keys/orkeys-x","uid":"u-1","displayName":"n","keyString":"AIza-test","createTime":"2026-11-30T10:00:00.123Z"}}`)
		default:
			return false
		}
		return true
	}}
	c := newTest(t, f)
	k, err := c.CreateKey(context.Background(), "orkeys-x", Key{DisplayName: "n", Restrictions: &Restrictions{APITargets: []APITarget{{Service: Service}}}})
	if err != nil {
		t.Fatal(err)
	}
	if k.KeyString != "AIza-test" || k.UID != "u-1" || !k.Created().Equal(time.Date(2026, 11, 30, 10, 0, 0, 123e6, time.UTC)) {
		t.Fatalf("key = %+v", k)
	}
	if f.queries[0] != "keyId=orkeys-x" {
		t.Fatalf("create query = %q", f.queries[0])
	}
	if !strings.Contains(created, `"apiTargets":[{"service":"generativelanguage.googleapis.com"}]`) || strings.Contains(created, "serviceAccountEmail") {
		t.Fatalf("create body = %s", created)
	}
	if polls != 2 {
		t.Fatalf("polls = %d, want 2", polls)
	}
}

func TestCreateKeyOperationError(t *testing.T) {
	fastOps(t)
	f := &fakeAPI{handle: func(w http.ResponseWriter, r *http.Request, _ string) bool {
		if r.Method != http.MethodPost {
			return false
		}
		_, _ = io.WriteString(w, `{"name":"operations/akmf.2","done":true,"error":{"code":9,"message":"constraint violated"}}`)
		return true
	}}
	_, err := newTest(t, f).CreateKey(context.Background(), "orkeys-x", Key{})
	if err == nil || !strings.Contains(err.Error(), "code 9: constraint violated") {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateKeyWrongName(t *testing.T) {
	f := &fakeAPI{handle: func(w http.ResponseWriter, r *http.Request, _ string) bool {
		_, _ = io.WriteString(w, `{"name":"operations/x","done":true,"response":{"name":"projects/1/locations/global/keys/other"}}`)
		return true
	}}
	if _, err := newTest(t, f).CreateKey(context.Background(), "orkeys-x", Key{}); err == nil || !strings.Contains(err.Error(), "want key id orkeys-x") {
		t.Fatalf("err = %v", err)
	}
}

func TestOperationTimeout(t *testing.T) {
	fastOps(t)
	opTimeout = 50 * time.Millisecond
	f := &fakeAPI{handle: func(w http.ResponseWriter, r *http.Request, _ string) bool {
		_, _ = io.WriteString(w, `{"name":"operations/slow","done":false}`)
		return true
	}}
	err := newTest(t, f).DeleteKey(context.Background(), "k")
	if err == nil || !strings.Contains(err.Error(), "operation operations/slow: not done") {
		t.Fatalf("err = %v", err)
	}
}

func TestLastUse(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	f := &fakeAPI{handle: func(w http.ResponseWriter, r *http.Request, _ string) bool {
		if r.URL.Path != "/v3/projects/p1/timeSeries" {
			return false
		}
		q := r.URL.Query()
		if q.Get("aggregation.alignmentPeriod") == "86400s" {
			_, _ = io.WriteString(w, `{"timeSeries":[
				{"resource":{"type":"consumed_api","labels":{"credential_id":"apikey:old"}},"points":[
					{"interval":{"startTime":"2026-11-10T12:00:00Z","endTime":"2026-11-11T12:00:00Z"},"value":{"int64Value":"3"}}]},
				{"resource":{"type":"consumed_api","labels":{"credential_id":"apikey:new"}},"points":[
					{"interval":{"startTime":"2026-11-29T12:00:00Z","endTime":"2026-11-30T12:00:00Z"},"value":{"int64Value":"9"}}]}]}`)
			return true
		}
		if q.Get("pageToken") == "" {
			_, _ = io.WriteString(w, `{"timeSeries":[
				{"resource":{"type":"consumed_api","labels":{"credential_id":"apikey:new"}},"points":[
					{"interval":{"startTime":"2026-11-30T11:50:00Z","endTime":"2026-11-30T11:55:00Z"},"value":{"int64Value":"0"}},
					{"interval":{"startTime":"2026-11-30T11:40:00Z","endTime":"2026-11-30T11:45:00Z"},"value":{"int64Value":"2"}}]}],
				"nextPageToken":"p2"}`)
			return true
		}
		_, _ = io.WriteString(w, `{"timeSeries":[{"resource":{"labels":{"credential_id":"apikey:dbl"}},"points":[
			{"interval":{"endTime":"2026-11-30T09:05:00Z"},"value":{"doubleValue":1.5}}]}]}`)
		return true
	}}
	c := newTest(t, f)
	got, err := c.LastUse(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Time{
		"apikey:old": time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC),
		// The fine bucket replaces the day bucket. The bucket with 0 requests is not a use.
		"apikey:new": time.Date(2026, 11, 30, 11, 45, 0, 0, time.UTC),
		"apikey:dbl": time.Date(2026, 11, 30, 9, 5, 0, 0, time.UTC),
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for id, w := range want {
		if !got[id].Equal(w) {
			t.Errorf("%s = %v, want %v", id, got[id], w)
		}
	}
	for _, raw := range f.queries {
		if raw == "" {
			continue
		}
		for _, part := range []string{
			"resource.labels.credential_id", "ALIGN_SUM", "REDUCE_SUM",
			"serviceruntime.googleapis.com%2Fapi%2Frequest_count", "generativelanguage.googleapis.com", "interval.endTime=2026-11-30T12%3A00%3A00Z",
		} {
			if !strings.Contains(raw, part) {
				t.Errorf("query %s: missing %s", raw, part)
			}
		}
	}
}

func TestCredentialsMustBeServiceAccount(t *testing.T) {
	f := &fakeAPI{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := New(srv.URL, "p1", `{"type":"external_account","token_url":"`+srv.URL+`/token"}`, time.Second)
	_, err := c.ListKeys(context.Background())
	if err == nil || !strings.Contains(err.Error(), "want a service account key file") {
		t.Fatalf("err = %v", err)
	}
	if f.tokens != 0 {
		t.Fatal("an external_account file must not reach its token URL")
	}
}

func TestGemini(t *testing.T) {
	for _, tc := range []struct {
		k    Key
		want bool
	}{
		{Key{}, false},
		{Key{Restrictions: &Restrictions{}}, false},
		{Key{Restrictions: &Restrictions{APITargets: []APITarget{{Service: "maps-backend.googleapis.com"}}}}, false},
		{Key{Restrictions: &Restrictions{APITargets: []APITarget{{Service: "translate.googleapis.com"}, {Service: "GenerativeLanguage.googleapis.com"}}}}, true},
	} {
		if got := tc.k.Gemini(); got != tc.want {
			t.Errorf("%+v: Gemini() = %t, want %t", tc.k.Restrictions, got, tc.want)
		}
	}
}

func TestNewKeyID(t *testing.T) {
	a, err := NewKeyID()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewKeyID()
	if a == b || !strings.HasPrefix(a, "orkeys-") || len(a) != 23 {
		t.Fatalf("ids %q %q", a, b)
	}
}
