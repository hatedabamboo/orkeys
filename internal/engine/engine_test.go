package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hatedabamboo/orkeys/internal/manifest"
	"github.com/hatedabamboo/orkeys/internal/provider"
	"github.com/hatedabamboo/orkeys/internal/state"
)

type env struct {
	e      *Engine
	or     *fakeProvider
	di     *fakeProvider
	store  *fakeStore
	kube   *fakeKube
	events *EventLog
	dlv    *fakeDeliverer
	clk    *clock
	root   string
}

func setup(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	src := "../manifest/testdata/repo"
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(root, rel), 0o755)
		}
		b, _ := os.ReadFile(p)
		return os.WriteFile(filepath.Join(root, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	v := &env{
		or:     &fakeProvider{name: "openrouter", caps: provider.Caps{NativeExpiry: true, PerKeyLimit: true, LimitReset: true, LastUsed: true, Disable: true}},
		di:     &fakeProvider{name: "deepinfra", caps: diCaps()},
		store:  newStore(),
		kube:   &fakeKube{},
		events: &EventLog{},
		dlv:    &fakeDeliverer{},
		clk:    &clock{t: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)},
		root:   root,
	}
	v.e = &Engine{
		Providers: provider.Set{"openrouter": v.or, "deepinfra": v.di},
		State:     v.store, Secrets: v.store, Events: v.events, Deliverer: v.dlv,
		Notifiers: map[string]Notifier{
			manifest.ConsumerESO:    KubeNotifier{Kube: v.kube},
			manifest.ConsumerDirect: KubeNotifier{Kube: v.kube},
		},
		Org: &fakeOrg{members: map[string]bool{"jdoe": true, "asmith": true}},
		Now: v.clk.now, Log: &strings.Builder{}, RetryDelay: time.Microsecond,
	}
	v.reload(t)
	return v
}

func (v *env) reload(t *testing.T) {
	t.Helper()
	inv, err := manifest.Load(v.root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) > 0 {
		t.Fatalf("invalid inventory: %v", ps)
	}
	v.e.Inv = inv
}

func (v *env) plan(t *testing.T) *Plan {
	t.Helper()
	p, err := v.e.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (v *env) apply(t *testing.T) {
	t.Helper()
	if err := v.e.Apply(context.Background(), v.plan(t), ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
}

func (v *env) rotate(t *testing.T, opt RotateOptions) error {
	t.Helper()
	return v.e.Rotate(context.Background(), opt)
}

func (v *env) edit(t *testing.T, file, old, new string) {
	t.Helper()
	p := filepath.Join(v.root, file)
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), old) {
		t.Fatalf("%s: %q not found", file, old)
	}
	_ = os.WriteFile(p, []byte(strings.Replace(string(b), old, new, 1)), 0o644)
	v.reload(t)
}

func types(p *Plan) string {
	var s []string
	for _, a := range p.Actions {
		s = append(s, string(a.Type)+":"+a.Name)
	}
	return strings.Join(s, " ")
}

const prodKey = "prod-chat-core-dialog"
const stagingKey = "staging-chat-core-evals"

func TestCreateAndConverge(t *testing.T) {
	v := setup(t)
	if got := types(v.plan(t)); got != "create:"+prodKey+" create:"+stagingKey {
		t.Fatalf("plan: %s", got)
	}
	v.apply(t)

	if v.store.secrets["kv/llm/prod/chat-core/dialog#api_key"] == "" {
		t.Fatal("production secret not in Vault")
	}
	if v.store.secrets["kv/llm/staging/chat-core/evals#api_key"] == "" || len(v.di.keys) != 1 {
		t.Fatal("deepinfra key not created")
	}
	st := v.store.states[prodKey]
	if st.LimitUSD != 200 || st.AlertChannel != "#chat-core-alerts" || !st.ExpiresAt.Equal(v.clk.t.Add(days(90))) {
		t.Fatalf("state: %+v", st)
	}
	if lim := v.or.keys[0].LimitUSD; lim == nil || *lim != 200 {
		t.Fatal("hard limit not set at provider")
	}
	if p := v.plan(t); !p.Empty() {
		t.Fatalf("second plan not empty: %s", types(p))
	}
}

