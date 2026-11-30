package provider_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hatedabamboo/orkeys/internal/provider"
	"github.com/hatedabamboo/orkeys/internal/provider/providertest"
)

// Each adapter runs the contract test against a fake of its API that keeps keys in memory.

func TestContractOpenRouter(t *testing.T) {
	srv := httptest.NewServer(&memOpenRouter{})
	t.Cleanup(srv.Close)
	p, err := provider.New("openrouter", provider.Config{BaseURL: srv.URL, Key: "k", SelfID: "self"})
	if err != nil {
		t.Fatal(err)
	}
	providertest.Run(t, p)
}

func TestContractDeepInfra(t *testing.T) {
	srv := httptest.NewServer(&memDeepInfra{})
	t.Cleanup(srv.Close)
	p, err := provider.New("deepinfra", provider.Config{BaseURL: srv.URL, Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	providertest.Run(t, p)
}

func TestContractOpenAI(t *testing.T) {
	srv := httptest.NewServer(&memOpenAI{})
	t.Cleanup(srv.Close)
	p, err := provider.New("openai", provider.Config{BaseURL: srv.URL, Key: "k", Options: map[string]string{"project": "proj_1"}})
	if err != nil {
		t.Fatal(err)
	}
	providertest.Run(t, p)
}

func TestContractFal(t *testing.T) {
	srv := httptest.NewServer(&memFal{})
	t.Cleanup(srv.Close)
	p, err := provider.New("fal", provider.Config{BaseURL: srv.URL, Key: "self:secret"})
	if err != nil {
		t.Fatal(err)
	}
	providertest.Run(t, p)
}

func TestContractElevenLabs(t *testing.T) {
	srv := httptest.NewServer(&memElevenLabs{})
	t.Cleanup(srv.Close)
	// 0.25 USD per credit converts the test limits to whole credits without rounding.
	p, err := provider.New("elevenlabs", provider.Config{BaseURL: srv.URL, Key: "k", SelfID: "self",
		Options: map[string]string{"service_account": "sa_1", "usd_per_credit": "0.25"}})
	if err != nil {
		t.Fatal(err)
	}
	providertest.Run(t, p)
}

func TestContractGemini(t *testing.T) {
	srv := httptest.NewServer(&memGemini{})
	t.Cleanup(srv.Close)
	p, err := provider.New("gemini", provider.Config{BaseURL: srv.URL, Key: provider.GoogleServiceAccountJSON(t, srv.URL+"/token"),
		Options: map[string]string{"project": "p1"}})
	if err != nil {
		t.Fatal(err)
	}
	providertest.Run(t, p)
}

func writeJSON(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }

func decode(r *http.Request) map[string]any {
	var m map[string]any
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &m)
	return m
}

type memOpenRouter struct {
	mu   sync.Mutex
	n    int
	keys []map[string]any
}

func (f *memOpenRouter) find(hash string) int {
	for i, k := range f.keys {
		if k["hash"] == hash {
			return i
		}
	}
	return -1
}

func (f *memOpenRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	hash, one := strings.CutPrefix(r.URL.Path, "/keys/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/keys":
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		page := []map[string]any{}
		if off < len(f.keys) {
			page = f.keys[off:]
		}
		writeJSON(w, map[string]any{"data": page})
	case r.Method == http.MethodPost && r.URL.Path == "/keys":
		in := decode(r)
		f.n++
		k := map[string]any{"hash": fmt.Sprintf("h%d", f.n), "name": in["name"], "disabled": false, "limit": in["limit"],
			"limit_reset": in["limit_reset"], "expires_at": in["expires_at"], "created_at": time.Now().UTC().Format(time.RFC3339)}
		f.keys = append(f.keys, k)
		writeJSON(w, map[string]any{"data": k, "key": "sk-or-" + k["hash"].(string)})
	case one && r.Method == http.MethodPatch:
		i := f.find(hash)
		if i < 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		for field, v := range decode(r) {
			f.keys[i][field] = v
		}
		writeJSON(w, map[string]any{"data": f.keys[i]})
	case one && r.Method == http.MethodDelete:
		i := f.find(hash)
		if i < 0 {
			w.WriteHeader(http.StatusNotFound)
			writeJSON(w, map[string]any{"error": map[string]any{"code": 404, "message": "Key not found"}})
			return
		}
		f.keys = append(f.keys[:i], f.keys[i+1:]...)
		writeJSON(w, map[string]any{"deleted": true})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type memDeepInfra struct {
	mu     sync.Mutex
	n      int
	tokens []map[string]any
	limits map[string]any
}

func (f *memDeepInfra) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.limits == nil {
		f.limits = map[string]any{}
	}
	id, one := strings.CutPrefix(r.URL.Path, "/v1/api-tokens/id/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/api-tokens":
		out := []map[string]any{}
		out = append(out, f.tokens...)
		writeJSON(w, out)
	case r.Method == http.MethodGet && r.URL.Path == "/payment/key-limits":
		out := []map[string]any{}
		for _, t := range f.tokens {
			out = append(out, map[string]any{"token_id": t["token_id"], "name": t["name"], "limit": f.limits[t["token_id"].(string)], "spend": 0})
		}
		writeJSON(w, out)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/api-tokens":
		in := decode(r)
		f.n++
		t := map[string]any{"token_id": fmt.Sprintf("t%d", f.n), "name": in["name"], "created_at": time.Now().Unix()}
		f.tokens = append(f.tokens, t)
		writeJSON(w, map[string]any{"token_id": t["token_id"], "name": t["name"], "created_at": t["created_at"], "token": "sk-di-" + t["token_id"].(string)})
	case r.Method == http.MethodPost && r.URL.Path == "/payment/key-limits":
		in := decode(r)
		f.limits[in["token_id"].(string)] = in["limit"]
	case one && r.Method == http.MethodDelete:
		for i, t := range f.tokens {
			if t["token_id"] == id {
				f.tokens = append(f.tokens[:i], f.tokens[i+1:]...)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type memOpenAI struct {
	mu   sync.Mutex
	n    int
	keys []map[string]any
	sas  map[string]bool
}

func (f *memOpenAI) addKey(sa, name string) map[string]any {
	f.n++
	k := map[string]any{"id": fmt.Sprintf("key_%d", f.n), "name": name, "created_at": time.Now().Unix(),
		"owner": map[string]any{"type": "service_account", "service_account": map[string]any{"id": sa}}, "owner_project_access": "active"}
	f.keys = append(f.keys, k)
	return k
}

func (f *memOpenAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sas == nil {
		f.sas = map[string]bool{}
	}
	const base = "/organization/projects/proj_1"
	rest, inProject := strings.CutPrefix(r.URL.Path, base+"/")
	parts := strings.Split(rest, "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/organization/costs":
		writeJSON(w, map[string]any{"data": []any{}, "has_more": false})
	case inProject && r.Method == http.MethodGet && rest == "api_keys":
		writeJSON(w, map[string]any{"data": f.keys, "has_more": false})
	case inProject && r.Method == http.MethodPost && rest == "service_accounts":
		in := decode(r)
		f.n++
		sa := fmt.Sprintf("sa_%d", f.n)
		f.sas[sa] = true
		def := f.addKey(sa, "")
		writeJSON(w, map[string]any{"id": sa, "name": in["name"], "api_key": map[string]any{"id": def["id"], "value": "sk-default"}})
	case inProject && r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "service_accounts" && parts[2] == "api_keys":
		in := decode(r)
		k := f.addKey(parts[1], fmt.Sprint(in["name"]))
		writeJSON(w, map[string]any{"id": k["id"], "name": k["name"], "value": "sk-oa-" + k["id"].(string), "created_at": k["created_at"]})
	case inProject && r.Method == http.MethodDelete && len(parts) == 2 && parts[0] == "api_keys":
		for i, k := range f.keys {
			if k["id"] == parts[1] {
				f.keys = append(f.keys[:i], f.keys[i+1:]...)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	case inProject && r.Method == http.MethodDelete && len(parts) == 2 && parts[0] == "service_accounts":
		if !f.sas[parts[1]] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.sas, parts[1])
		kept := f.keys[:0]
		for _, k := range f.keys {
			if k["owner"].(map[string]any)["service_account"].(map[string]any)["id"] != parts[1] {
				kept = append(kept, k)
			}
		}
		f.keys = kept
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type memFal struct {
	mu   sync.Mutex
	n    int
	keys []map[string]any
}

func (f *memFal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rest, one := strings.CutPrefix(r.URL.Path, "/keys/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/keys":
		keys := []map[string]any{}
		keys = append(keys, f.keys...)
		writeJSON(w, map[string]any{"keys": keys, "has_more": false, "next_cursor": nil})
	case r.Method == http.MethodGet && r.URL.Path == "/models/usage":
		writeJSON(w, map[string]any{"time_series": []any{}, "has_more": false, "next_cursor": nil})
	case r.Method == http.MethodPost && r.URL.Path == "/keys":
		in := decode(r)
		f.n++
		id := fmt.Sprintf("k%d", f.n)
		f.keys = append(f.keys, map[string]any{"key_id": id, "alias": in["alias"], "created_at": time.Now().UTC().Format(time.RFC3339),
			"expires_at": in["expires_at"], "mode": "preset", "preset": in["preset"]})
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, map[string]any{"key_id": id, "key_secret": "s", "key": id + ":s"})
	case one && r.Method == http.MethodPost && strings.HasSuffix(rest, "/revoke"):
		id := strings.TrimSuffix(rest, "/revoke")
		for i, k := range f.keys {
			if k["key_id"] == id {
				f.keys = append(f.keys[:i], f.keys[i+1:]...)
				break
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type memElevenLabs struct {
	mu   sync.Mutex
	n    int
	keys []map[string]any
}

func (f *memElevenLabs) find(id string) int {
	for i, k := range f.keys {
		if k["key_id"] == id {
			return i
		}
	}
	return -1
}

func (f *memElevenLabs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const base = "/v1/service-accounts/sa_1/api-keys"
	rest, one := strings.CutPrefix(r.URL.Path, base+"/")
	id, disable := strings.CutSuffix(rest, "/disable")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == base:
		keys := []map[string]any{}
		keys = append(keys, f.keys...)
		writeJSON(w, map[string]any{"api-keys": keys})
	case r.Method == http.MethodPost && r.URL.Path == base:
		in := decode(r)
		f.n++
		k := map[string]any{"key_id": fmt.Sprintf("k%d", f.n), "name": in["name"], "hint": "abcd", "service_account_user_id": "sa_1",
			"hashed_xi_api_key": "h", "created_at_unix": time.Now().Unix(), "is_disabled": false, "permissions": in["permissions"],
			"character_limit": in["character_limit"], "character_count": 0, "expires_at_unix": in["expires_at_unix"]}
		f.keys = append(f.keys, k)
		writeJSON(w, map[string]any{"xi-api-key": "sk_" + k["key_id"].(string), "key_id": k["key_id"]})
	case one && disable && r.Method == http.MethodPost:
		i := f.find(id)
		if i < 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.keys[i]["is_disabled"] = true
		writeJSON(w, map[string]any{})
	case one && r.Method == http.MethodPatch:
		i := f.find(rest)
		if i < 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		for field, v := range decode(r) {
			switch {
			case field == "is_enabled":
				f.keys[i]["is_disabled"] = v != true
			case v == "clear":
				f.keys[i][field] = nil
			default:
				f.keys[i][field] = v
			}
		}
		writeJSON(w, map[string]any{})
	case one && r.Method == http.MethodDelete:
		i := f.find(rest)
		if i < 0 {
			w.WriteHeader(http.StatusNotFound)
			writeJSON(w, map[string]any{"detail": map[string]any{"code": "not_found", "status": "workspace_api_key_not_found"}})
			return
		}
		f.keys = append(f.keys[:i], f.keys[i+1:]...)
		writeJSON(w, map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestVoid(t *testing.T) {
	p, err := provider.New("void", provider.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if keys, err := p.List(ctx); err != nil || len(keys) != 0 {
		t.Fatalf("list: %v %v", keys, err)
	}
	if _, _, err := p.Create(ctx, provider.Spec{Name: "x"}); !errors.Is(err, provider.ErrManual) {
		t.Fatalf("create: %v", err)
	}
	if err := p.Delete(ctx, "x"); !errors.Is(err, provider.ErrManual) {
		t.Fatalf("delete: %v", err)
	}
	if _, err := provider.AsLimiter(p); err == nil {
		t.Fatal("void has no limiter")
	}
}

// memGemini is the API Keys API of project p1. A create finishes at the first poll, and its response has no key
// string, so the adapter reads it with getKeyString. Deleted keys stay for GET with a deleteTime, as at Google.
type memGemini struct {
	mu   sync.Mutex
	keys []map[string]any
	ops  map[string]map[string]any
}

func (f *memGemini) find(id string) map[string]any {
	for _, k := range f.keys {
		if strings.HasSuffix(k["name"].(string), "/"+id) {
			return k
		}
	}
	return nil
}

func (f *memGemini) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/token" {
		writeJSON(w, map[string]any{"access_token": "tok", "token_type": "Bearer", "expires_in": 3600})
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	const base = "/v2/projects/p1/locations/global/keys"
	id, one := strings.CutPrefix(r.URL.Path, base+"/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v3/projects/p1/timeSeries":
		writeJSON(w, map[string]any{})
	case r.Method == http.MethodGet && r.URL.Path == base:
		keys := []map[string]any{}
		for _, k := range f.keys {
			if k["deleteTime"] == nil {
				keys = append(keys, k)
			}
		}
		writeJSON(w, map[string]any{"keys": keys})
	case r.Method == http.MethodPost && r.URL.Path == base:
		in := decode(r)
		kid := r.URL.Query().Get("keyId")
		if kid == "" || f.find(kid) != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		k := map[string]any{"name": "projects/1/locations/global/keys/" + kid, "uid": "uid-" + kid, "displayName": in["displayName"],
			"createTime": time.Now().UTC().Format(time.RFC3339Nano), "restrictions": in["restrictions"]}
		f.keys = append(f.keys, k)
		if f.ops == nil {
			f.ops = map[string]map[string]any{}
		}
		f.ops["operations/c-"+kid] = map[string]any{"name": "operations/c-" + kid, "done": true, "response": k}
		writeJSON(w, map[string]any{"name": "operations/c-" + kid})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v2/operations/"):
		op, ok := f.ops[strings.TrimPrefix(r.URL.Path, "/v2/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, op)
	case one && r.Method == http.MethodGet && strings.HasSuffix(id, "/keyString"):
		if f.find(strings.TrimSuffix(id, "/keyString")) == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, map[string]any{"keyString": "AIza-" + id})
	case one && r.Method == http.MethodGet:
		k := f.find(id)
		if k == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, k)
	case one && r.Method == http.MethodDelete:
		k := f.find(id)
		if k == nil || k["deleteTime"] != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		k["deleteTime"] = time.Now().UTC().Format(time.RFC3339Nano)
		writeJSON(w, map[string]any{"name": "operations/d-" + id, "done": true, "response": map[string]any{}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
