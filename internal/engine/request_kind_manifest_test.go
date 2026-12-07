package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sandboxKey = "dev-chat-core-sandbox"

const sandboxFile = `name: dev-chat-core-sandbox
kind: personal
provider: openrouter
env: dev
service: sandbox
description: Shared sandbox for prompt tests.
budget: {limit: 50}
secret: {path: kv/llm/dev/chat-core/sandbox}
`

// A manifest key of a kind with source: request: apply creates it, rotate revokes it at expiry, and apply does not
// make it again.
func TestManifestKeyOfRequestKind(t *testing.T) {
	v := setup(t)
	writeKeyFile(t, v, sandboxKey, sandboxFile)
	v.reload(t)

	if got := types(v.plan(t)); !strings.Contains(got, "create:"+sandboxKey) {
		t.Fatalf("plan: %s", got)
	}
	v.apply(t)
	st, ok := v.store.states[sandboxKey]
	if !ok || st.Owner != "" || st.LimitUSD != 50 || st.AlertChannel != "#chat-core-alerts" ||
		!st.ExpiresAt.Equal(v.clk.t.Add(days(14))) {
		t.Fatalf("state %+v", st)
	}
	if v.store.secrets["kv/llm/dev/chat-core/sandbox#api_key"] == "" {
		t.Fatal("secret not written")
	}
	list, err := v.e.Issued(context.Background(), IssuedFilter{})
	if err != nil || len(list) != 0 {
		t.Fatalf("issued: %v %v", list, err)
	}
	if err := v.e.Revoke(context.Background(), []string{sandboxKey}, ""); err == nil ||
		!strings.Contains(err.Error(), "has a manifest") {
		t.Fatalf("revoke: %v", err)
	}

	if err := v.rotate(t, RotateOptions{Now: []string{sandboxKey}}); err == nil || !strings.Contains(err.Error(), "do not rotate") {
		t.Fatalf("rotate --now: %v", err)
	}

	// kinds.personal: ttl 14d, notify_before 3d.
	oldID := st.KeyID
	v.clk.add(days(11))
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	st = v.store.states[sandboxKey]
	if st.KeyID != oldID || len(st.PendingRevokes) != 0 || !st.ExpiryNotified ||
		!v.events.Has(EventExpiryNotice, "revokes it then") {
		t.Fatalf("before expiry: %+v", st)
	}

	v.clk.add(days(3))
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	st = v.store.states[sandboxKey]
	if !st.Expired || st.KeyID != "" || len(st.Secrets) != 0 || v.or.find(oldID) != nil {
		t.Fatalf("not revoked at expiry: %+v", st)
	}
	if _, ok := v.store.secrets["kv/llm/dev/chat-core/sandbox#api_key"]; ok {
		t.Fatal("secret field not deleted")
	}
	if !v.events.Has(EventKeyRevoked, "expired") {
		t.Fatal("no key_revoked event")
	}
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}

	p := v.plan(t)
	if strings.Contains(types(p), sandboxKey) || !strings.Contains(strings.Join(p.Warnings, "\n"), sandboxKey+": personal key expired") {
		t.Fatalf("plan after expiry: %s %v", types(p), p.Warnings)
	}

	if err := os.Remove(filepath.Join(v.root, "teams/chat-core/"+sandboxKey+".yaml")); err != nil {
		t.Fatal(err)
	}
	v.reload(t)
	p = v.plan(t)
	if types(p) != "delete:"+sandboxKey || p.Deletes() != 0 {
		t.Fatalf("plan after delete: %s, deletes %d", types(p), p.Deletes())
	}
	v.apply(t)
	if _, ok := v.store.states[sandboxKey]; ok {
		t.Fatal("expired state not removed")
	}
}