func TestBudgetChangeAndDelete(t *testing.T) {
	v := setup(t)
	v.apply(t)
	v.edit(t, "teams/chat-core/"+prodKey+".yaml", "limit: 200", "limit: 300")
	if got := types(v.plan(t)); got != "update-limit:"+prodKey+" update-state:"+prodKey {
		t.Fatalf("plan: %s", got)
	}
	v.apply(t)
	if lim := v.or.keys[0].LimitUSD; *lim != 300 {
		t.Fatalf("limit %v", *lim)
	}
	if v.store.states[prodKey].LimitUSD != 300 {
		t.Fatal("limit not saved")
	}

	_ = os.Remove(filepath.Join(v.root, "teams/chat-core/"+prodKey+".yaml"))
	v.reload(t)
	if got := types(v.plan(t)); got != "delete:"+prodKey {
		t.Fatalf("plan: %s", got)
	}
	v.apply(t)
	if len(v.or.keys) != 0 || v.store.secrets["kv/llm/prod/chat-core/dialog#api_key"] != "" {
		t.Fatalf("not removed: keys %v secrets %v", v.or.keys, v.store.secrets)
	}
}

func TestRecreateMissingKey(t *testing.T) {
	v := setup(t)
	v.apply(t)
	v.or.keys = nil
	if got := types(v.plan(t)); got != "recreate:"+prodKey {
		t.Fatalf("plan: %s", got)
	}
}

func TestUnmanagedAndImportCandidates(t *testing.T) {
	v := setup(t)
	v.apply(t)
	v.or.keys = append(v.or.keys, provider.Key{ID: "zzz", Name: "rogue"}, provider.Key{ID: "self"})
	p := v.plan(t)
	if len(p.Unmanaged) != 1 || p.Unmanaged[0].ID != "zzz" {
		t.Fatalf("unmanaged %v", p.Unmanaged)
	}
	c, err := v.e.Import(context.Background())
	if err != nil || len(c) != 1 || c[0].Key.ID != "zzz" || c[0].Provider != "openrouter" {
		t.Fatalf("import %+v %v", c, err)
	}
}

