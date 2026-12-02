package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeKeyFile(t *testing.T, v *env, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(v.root, "teams/chat-core/"+name+".yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func handKeyFile(name string, paths ...string) string {
	var b strings.Builder
	b.WriteString("name: " + name + "\nkind: production\nprovider: img\nenv: prod\ndescription: Image generation.\nsecret:\n")
	for _, p := range paths {
		b.WriteString("  - path: " + p + "\n")
	}
	return b.String()
}

// A new key lists the secret of a deleted key. apply must not adopt the value that the delete revokes, and the
// delete must keep the field.
func TestReplacedKeyKeepsSharedSecret(t *testing.T) {
	v, h := setupHand(t, handManifest)
	v.apply(t)
	h.add("k1")
	v.put2(t, handKey, "k1:s1")
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}

	const next = "prod-chat-core-img2"
	if err := os.Remove(filepath.Join(v.root, "teams/chat-core/"+handKey+".yaml")); err != nil {
		t.Fatal(err)
	}
	writeKeyFile(t, v, next, handKeyFile(next, "kv/llm/prod/chat-core/img"))
	v.reload(t)

	p := v.plan(t)
	if types(p) != "delete:"+handKey || !strings.Contains(strings.Join(p.Warnings, "\n"), "key k1 from the secret belongs to key "+handKey) {
		t.Fatalf("plan: %s %v", types(p), p.Warnings)
	}
	v.apply(t)
	if h.find("k1") != nil || v.store.secrets[handSecret] == "" {
		t.Fatalf("after delete: keys %v, secret %q", h.keys, v.store.secrets[handSecret])
	}

	// The field holds the revoked value. The new key waits for a new value.
	if p := v.plan(t); types(p) != "" || !strings.Contains(strings.Join(p.Warnings, "\n"), "key k1 from the secret is not at img") {
		t.Fatalf("plan after delete: %s %v", types(p), p.Warnings)
	}
	h.add("k2")
	if err := v.store.Put(context.Background(), "kv/llm/prod/chat-core/img", "api_key", "k2:s2", nil); err != nil {
		t.Fatal(err)
	}
	if p := v.plan(t); types(p) != "register:"+next || !strings.Contains(p.Actions[0].Detail, "adopt value k2") {
		t.Fatalf("plan with a new value: %s %v", types(p), p.Warnings)
	}
}

// A secret place moves from one key to another. The grace time of the old place must not delete the value of the
// key that lists it now.
func TestMovedPlaceKeepsValueOfNewOwner(t *testing.T) {
	const (
		other  = "prod-chat-core-vid"
		p1     = "kv/llm/prod/chat-core/img"
		p2     = "kv/llm/prod/chat-core/shared"
		p3     = "kv/llm/prod/chat-core/vid"
		shared = p2 + "#api_key"
	)
	v, h := setupHand(t, handKeyFile(handKey, p1, p2))
	writeKeyFile(t, v, other, handKeyFile(other, p3))
	v.reload(t)
	v.apply(t)
	h.add("ka")
	h.add("kb")
	v.put2(t, handKey, "ka:sa")
	v.put2(t, other, "kb:sb")
	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}

	writeKeyFile(t, v, handKey, handKeyFile(handKey, p1))
	writeKeyFile(t, v, other, handKeyFile(other, p3, p2))
	v.reload(t)
	if got := types(v.plan(t)); got != "move-secret:"+handKey+" move-secret:"+other {
		t.Fatalf("plan: %s", got)
	}
	v.apply(t)
	if got := v.store.secrets[shared]; got != "kb:sb" {
		t.Fatalf("shared place after move: %q", got)
	}

	if err := v.rotate(t, RotateOptions{}); err != nil {
		t.Fatal(err)
	}
	v.clk.add(25 * time.Hour)
	for range 2 {
		if err := v.rotate(t, RotateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := v.store.secrets[shared]; got != "kb:sb" {
		t.Fatalf("shared place after grace: %q", got)
	}
	if st := v.store.states[handKey]; len(st.PendingRevokes) != 0 {
		t.Fatalf("pending revokes of %s: %+v", handKey, st.PendingRevokes)
	}
}