func TestImportSuggestsManifestFields(t *testing.T) {
	v := setup(t)
	v.apply(t)
	if err := os.MkdirAll(filepath.Join(v.root, "teams/chat"), 0o755); err != nil {
		t.Fatal(err)
	}
	team, _ := os.ReadFile(filepath.Join(v.root, "teams/chat-core/team.yaml"))
	team = []byte(strings.Replace(string(team), "team: chat-core", "team: chat", 1))
	if err := os.WriteFile(filepath.Join(v.root, "teams/chat/team.yaml"), team, 0o644); err != nil {
		t.Fatal(err)
	}
	v.reload(t)
	v.or.keys = append(v.or.keys,
		provider.Key{ID: "k1", Name: "staging-chat-core-search.20261101"}, // the longest prefix: team chat-core
		provider.Key{ID: "k2", Name: "rogue"},                             // no env and team prefix
		provider.Key{ID: "k3", Name: prodKey + ".20261101"},               // the name of a manifest
		provider.Key{ID: "k4", Name: "dev-chat-x"},                        // team chat
		provider.Key{ID: "k5", Name: "dev-chat-core-y.20261101"},          // two keys with one name
		provider.Key{ID: "k6", Name: "dev-chat-core-y.20261201"},
	)
	c, err := v.e.Import(context.Background())
	if err != nil || len(c) != 6 {
		t.Fatalf("import %+v %v", c, err)
	}
	got := map[string]string{}
	for _, x := range c {
		got[x.Key.ID] = strings.Join([]string{x.Name, x.Team, x.Env, x.Kind}, "|")
	}
	want := map[string]string{
		"k1": "staging-chat-core-search|chat-core|staging|production",
		"k2": "|||production",
		"k3": "|||production",
		"k4": "dev-chat-x|chat|dev|production",
		"k5": "|||production",
		"k6": "|||production",
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: got %q, want %q", id, got[id], w)
		}
	}
	for in, want := range map[string]string{"a.20261101": "a", "a.2026": "a.2026", "a.2026110x": "a.2026110x", ".20261101": ".20261101"} {
		if got := undated(in); got != want {
			t.Errorf("undated(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRotation(t *testing.T) {
	v := setup(t)
	v.apply(t)
	oldID := v.store.states[prodKey].KeyID

	v.clk.add(days(80))
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	if st := v.store.states[prodKey]; st.KeyID != oldID {
		t.Fatal("rotated too early")
	}

	v.clk.add(days(4))
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	st := v.store.states[prodKey]
	if st.KeyID == oldID || st.Rotation != state.RotationIdle || len(st.PendingRevokes) != 1 {
		t.Fatalf("after start: %+v", st)
	}
	if want := "sync prod-eu/chat/dialog-llm restart prod-eu/chat/deployment/dialog"; strings.Join(v.kube.calls, " ") != want {
		t.Fatalf("kube calls: %v", v.kube.calls)
	}
	if v.store.secrets["kv/llm/prod/chat-core/dialog#api_key"] != "secret-2" {
		t.Fatal("new secret not written")
	}
	if v.or.find(oldID) == nil {
		t.Fatal("old key revoked before grace")
	}

	v.clk.add(time.Hour)
	_ = v.rotate(t, RotateOptions{})
	v.clk.add(24 * time.Hour)
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	if v.or.find(oldID) != nil || len(v.store.states[prodKey].PendingRevokes) != 0 {
		t.Fatal("old key not revoked after grace")
	}
}

func TestRotationSyncFailureAndRetry(t *testing.T) {
	v := setup(t)
	v.apply(t)
	oldID := v.store.states[prodKey].KeyID
	v.kube.fail = context.DeadlineExceeded
	v.clk.add(days(85))
	_ = v.rotate(t, RotateOptions{})
	st := v.store.states[prodKey]
	if st.Rotation != state.RotationFailed || !hasAlert(v.events, EventRotationFailed, prodKey, "#chat-core-alerts") {
		t.Fatalf("want failed + alert: %+v %v", st, v.events.Events)
	}

	v.clk.add(days(2))
	_ = v.rotate(t, RotateOptions{})
	if v.or.find(oldID) == nil || len(v.or.keys) != 2 {
		t.Fatal("failed rotation must not revoke or start again")
	}

	v.kube.fail = nil
	if err := v.rotate(t, RotateOptions{Retry: []string{prodKey}}); err != nil {
		t.Fatal(err)
	}
	v.clk.add(time.Hour)
	_ = v.rotate(t, RotateOptions{})
	v.clk.add(24 * time.Hour)
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	if v.or.find(oldID) != nil {
		t.Fatal("old key not revoked after retry")
	}
}

func TestOldKeyStillUsed(t *testing.T) {
	v := setup(t)
	v.apply(t)
	oldID := v.store.states[prodKey].KeyID
	v.clk.add(days(84))
	_ = v.rotate(t, RotateOptions{})
	v.clk.add(time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if b := v.store.states[prodKey].PendingRevokes[0].Baseline; b == nil || *b != 0 {
		t.Fatalf("baseline not recorded: %+v", v.store.states[prodKey].PendingRevokes)
	}
	used := 1.5
	v.or.find(oldID).UsageUSD = &used
	v.clk.add(24 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	st := v.store.states[prodKey]
	if v.or.find(oldID) == nil || st.Rotation == state.RotationFailed || !v.events.Has(EventOldKeyRecheck, "$1.5000 spent after the switch") {
		t.Fatalf("first use must start a recheck: %+v %v", st, v.events.Events)
	}
	if pr := st.PendingRevokes[0]; *pr.Baseline != 1.5 || !pr.After.Equal(v.clk.t.Add(24*time.Hour)) {
		t.Fatalf("recheck must take a new baseline and wait recheck_grace: %+v", pr)
	}

	used = 1.75
	v.clk.add(24 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	st = v.store.states[prodKey]
	if v.or.find(oldID) == nil || st.Rotation != state.RotationFailed || !hasAlert(v.events, EventOldKeyInUse, prodKey, "#chat-core-alerts") ||
		!strings.Contains(st.RotationError, "$0.2500 spent after the switch, also after recheck_grace") {
		t.Fatalf("old key in use after the recheck must not be revoked: %+v", st)
	}
}

func TestOldKeyRecheckRevokes(t *testing.T) {
	v := setup(t)
	v.apply(t)
	oldID := v.store.states[prodKey].KeyID
	v.clk.add(days(84))
	_ = v.rotate(t, RotateOptions{})
	v.clk.add(time.Hour)
	_ = v.rotate(t, RotateOptions{})
	used := 1.5
	v.or.find(oldID).UsageUSD = &used
	v.clk.add(24 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if v.or.find(oldID) == nil {
		t.Fatal("old key revoked before the recheck")
	}

	v.clk.add(23 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if v.or.find(oldID) == nil {
		t.Fatal("old key revoked before recheck_grace")
	}
	v.clk.add(time.Hour)
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	st := v.store.states[prodKey]
	if v.or.find(oldID) != nil || len(st.PendingRevokes) != 0 || st.Rotation == state.RotationFailed {
		t.Fatalf("old key not revoked after a recheck with no new use: %+v", st)
	}
	if countEvents(v.events, EventOldKeyRevoked, prodKey) != 1 || countEvents(v.events, EventOldKeyInUse, prodKey) != 0 {
		t.Fatalf("want old_key_revoked and no old_key_in_use: %v", v.events.Events)
	}
}

// oldKeyInUseThenRetry fails a rotation with old_key_in_use ($1 after the switch, $0.5 after the recheck), runs
// rotate --retry and records the new baseline. The old key usage stays at $1.5.
func oldKeyInUseThenRetry(t *testing.T) (*env, string) {
	t.Helper()
	v := setup(t)
	v.apply(t)
	oldID := v.store.states[prodKey].KeyID
	v.clk.add(days(84))
	_ = v.rotate(t, RotateOptions{})
	v.clk.add(time.Hour)
	_ = v.rotate(t, RotateOptions{})
	used := 1.0
	v.or.find(oldID).UsageUSD = &used
	v.clk.add(24 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	used = 1.5
	v.clk.add(24 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if v.or.find(oldID) == nil || v.store.states[prodKey].Rotation != state.RotationFailed || !hasAlert(v.events, EventOldKeyInUse, prodKey, "#chat-core-alerts") {
		t.Fatal("old key in use must not be revoked")
	}

	if err := v.rotate(t, RotateOptions{Retry: []string{prodKey}}); err != nil {
		t.Fatal(err)
	}
	if prs := v.store.states[prodKey].PendingRevokes; len(prs) != 1 || prs[0].Baseline != nil || !prs[0].InUseAt.IsZero() {
		t.Fatalf("retry must clear the baseline and the recheck: %+v", prs)
	}
	v.clk.add(time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if b := v.store.states[prodKey].PendingRevokes[0].Baseline; b == nil || *b != 1.5 {
		t.Fatalf("new baseline not recorded: %+v", v.store.states[prodKey].PendingRevokes)
	}
	return v, oldID
}

func countEvents(l *EventLog, typ, key string) int {
	n := 0
	for _, e := range l.Events {
		if e.Type == typ && e.Key == key {
			n++
		}
	}
	return n
}

func TestRetryAfterOldKeyInUseTakesNewBaseline(t *testing.T) {
	v, oldID := oldKeyInUseThenRetry(t)
	inUse := countEvents(v.events, EventOldKeyInUse, prodKey)
	v.clk.add(24 * time.Hour)
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	if v.or.find(oldID) != nil || len(v.store.states[prodKey].PendingRevokes) != 0 {
		t.Fatalf("old key not revoked after retry: %+v", v.store.states[prodKey])
	}
	if countEvents(v.events, EventOldKeyRevoked, prodKey) != 1 || countEvents(v.events, EventOldKeyInUse, prodKey) != inUse {
		t.Fatalf("want old_key_revoked and no new old_key_in_use: %v", v.events.Events)
	}
}

func TestRetryAfterOldKeyInUseCountsNewSpend(t *testing.T) {
	v, oldID := oldKeyInUseThenRetry(t)
	used := 2.0
	v.or.find(oldID).UsageUSD = &used
	v.clk.add(24 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if st := v.store.states[prodKey]; st.Rotation == state.RotationFailed || st.PendingRevokes[0].InUseAt.IsZero() {
		t.Fatalf("the retry must allow a new recheck: %+v", st)
	}
	used = 2.5
	v.clk.add(24 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	st := v.store.states[prodKey]
	if v.or.find(oldID) == nil || st.Rotation != state.RotationFailed || !strings.Contains(st.RotationError, "$0.5000 spent after the switch, also after recheck_grace") {
		t.Fatalf("want failed rotation for spend after the retry: %+v", st)
	}
}

func TestRevokeWaitsForBaseline(t *testing.T) {
	v := setup(t)
	v.apply(t)
	oldID := v.store.states[prodKey].KeyID
	v.clk.add(days(84))
	_ = v.rotate(t, RotateOptions{})
	v.clk.add(25 * time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if v.or.find(oldID) == nil {
		t.Fatal("revoked without a usage baseline")
	}
	v.clk.add(time.Hour)
	_ = v.rotate(t, RotateOptions{})
	if v.or.find(oldID) != nil {
		t.Fatal("not revoked after an unchanged baseline")
	}
}

func TestRotateNow(t *testing.T) {
	v := setup(t)
	v.apply(t)
	oldID := v.store.states[prodKey].KeyID
	v.clk.add(days(10))
	if err := v.rotate(t, RotateOptions{Now: []string{prodKey}}); err != nil {
		t.Fatal(err)
	}
	st := v.store.states[prodKey]
	if st.KeyID == oldID || len(st.PendingRevokes) != 1 || !strings.Contains(st.PendingRevokes[0].Reason, "manual") {
		t.Fatalf("rotate now: %+v", st)
	}
	if err := v.rotate(t, RotateOptions{Now: []string{prodKey}}); err == nil || !strings.Contains(err.Error(), "in progress") {
		t.Fatalf("want in-progress error, got %v", err)
	}
	if len(v.store.states[prodKey].PendingRevokes) != 1 {
		t.Fatal("a second rotate-now during a pending revoke must not start another rotation")
	}
}

func (v *env) request(t *testing.T, r Request) (*Issued, error) {
	t.Helper()
	return v.e.Request(context.Background(), r)
}

func TestPersonalKeys(t *testing.T) {
	v := setup(t)
	if _, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "deepinfra"}); err == nil || !strings.Contains(err.Error(), "purpose") {
		t.Fatalf("want purpose error, got %v", err)
	}
	if _, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "deepinfra", Purpose: "x", LimitUSD: 500}); err == nil {
		t.Fatal("limit over max accepted")
	}
	if _, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "deepinfra", Purpose: "x", TTL: days(30)}); err == nil {
		t.Fatal("ttl over max accepted")
	}

	a, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "deepinfra", Purpose: "persona evals"})
	if err != nil {
		t.Fatal(err)
	}
	if a.LimitUSD != 25 || !strings.HasPrefix(a.Name, "personal-jdoe-") || v.dlv.got["jdoe/"+a.Name] == "" {
		t.Fatalf("issued %+v", a)
	}
	st := v.store.states[a.Name]
	if st.Purpose != "persona evals" || st.Team != "chat-core" || st.AlertChannel != "#chat-core-notifications" {
		t.Fatalf("state %+v", st)
	}

	v.clk.add(time.Second)
	if _, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "openrouter", Purpose: "y", LimitUSD: 100}); err != nil {
		t.Fatal(err)
	}
	v.clk.add(time.Second)
	if _, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "openrouter", Purpose: "z", LimitUSD: 1}); err == nil || !strings.Contains(err.Error(), "limit is 2") {
		t.Fatalf("want max_active error, got %v", err)
	}

	if p := v.plan(t); len(p.Unmanaged) != 0 || types(p) != "create:"+prodKey+" create:"+stagingKey {
		t.Fatalf("self-service keys leaked into plan: %s %v", types(p), p.Unmanaged)
	}
	list, err := v.e.Issued(context.Background(), IssuedFilter{Owner: "JDOE"})
	if err != nil || len(list) != 2 || list[0].Purpose == "" {
		t.Fatalf("issued: %v %v", list, err)
	}

	v.clk.add(days(12))
	_ = v.rotate(t, RotateOptions{})
	if !v.store.states[a.Name].ExpiryNotified || !v.events.Has(EventExpiryNotice, "will not be renewed") {
		t.Fatal("no expiry notice")
	}
	v.clk.add(days(2))
	_ = v.rotate(t, RotateOptions{})
	if _, ok := v.store.states[a.Name]; ok || len(v.di.keys) != 0 {
		t.Fatal("personal key not removed at expiry")
	}
}

func TestLocalKey(t *testing.T) {
	v := setup(t)
	if _, err := v.request(t, Request{User: "stranger", Kind: "local", Provider: "openrouter", Purpose: "dev"}); err == nil {
		t.Fatal("non-member got a key")
	}
	is, err := v.request(t, Request{User: "ASmith", Kind: "local", Provider: "openrouter", Purpose: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(is.Name, "local-asmith-") || is.LimitUSD != 20 || v.dlv.got["ASmith/"+is.Name] == "" {
		t.Fatalf("issued %+v", is)
	}
	if p := v.plan(t); len(p.Unmanaged) != 0 {
		t.Fatal("local key counted as unmanaged")
	}
	v.clk.add(days(7))
	_ = v.rotate(t, RotateOptions{})
	if _, ok := v.store.states[is.Name]; ok || len(v.or.keys) != 0 {
		t.Fatal("local key not removed at expiry")
	}
}

func TestHygiene(t *testing.T) {
	v := setup(t)
	v.apply(t)
	pk, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "openrouter", Purpose: "x"})
	if err != nil {
		t.Fatal(err)
	}
	v.e.Org = &fakeOrg{members: map[string]bool{"asmith": true}}
	v.clk.t = time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC)
	fs, err := v.e.Hygiene(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, f := range fs {
		kinds = append(kinds, f.Kind+":"+f.Name)
	}
	got := strings.Join(kinds, " ")
	for _, want := range []string{"owner-left:" + pk.Name, "unused:" + prodKey} {
		if !strings.Contains(got, want) {
			t.Fatalf("want %s in %s", want, got)
		}
	}
	if _, ok := v.store.states[pk.Name]; ok {
		t.Fatal("hygiene did not act")
	}
}

func hasAlert(l *EventLog, typ, key, channel string) bool {
	for _, ev := range l.Events {
		if ev.Type == typ && ev.Key == key && ev.Level == LevelAlert && ev.Channel == channel {
			return true
		}
	}
	return false
}

func TestEventsCarryRoutingFields(t *testing.T) {
	v := setup(t)
	v.e.RunURL = "https://ci/run/1"
	v.apply(t)
	var issued []Event
	for _, ev := range v.events.Events {
		if ev.Type == EventKeyIssued {
			issued = append(issued, ev)
		}
	}
	if len(issued) != 2 {
		t.Fatalf("want 2 key_issued events, got %v", v.events.Events)
	}
	ev := issued[0]
	if ev.Level != LevelInfo || ev.Team != "chat-core" || ev.Channel != "#chat-core-notifications" || ev.RunURL != "https://ci/run/1" || ev.Time.IsZero() {
		t.Fatalf("event: %+v", ev)
	}
}

func TestCustomRequestKind(t *testing.T) {
	v := setup(t)
	v.edit(t, "policy.yaml", "kinds:\n", "kinds:\n  contractor: {source: request, ttl: 3d, budget: {reset: weekly}, max_limit: 10, providers: [openrouter]}\n")
	if _, err := v.request(t, Request{User: "jdoe", Kind: "production", Provider: "openrouter", Purpose: "x"}); err == nil ||
		!strings.Contains(err.Error(), "want one of contractor, local, personal") {
		t.Fatalf("manifest kind accepted for request: %v", err)
	}
	if _, err := v.request(t, Request{User: "jdoe", Kind: "contractor", Provider: "deepinfra", Purpose: "x"}); err == nil {
		t.Fatal("provider outside kind accepted")
	}
	is, err := v.request(t, Request{User: "jdoe", Kind: "contractor", Provider: "openrouter", Purpose: "audit"})
	if err != nil {
		t.Fatal(err)
	}
	st := v.store.states[is.Name]
	if !strings.HasPrefix(is.Name, "contractor-jdoe-") || is.LimitUSD != 10 || is.LimitReset != "weekly" || st.LimitReset != "weekly" || v.or.keys[len(v.or.keys)-1].LimitReset != "weekly" || st.AlertChannel != "#chat-core-notifications" {
		t.Fatalf("issued %+v state %+v", is, st)
	}
	if list, err := v.e.Issued(context.Background(), IssuedFilter{Kind: "contractor"}); err != nil || len(list) != 1 {
		t.Fatalf("issued list %v %v", list, err)
	}
	v.clk.add(days(3))
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.store.states[is.Name]; ok {
		t.Fatal("contractor key not removed at expiry")
	}
}

func TestKindRemovedFromPolicy(t *testing.T) {
	v := setup(t)
	is, err := v.request(t, Request{User: "asmith", Kind: "local", Provider: "openrouter", Purpose: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	v.apply(t)
	v.edit(t, "policy.yaml", "  local:\n", "  old-local:\n")
	if p := v.plan(t); strings.Contains(types(p), "delete") {
		t.Fatalf("requested key of a removed kind planned for delete: %s", types(p))
	}
	v.clk.add(days(7))
	err = v.rotate(t, RotateOptions{})
	if _, ok := v.store.states[is.Name]; ok {
		t.Fatal("expired key of a removed kind not revoked")
	}
	if err != nil {
		t.Fatal(err)
	}

	for _, f := range []string{"policy.yaml", "teams/chat-core/prod-chat-core-dialog.yaml", "teams/chat-core/staging-chat-core-evals.yaml"} {
		p := filepath.Join(v.root, f)
		b, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.Replace(strings.Replace(string(b), "  production:\n", "  prod:\n", 1), "kind: production", "kind: prod", 1)), 0o644)
	}
	v.reload(t)
	if err := v.rotate(t, RotateOptions{}); err == nil || !strings.Contains(err.Error(), `kind "production" is not in policy.yaml kinds`) {
		t.Fatalf("want unknown kind error, got %v", err)
	}
}

func TestDisabledKey(t *testing.T) {
	v := setup(t)
	f := "teams/chat-core/" + prodKey + ".yaml"
	v.edit(t, f, "ttl: 90d", "ttl: 90d\ndisabled: true")
	v.apply(t)
	if !v.or.keys[0].Disabled {
		t.Fatal("new key with disabled: true is not disabled")
	}
	if !v.events.Has(EventKeyDisabled, "manifest") {
		t.Fatal("no key_disabled event")
	}
	if got := types(v.plan(t)); got != "" {
		t.Fatalf("plan after apply: %s", got)
	}

	// Rotation does not start for a disabled key, and --now fails.
	v.clk.t = v.clk.t.Add(days(85))
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(v.or.keys) != 1 {
		t.Fatal("disabled key rotated")
	}
	if err := v.rotate(t, RotateOptions{Now: []string{prodKey}, Only: []string{prodKey}}); err == nil {
		t.Fatal("rotate --now on a disabled key must fail")
	}

	if st, _ := v.store.GetState(context.Background(), prodKey); !st.Disabled {
		t.Fatal("state of a disabled key must have disabled: true")
	}

	// Without track_disabled, removing the field does not enable the key. The state saves the manifest value.
	v.edit(t, f, "disabled: true", "")
	if p := v.plan(t); types(p) != "update-state:"+prodKey || p.Actions[0].Detail != "disabled true -> false" {
		t.Fatalf("plan without track_disabled: %s %+v", types(p), p.Actions)
	}
	v.apply(t)
	if !v.or.keys[0].Disabled {
		t.Fatal("key enabled without track_disabled")
	}

	// With track_disabled, plan enables the key again.
	v.edit(t, "policy.yaml", "secrets: vault", "secrets: vault\ntrack_disabled: true")
	if got := types(v.plan(t)); got != "enable:"+prodKey {
		t.Fatalf("plan with track_disabled: %s", got)
	}
	v.apply(t)
	if v.or.keys[0].Disabled || !v.events.Has(EventKeyEnabled, "track_disabled") {
		t.Fatal("key not enabled")
	}

	// A key disabled by hand at the provider is enabled again.
	v.or.keys[0].Disabled = true
	if got := types(v.plan(t)); got != "enable:"+prodKey {
		t.Fatalf("plan after manual disable: %s", got)
	}
}

func TestDisabledKeyOldState(t *testing.T) {
	v := setup(t)
	f := "teams/chat-core/" + prodKey + ".yaml"
	v.edit(t, f, "ttl: 90d", "ttl: 90d\ndisabled: true")
	v.apply(t)
	ctx := context.Background()
	st, _ := v.store.GetState(ctx, prodKey)
	st.Disabled = false
	if err := v.store.PutState(ctx, st); err != nil {
		t.Fatal(err)
	}
	// A state from an older orkeys has no disabled field. The plan saves it without a change at the provider.
	if p := v.plan(t); types(p) != "update-state:"+prodKey || p.Actions[0].Detail != "disabled false -> true" {
		t.Fatalf("plan: %s %+v", types(p), p.Actions)
	}
}

func diCaps() provider.Caps {
	info, _ := provider.Lookup("deepinfra")
	return info.Caps
}

// DeepInfra disables keys only in its dashboard. plan cannot enable them, so it warns.
func TestDeepInfraKeyDisabledAtProvider(t *testing.T) {
	v := setup(t)
	v.edit(t, "policy.yaml", "secrets: vault", "secrets: vault\ntrack_disabled: true")
	v.apply(t)
	v.di.keys[0].Disabled = true
	p := v.plan(t)
	if got := types(p); got != "" {
		t.Fatalf("plan: %s", got)
	}
	if !strings.Contains(strings.Join(p.Warnings, "\n"), stagingKey+": key ") ||
		!strings.Contains(strings.Join(p.Warnings, "\n"), "orkeys cannot enable deepinfra keys") {
		t.Fatalf("warnings: %v", p.Warnings)
	}
}

// A provider removed from policy.yaml has no management key. plan forgets its keys: it deletes their secrets and
// state, and a person revokes the keys. Before, apply failed with "provider is not configured".
func TestProviderRemovedFromPolicy(t *testing.T) {
	v := setup(t)
	v.apply(t)
	if _, err := v.request(t, Request{User: "jdoe", Kind: "personal", Provider: "deepinfra", Purpose: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(v.root, "teams/chat-core/"+stagingKey+".yaml")); err != nil {
		t.Fatal(err)
	}
	pol, _ := os.ReadFile(filepath.Join(v.root, "policy.yaml"))
	pol = []byte(strings.ReplaceAll(string(pol), "providers: [openrouter, deepinfra]", "providers: [openrouter]"))
	pol = []byte(strings.Replace(string(pol), "  deepinfra:\n    management_key: kv/orkeys/providers/deepinfra\n", "", 1))
	if err := os.WriteFile(filepath.Join(v.root, "policy.yaml"), pol, 0o644); err != nil {
		t.Fatal(err)
	}
	delete(v.e.Providers, "deepinfra")
	v.reload(t)
	keys := len(v.di.keys)

	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatalf("rotate before apply: %v", err)
	}
	p := v.plan(t)
	var forgets []string
	for _, a := range p.Actions {
		if a.Type == ActForget {
			forgets = append(forgets, a.Name+": "+a.Detail)
		}
	}
	if len(forgets) != 2 || p.Deletes() != 2 || !strings.Contains(forgets[0]+forgets[1], "at deepinfra by hand") {
		t.Fatalf("plan: %s %v", types(p), forgets)
	}
	v.apply(t)
	if states, _ := v.store.ListStates(context.Background()); slices.ContainsFunc(states, func(st *state.State) bool { return st.Provider == "deepinfra" }) {
		t.Fatal("deepinfra state left after apply")
	}
	if _, err := v.store.Read(context.Background(), "kv/llm/staging/chat-core/evals"); err == nil {
		t.Fatal("secret of the forgotten key not deleted")
	}
	if len(v.di.keys) != keys || !v.events.Has(EventRevokeByHand, "provider deepinfra is not in policy.yaml") {
		t.Fatalf("keys at the provider %d -> %d; events %+v", keys, len(v.di.keys), v.events)
	}
	if got := types(v.plan(t)); got != "" {
		t.Fatalf("plan after apply: %s", got)
	}
}

func TestDisabledUnmanagedKeys(t *testing.T) {
	v := setup(t)
	v.apply(t)
	v.or.keys = append(v.or.keys, provider.Key{ID: "zzz", Name: "rogue"}, provider.Key{ID: "off", Name: "old", Disabled: true})
	if p := v.plan(t); len(p.Unmanaged) != 1 || p.Unmanaged[0].ID != "zzz" {
		t.Fatalf("track_disabled false: unmanaged %v", p.Unmanaged)
	}
	if c, err := v.e.Import(context.Background()); err != nil || len(c) != 1 {
		t.Fatalf("track_disabled false: import %+v %v", c, err)
	}
	v.edit(t, "policy.yaml", "secrets: vault", "secrets: vault\ntrack_disabled: true")
	if p := v.plan(t); len(p.Unmanaged) != 2 {
		t.Fatalf("track_disabled true: unmanaged %v", p.Unmanaged)
	}
	v.edit(t, "policy.yaml", "    management_key: kv/orkeys/providers/openrouter\n", "    management_key: kv/orkeys/providers/openrouter\n    options: {ignore_disabled: true}\n")
	if p := v.plan(t); len(p.Unmanaged) != 1 || p.Unmanaged[0].ID != "zzz" {
		t.Fatalf("ignore_disabled true: unmanaged %v", p.Unmanaged)
	}
}

func TestIgnoredUnmanagedKeys(t *testing.T) {
	v := setup(t)
	v.apply(t)
	managed := v.store.states[prodKey].KeyID
	v.or.keys = append(v.or.keys, provider.Key{ID: "zzz", Name: "rogue"}, provider.Key{ID: "yyy", Name: "rogue"})
	v.edit(t, "policy.yaml", "    management_key: kv/orkeys/providers/openrouter\n",
		"    management_key: kv/orkeys/providers/openrouter\n    options:\n      ignore_unmanaged: [yyy, gone, "+managed+"]\n")
	p := v.plan(t)
	if len(p.Unmanaged) != 1 || p.Unmanaged[0].ID != "zzz" {
		t.Fatalf("unmanaged %v", p.Unmanaged)
	}
	w := fmt.Sprint(p.Warnings)
	if !strings.Contains(w, "providers.openrouter.options.ignore_unmanaged: no key with id gone") ||
		!strings.Contains(w, "providers.openrouter.options.ignore_unmanaged: key "+managed+" is managed as "+prodKey) {
		t.Fatalf("warnings: %v", p.Warnings)
	}
	if c, err := v.e.Import(context.Background()); err != nil || len(c) != 1 || c[0].Key.ID != "zzz" {
		t.Fatalf("import %+v %v", c, err)
	}

	v.edit(t, "policy.yaml", "    options:\n", "    options:\n      report_unmanaged: false\n")
	if p := v.plan(t); len(p.Unmanaged) != 0 {
		t.Fatalf("report false: unmanaged %v", p.Unmanaged)
	}
	if c, err := v.e.Import(context.Background()); err != nil || len(c) != 1 {
		t.Fatalf("report false must keep import: %+v %v", c, err)
	}
}

func TestTwoProvidersOfOneKind(t *testing.T) {
	v := setup(t)
	priv := &fakeProvider{name: "openrouter-private", caps: v.or.caps}
	v.e.Providers["openrouter-private"] = priv
	v.edit(t, "policy.yaml", "providers:\n", "providers:\n  openrouter-private:\n    kind: openrouter\n")
	f := "teams/chat-core/" + prodKey + ".yaml"
	v.edit(t, f, "provider: openrouter", "provider: openrouter-private")
	v.apply(t)
	if len(priv.keys) != 1 || len(v.or.keys) != 0 {
		t.Fatalf("key went to the wrong provider: private %d, openrouter %d", len(priv.keys), len(v.or.keys))
	}
	if st := v.store.states[prodKey]; st.Provider != "openrouter-private" {
		t.Fatalf("state provider: %q", st.Provider)
	}
	if got := types(v.plan(t)); got != "" {
		t.Fatalf("plan after apply: %s", got)
	}

	// A key in the other account is unmanaged there, with that provider name.
	v.or.keys = append(v.or.keys, provider.Key{ID: "zzz", Name: "rogue"})
	p := v.plan(t)
	if len(p.Unmanaged) != 1 || p.Unmanaged[0].Provider != "openrouter" {
		t.Fatalf("unmanaged: %v", p.Unmanaged)
	}
}
