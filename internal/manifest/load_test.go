package manifest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hatedabamboo/orkeys/internal/provider"
)

func TestLoadValid(t *testing.T) {
	inv, err := Load("testdata/repo")
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	if len(inv.Keys) != 2 || inv.Teams["chat-core"] == nil {
		t.Fatalf("loaded %d keys", len(inv.Keys))
	}
	k := inv.Key("prod-chat-core-dialog")
	if k.Team != "chat-core" || k.TTL.Duration != 90*24*time.Hour {
		t.Fatalf("key: %+v", k)
	}
	if k.Budget.Limit != 200 || k.Budget.Reset != "monthly" || len(k.SecretTargets()) != 1 || k.SecretTargets()[0].Field != "api_key" || false {
		t.Fatal("defaults")
	}
	if inv.Policy.Kind("local").Budget.Limit != 20 || inv.Policy.Kind("personal").MaxActive != 2 {
		t.Fatal("self-service defaults")
	}
	if !inv.Teams["chat-core"].HasMember("ASmith") || inv.Teams["chat-core"].GitHubSlug("acme") != "" {
		t.Fatal("static members")
	}
}

func copyRepo(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.Walk("testdata/repo", func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("testdata/repo", p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestValidateProblems(t *testing.T) {
	cases := map[string]struct{ file, body, want string }{
		"ttl over max": {"teams/chat-core/prod-chat-core-x.yaml", `
name: prod-chat-core-x
kind: production
provider: openrouter
env: prod
service: x
description: d
budget: {limit: 10}
ttl: 120d
secret: {path: kv/llm/x}
`, "ttl: more than kinds.production.ttl 90d"},
		"wrong prefix": {"teams/chat-core/prod-other-x.yaml", `
name: prod-other-x
kind: production
provider: openrouter
env: prod
service: x
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/y}
`, `must start with "prod-chat-core-"`},
		"file name": {"teams/chat-core/wrong.yaml", `
name: prod-chat-core-y
kind: production
provider: openrouter
env: prod
service: y
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/z}
`, "file name must be"},
		"personal manifest": {"teams/chat-core/personal-chat-core-jdoe-x.yaml", `
name: personal-chat-core-jdoe-x
kind: personal
provider: openrouter
description: d
budget: {limit: 10}
ttl: 7d
`, "prefix personal- is reserved for requested personal keys"},
		"request kind over max_limit": {"teams/chat-core/dev-chat-core-p.yaml", `
name: dev-chat-core-p
kind: personal
provider: openrouter
env: dev
description: d
budget: {limit: 500}
secret: {path: kv/llm/p}
`, "budget.limit"},
		"request kind ttl over kind": {"teams/chat-core/dev-chat-core-q.yaml", `
name: dev-chat-core-q
kind: personal
provider: openrouter
env: dev
description: d
ttl: 30d
secret: {path: kv/llm/q}
`, "ttl: more than kinds.personal.ttl 14d"},

		"unknown kind": {"teams/chat-core/prod-chat-core-u.yaml", `
name: prod-chat-core-u
kind: batch
provider: openrouter
env: prod
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/u}
`, `kind: "batch" is not in policy.yaml kinds`},
		"duplicate secret path": {"teams/chat-core/prod-chat-core-dup.yaml", `
name: prod-chat-core-dup
kind: production
provider: openrouter
env: prod
service: dup
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/prod/chat-core/dialog}
`, "already used by"},
		"scopes on openrouter": {"teams/chat-core/prod-chat-core-s.yaml", `
name: prod-chat-core-s
kind: production
provider: openrouter
env: prod
service: s
scopes: [inference]
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/s}
`, "openrouter keys have no scopes"},
		"disabled on openai": {"teams/chat-core/prod-chat-core-oa.yaml", `
name: prod-chat-core-oa
kind: production
provider: openai
env: prod
service: oa
description: d
budget: {limit: 10}
ttl: 30d
disabled: true
secret: {path: kv/llm/oa}
`, "disabled: openai keys cannot be disabled"},
		"ttl over openai max": {"teams/chat-core/prod-chat-core-ob.yaml", `
name: prod-chat-core-ob
kind: production
provider: openai
env: prod
service: ob
description: d
budget: {limit: 10}
ttl: 400d
secret: {path: kv/llm/ob}
`, "ttl: more than 365d, the longest expiry of openai keys"},
		"full preset on fal": {"teams/chat-core/prod-chat-core-fa.yaml", `
name: prod-chat-core-fa
kind: production
provider: fal
env: prod
service: fa
scopes: [FULL]
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/fa}
`, "scopes: preset FULL is not allowed"},
		"import on fal": {"teams/chat-core/prod-chat-core-fb.yaml", `
name: prod-chat-core-fb
kind: production
provider: fal
env: prod
service: fb
description: d
import: {id: fal_sk_1, name: old}
secret: {path: kv/llm/fb}
`, "import: not allowed for fal keys without track_only"},
		"scopes on fal": {"teams/chat-core/prod-chat-core-fc.yaml", `
name: prod-chat-core-fc
kind: production
provider: fal
env: prod
service: fc
description: d
scopes: [API]
secret: {path: kv/llm/fc}
`, "scopes: orkeys does not make fal keys"},
		"weekly reset on elevenlabs": {"teams/chat-core/prod-chat-core-ea.yaml", `
name: prod-chat-core-ea
kind: production
provider: elevenlabs
env: prod
service: ea
description: d
budget: {limit: 10, reset: weekly}
ttl: 30d
secret: {path: kv/llm/ea}
`, "budget.reset: elevenlabs supports only monthly limits"},
		"ttl over elevenlabs max": {"teams/chat-core/prod-chat-core-eb.yaml", `
name: prod-chat-core-eb
kind: production
provider: elevenlabs
env: prod
service: eb
description: d
budget: {limit: 10}
ttl: 91d
secret: {path: kv/llm/eb}
`, "ttl: more than 90d, the longest expiry of elevenlabs keys"},
		"gemini name too long": {"teams/chat-core/prod-chat-core-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.yaml", `
name: prod-chat-core-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
kind: production
provider: gemini
env: prod
service: g
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/g}
`, "name: 55 characters; gemini key names have at most 63, so the manifest name can have at most 54"},
		"gemini disabled": {"teams/chat-core/prod-chat-core-gd.yaml", `
name: prod-chat-core-gd
kind: production
provider: gemini
env: prod
service: gd
description: d
disabled: true
secret: {path: kv/llm/gd}
`, "disabled: gemini keys cannot be disabled"},
		"all scopes on elevenlabs": {"teams/chat-core/prod-chat-core-ec.yaml", `
name: prod-chat-core-ec
kind: production
provider: elevenlabs
env: prod
service: ec
description: d
scopes: [all]
secret: {path: kv/llm/ec}
`, "scopes: permission all is not allowed"},
		"import without name": {"teams/chat-core/prod-chat-core-i.yaml", `
name: prod-chat-core-i
kind: production
provider: openrouter
env: prod
description: d
import: {id: abc}
secret: {path: kv/llm/i}
`, "import: id and name are required"},
		"bad consumer": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: eso, cluster: a, namespace: b, restart: [pod/x]}
`, "externalsecret: required"}, "github no repo or org": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, name: X}
`, "set exactly one of repo or org"},
		"github bad name": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: GITHUB_X}
`, "not a valid GitHub secret name"},
		"github env with org": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, org: a, environment: prod, name: X}
`, "environment: only with repo"},
		"github visibility with repo": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, visibility: all, name: X}
`, "visibility: only with org"},
		"github with cluster": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, cluster: c}
`, "consumer type github has no field cluster"},
		"github workflow with org": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, org: a, name: X, workflows: [{workflow: deploy.yml}]}
`, "workflows: only with repo"},
		"github workflow path": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [{workflow: .github/workflows/deploy.yml}]}
`, "is not a workflow file name"},
		"github workflow without name": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [{ref: main}]}
`, "workflows[0].workflow: required"},
		"github bad ref": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [{workflow: deploy.yml, ref: "a b"}]}
`, "is not a branch or tag name"},
		"github workflow unknown field": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [{workflow: deploy.yml, branch: main}]}
`, "workflows has no field branch"},
		"github workflow twice": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [{workflow: deploy.yml}, {workflow: deploy.yml}]}
`, "workflows[1]: same workflow, ref and inputs as workflows[0]"},
		"github workflow twice with the same inputs": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [{workflow: deploy.yml, inputs: {env: prod}}, {workflow: deploy.yml, inputs: {env: prod}}]}
`, "workflows[1]: same workflow, ref and inputs as workflows[0]"},
		"github workflow empty inputs is no inputs": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [{workflow: deploy.yml}, {workflow: deploy.yml, inputs: {}}]}
`, "workflows[1]: same workflow, ref and inputs as workflows[0]"},
		"github workflows not a list of maps": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X, workflows: [deploy.yml]}
`, "workflows: want a mapping"},
		"eso with repo": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: eso, cluster: a, namespace: b, externalsecret: e, repo: a/b}
`, "consumer type eso has no field repo"},
		"unknown consumer type": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
description: d
secret: {path: kv/llm/c}
consumers:
  - {type: vercel, project: x}
`, "consumer type \"vercel\": want one of direct, eso, github"},
		"github duplicate": {"teams/chat-core/prod-chat-core-c.yaml", `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - {type: github, repo: a/b, name: X}
  - {type: github, repo: a/b, name: x}
`, "already written by prod-chat-core-c"},
		"secret listed twice": {"teams/chat-core/prod-chat-core-d.yaml", `
name: prod-chat-core-d
kind: production
provider: openrouter
env: prod
description: d
secret:
  - {path: kv/llm/d}
  - {path: kv/llm/d, field: api_key}
`, "secret[1]: kv/llm/d#api_key is listed twice"},
		"secret list path used by other key": {"teams/chat-core/prod-chat-core-d.yaml", `
name: prod-chat-core-d
kind: production
provider: openrouter
env: prod
description: d
secret:
  - {path: kv/llm/d}
  - {path: kv/llm/prod/chat-core/dialog}
`, "kv/llm/prod/chat-core/dialog#api_key is already used by prod-chat-core-"},
		"secret field too long": {"teams/chat-core/prod-chat-core-d.yaml", `
name: prod-chat-core-d
kind: production
provider: openrouter
env: prod
description: d
secret: {path: kv/llm/d, field: xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx}
`, "secret.field: longer than 114 characters"},
		"secret list no path": {"teams/chat-core/prod-chat-core-d.yaml", `
name: prod-chat-core-d
kind: production
provider: openrouter
env: prod
description: d
secret:
  - {path: kv/llm/d}
  - {field: x}
`, "secret[1].path: required"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := copyRepo(t)
			if err := os.WriteFile(filepath.Join(root, c.file), []byte(c.body), 0o644); err != nil {
				t.Fatal(err)
			}
			// A field that the consumer type does not have fails the load, not the validation.
			var all []string
			if inv, err := Load(root); err != nil {
				all = append(all, err.Error())
			} else {
				for _, p := range inv.Validate() {
					all = append(all, p.String())
				}
			}
			if !strings.Contains(strings.Join(all, "\n"), c.want) {
				t.Fatalf("want %q in:\n%s", c.want, strings.Join(all, "\n"))
			}
		})
	}
}

func TestSecretPathSharedByKeys(t *testing.T) {
	cases := map[string]struct{ policy, field, want string }{
		"other field":           {"", "agents_key", ""},
		"same field":            {"", "api_key", "kv/llm/prod/chat-core/dialog#api_key is already used by prod-chat-core-"},
		"vault allows any char": {"", "agents#key", ""},
		"aws tag chars":         {"state: s3://bucket/p\nsecrets: aws\n", "agents#key", "secret.field: want only letters"},
		"aws valid field":       {"state: s3://bucket/p\nsecrets: aws\n", "agents.key", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := copyRepo(t)
			if c.policy != "" {
				pp := filepath.Join(root, "policy.yaml")
				b, _ := os.ReadFile(pp)
				_ = os.WriteFile(pp, []byte(strings.Replace(string(b), "state: vault://kv/orkeys/state\nsecrets: vault\n", c.policy, 1)), 0o644)
			}
			body := fmt.Sprintf(`
name: prod-chat-core-agents
kind: production
provider: openrouter
env: prod
description: d
budget: {limit: 10}
secret: {path: kv/llm/prod/chat-core/dialog, field: %q}
`, c.field)
			_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-agents.yaml"), []byte(body), 0o644)
			inv, err := Load(root)
			if err != nil {
				t.Fatal(err)
			}
			var all []string
			for _, p := range inv.Validate() {
				all = append(all, p.String())
			}
			got := strings.Join(all, "\n")
			if (c.want == "" && got != "") || (c.want != "" && !strings.Contains(got, c.want)) {
				t.Fatalf("want %q, got:\n%s", c.want, got)
			}
		})
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	root := copyRepo(t)
	f := filepath.Join(root, "teams/chat-core/team.yaml")
	b, _ := os.ReadFile(f)
	_ = os.WriteFile(f, append(b, []byte("slak: typo\n")...), 0o644)
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "slak") {
		t.Fatalf("want unknown field error, got %v", err)
	}
}

func TestPolicyStores(t *testing.T) {
	cases := map[string]string{
		"state: gcs://b/p\n":                   "state: want vault://",
		"state: vault://infra\n":               "state: want vault://",
		"secrets: gcp\n":                       "secrets: want vault or aws",
		"state: s3://bucket/p\nsecrets: aws\n": "",
	}
	for extra, want := range cases {
		root := copyRepo(t)
		p := filepath.Join(root, "policy.yaml")
		b, _ := os.ReadFile(p)
		s := strings.Replace(string(b), "state: vault://kv/orkeys/state\nsecrets: vault\n", extra, 1)
		_ = os.WriteFile(p, []byte(s), 0o644)
		inv, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, pr := range inv.Validate() {
			all = append(all, pr.String())
		}
		got := strings.Join(all, "\n")
		if want == "" && got != "" {
			t.Errorf("%q: unexpected problems:\n%s", extra, got)
		}
		if want != "" && !strings.Contains(got, want) {
			t.Errorf("%q: want %q in:\n%s", extra, want, got)
		}
	}
}

func TestConfigurableNaming(t *testing.T) {
	key := `
name: %s
kind: production
provider: openrouter
env: %s
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/%s}
`
	cases := []struct {
		policy, name, env, want string
	}{
		{"envs: [live, test]\n", "live-chat-core-x", "live", ""},
		{"envs: [live, test]\n", "prod-chat-core-x", "prod", "env: want one of live, test"},
		{"name_prefix: \"\"\n", "anything-goes", "prod", ""},
		{"name_prefix: \"{team}.{env}.\"\n", "chat-core.prod.x", "prod", ""},
		{"name_prefix: \"{team}.{env}.\"\n", "prod-chat-core-x", "prod", `must start with "chat-core.prod."`},
	}
	for _, c := range cases {
		root := copyRepo(t)
		pp := filepath.Join(root, "policy.yaml")
		b, _ := os.ReadFile(pp)
		s := string(b)
		s = strings.Replace(s, s[:strings.Index(s, "\n")+1], "", 1)
		_ = os.WriteFile(pp, []byte(s+c.policy), 0o644)
		_ = os.WriteFile(filepath.Join(root, "teams/chat-core", c.name+".yaml"), []byte(fmt.Sprintf(key, c.name, c.env, c.name)), 0o644)
		inv, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, p := range inv.Validate() {
			if strings.Contains(p.Path, c.name) {
				all = append(all, p.String())
			}
		}
		got := strings.Join(all, "\n")
		if (c.want == "" && got != "") || (c.want != "" && !strings.Contains(got, c.want)) {
			t.Errorf("%q %s: want %q, got:\n%s", c.policy, c.name, c.want, got)
		}
	}
}

func TestChannelsOptional(t *testing.T) {
	root := copyRepo(t)
	_ = os.WriteFile(filepath.Join(root, "teams/chat-core/team.yaml"), []byte("team: chat-core\nmembers: [jdoe]\n"), 0o644)
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
}

func TestExampleInventoryIsValid(t *testing.T) {
	inv, err := Load("../../examples/inventory")
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("examples/inventory has problems: %v", ps)
	}
	if len(inv.Keys) != 3 || inv.Teams["search"] == nil {
		t.Fatalf("loaded %d keys", len(inv.Keys))
	}
}

func TestBudgetReset(t *testing.T) {
	key := `
name: prod-chat-core-h
kind: production
provider: %s
env: prod
description: d
budget: {reset: %s, limit: 400}
ttl: 30d
secret: {path: kv/llm/h}
`
	for _, c := range []struct {
		provider, reset, want string
	}{
		{"openrouter", "daily", ""},
		{"openrouter", "weekly", ""},
		{"openrouter", "hourly", "budget.reset: want daily, weekly or monthly"},
		{"deepinfra", "monthly", ""},
		{"deepinfra", "daily", "deepinfra supports only monthly limits"},
	} {
		root := copyRepo(t)
		_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-h.yaml"), []byte(fmt.Sprintf(key, c.provider, c.reset)), 0o644)
		inv, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		ps := fmt.Sprint(inv.Validate())
		if c.want == "" && ps != "[]" || c.want != "" && !strings.Contains(ps, c.want) {
			t.Errorf("%s %s: want %q, got %s", c.provider, c.reset, c.want, ps)
		}
	}
}

func withKinds(t *testing.T, kinds string) string {
	t.Helper()
	root := copyRepo(t)
	p := filepath.Join(root, "policy.yaml")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "kinds:\n", "kinds:\n"+kinds, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestKindPolicyProblems(t *testing.T) {
	cases := map[string]struct{ kind, want string }{
		"no ttl":           {"  batch: {max_limit: 5}\n", "kinds.batch.ttl: required"},
		"bad source":       {"  batch: {source: cron, ttl: 7d}\n", "kinds.batch.source: want manifest or request"},
		"request no max":   {"  guest: {source: request, ttl: 7d}\n", "kinds.guest.max_limit: required for source: request"},
		"request rotation": {"  guest: {source: request, ttl: 7d, max_limit: 5, rotate_before: 1d}\n", "only for source: manifest"},
		"request recheck":  {"  guest: {source: request, ttl: 7d, max_limit: 5, recheck_grace: 1d}\n", "only for source: manifest"},
		"manifest notify":  {"  batch: {ttl: 30d, notify_before: 1d}\n", "only for source: request"},
		"ttl under rotate": {"  batch: {ttl: 2d}\n", "kinds.batch.ttl: must be longer than rotate_before"},
		"default over max": {"  batch: {ttl: 30d, budget: {limit: 9}, max_limit: 5}\n", "kinds.batch.budget.limit: more than max_limit"},
		"bad reset":        {"  batch: {ttl: 30d, budget: {reset: yearly}}\n", "kinds.batch.budget.reset: want daily, weekly or monthly"},
		"unknown provider": {"  batch: {ttl: 30d, providers: [openai]}\n", `kinds.batch.providers: "openai" is not in providers`},
		"bad name":         {"  Batch_1: {ttl: 30d}\n", "kinds.Batch_1: name must match"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			inv, err := Load(withKinds(t, c.kind))
			if err != nil {
				t.Fatal(err)
			}
			var all []string
			for _, p := range inv.Validate() {
				all = append(all, p.String())
			}
			if !strings.Contains(strings.Join(all, "\n"), c.want) {
				t.Fatalf("want %q in:\n%s", c.want, strings.Join(all, "\n"))
			}
		})
	}
}

func TestCustomManifestKind(t *testing.T) {
	root := withKinds(t, "  batch: {ttl: 30d, rotate_before: 3d, budget: {reset: weekly, limit: 5}, max_limit: 50, providers: [openrouter]}\n")
	key := `
name: prod-chat-core-batch
kind: batch
provider: %s
env: prod
description: nightly batch
secret: {path: kv/llm/batch}
%s`
	write := func(p, extra string) *Inventory {
		_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-batch.yaml"), []byte(fmt.Sprintf(key, p, extra)), 0o644)
		inv, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		return inv
	}

	inv := write("openrouter", "")
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	k := inv.Key("prod-chat-core-batch")
	if k.TTL.Duration != 30*24*hour || k.Budget.Limit != 5 || k.Budget.Reset != "weekly" {
		t.Fatalf("defaults not applied: ttl %s budget %+v", k.TTL.Duration, k.Budget)
	}
	if kp := inv.Policy.Kind("batch"); kp.RevokeGrace.Duration != 24*hour || kp.RecheckGrace.Duration != 24*hour {
		t.Fatalf("grace defaults not applied: %+v", kp)
	}

	for extra, want := range map[string]string{
		"budget: {limit: 60}": "budget.limit: more than kinds.batch.max_limit 50",
		"ttl: 40d":            "ttl: more than kinds.batch.ttl 30d",
	} {
		if ps := fmt.Sprint(write("openrouter", extra).Validate()); !strings.Contains(ps, want) {
			t.Errorf("%s: want %q in %s", extra, want, ps)
		}
	}
	if ps := fmt.Sprint(write("deepinfra", "").Validate()); !strings.Contains(ps, "batch keys allow only openrouter") {
		t.Errorf("provider not checked: %s", ps)
	}
}

func TestDuplicateImport(t *testing.T) {
	root := copyRepo(t)
	for _, n := range []string{"a", "b"} {
		body := fmt.Sprintf("name: prod-chat-core-%s\nkind: production\nprovider: openrouter\nenv: prod\ndescription: d\nimport: {id: same, name: old}\nsecret: {path: kv/llm/%s}\n", n, n)
		_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-"+n+".yaml"), []byte(body), 0o644)
	}
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, "import.id: already imported by prod-chat-core-a") {
		t.Fatalf("duplicate import not found: %s", ps)
	}
}

func TestGitHubTeam(t *testing.T) {
	cases := []struct{ name, team, org, want, slug string }{
		{"default slug", "team: chat-core\n", "acme", "", "chat-core"},
		{"own slug", "team: chat-core\ngithub_team: chat\n", "acme", "", "chat"},
		{"static", "team: chat-core\nmembers: [jdoe]\n", "acme", "", ""},
		{"no org, no members", "team: chat-core\n", "", "", ""},
		{"both", "team: chat-core\nmembers: [jdoe]\ngithub_team: chat\n", "acme", "members and github_team: set only one", ""},
		{"no org", "team: chat-core\ngithub_team: chat\n", "", "github_team: needs github.org", ""},
		{"bad slug", "team: chat-core\ngithub_team: Chat Core\n", "acme", "not a GitHub team slug", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := copyRepo(t)
			_ = os.WriteFile(filepath.Join(root, "teams/chat-core/team.yaml"), []byte(c.team), 0o644)
			pol, _ := os.ReadFile(filepath.Join(root, "policy.yaml"))
			pol = []byte(strings.Replace(string(pol), "github:\n  org: example\n", "github: {org: \""+c.org+"\"}\n", 1))
			_ = os.WriteFile(filepath.Join(root, "policy.yaml"), pol, 0o644)
			inv, err := Load(root)
			if err != nil {
				t.Fatal(err)
			}
			var all []string
			for _, p := range inv.Validate() {
				all = append(all, p.String())
			}
			got := strings.Join(all, "\n")
			if (c.want == "" && got != "") || (c.want != "" && !strings.Contains(got, c.want)) {
				t.Fatalf("want %q, got:\n%s", c.want, got)
			}
			if c.want == "" {
				if s := inv.Teams["chat-core"].GitHubSlug(inv.Policy.GitHub.Org); s != c.slug {
					t.Fatalf("slug %q, want %q", s, c.slug)
				}
			}
		})
	}
}

func TestAlertChannelDeprecated(t *testing.T) {
	inv, err := Load(withKinds(t, "  batch: {ttl: 30d, alert_channel: \"#team-notifications\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("problems %v", ps)
	}
	ws := inv.Warnings()
	if len(ws) != 1 || !strings.Contains(ws[0].String(), "kinds.batch.alert_channel: deprecated") {
		t.Fatalf("warnings %v", ws)
	}
}

const providersMap = `providers:
  openrouter:
    management_key: kv/orkeys/providers/openrouter
  deepinfra:
    management_key: kv/orkeys/providers/deepinfra
`

func withProviders(t *testing.T, providers string) string {
	t.Helper()
	root := copyRepo(t)
	p := filepath.Join(root, "policy.yaml")
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), providersMap) {
		t.Fatal("testdata policy.yaml: providers block not found")
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), providersMap, providers, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestProvidersList(t *testing.T) {
	root := withProviders(t, `providers:
  - name: openrouter
    management_key: kv/orkeys/providers/openrouter
  - name: openrouter-private
    kind: openrouter
    management_key: kv/orkeys/providers/openrouter-private
    workspace: ws-private
  - name: deepinfra
    management_key: kv/orkeys/providers/deepinfra
`)
	key := `name: prod-chat-core-private
kind: production
provider: openrouter-private
env: prod
description: Private workspace.
budget: {reset: daily, limit: 10}
ttl: 30d
secret: {path: kv/llm/private}
`
	_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-private.yaml"), []byte(key), 0o644)
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) > 0 {
		t.Fatalf("problems: %v", ps)
	}
	pc := inv.Policy.Providers["openrouter-private"]
	if pc.Kind != "openrouter" || pc.Workspace != "ws-private" || inv.Policy.ProviderKind("deepinfra") != "deepinfra" {
		t.Fatalf("providers: %+v", inv.Policy.Providers)
	}

	// The caps come from the kind: deepinfra-kind providers allow only monthly limits.
	root = withProviders(t, "providers:\n  - {name: di-batch, kind: deepinfra}\n  - {name: openrouter}\n  - {name: deepinfra}\n")
	_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-private.yaml"),
		[]byte(strings.Replace(key, "openrouter-private", "di-batch", 1)), 0o644)
	if inv, err = Load(root); err != nil {
		t.Fatal(err)
	}
	if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, "di-batch supports only monthly limits") {
		t.Fatalf("want monthly-only problem, got %s", ps)
	}
}

func TestProvidersProblems(t *testing.T) {
	cases := map[string]struct{ providers, loadErr, problem string }{
		"no name":        {"providers:\n  - {kind: openrouter}\n", "name is required", ""},
		"duplicate":      {"providers:\n  - {name: openrouter}\n  - {name: openrouter}\n", `duplicate name "openrouter"`, ""},
		"unknown field":  {"providers:\n  - {name: openrouter, mgmt_key: x}\n", "field mgmt_key not found", ""},
		"map name":       {"providers:\n  openrouter: {name: other}\n", "differs from the key", ""},
		"unknown kind":   {"providers:\n  - {name: openrouter}\n  - {name: deepinfra}\n  - {name: llm, kind: mistral}\n", "", `providers.llm: unknown kind "mistral"`},
		"bad name":       {"providers:\n  - {name: openrouter}\n  - {name: deepinfra}\n  - {name: Or_2, kind: openrouter}\n", "", "providers.Or_2: name must match"},
		"unknown option": {"providers:\n  - {name: openrouter, options: {project: x}}\n  - {name: deepinfra}\n", "", "providers.openrouter.options.project: unknown option for openrouter (known: report_unmanaged, ignore_disabled, ignore_unmanaged, track_only)"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			inv, err := Load(withProviders(t, c.providers))
			if c.loadErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.loadErr) {
					t.Fatalf("want load error %q, got %v", c.loadErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, c.problem) {
				t.Fatalf("want %q in %s", c.problem, ps)
			}
		})
	}
}

func TestParsePolicyIgnoresUnknownFields(t *testing.T) {
	data := []byte(`state: vault://kv/orkeys/state
future_field: x
providers:
  - name: openrouter
    management_key: kv/orkeys/providers/openrouter
    future_provider_field: y
    options:
      ignore_unmanaged: [k1]
`)
	p, err := ParsePolicy(data)
	if err != nil {
		t.Fatal(err)
	}
	if p.State != "vault://kv/orkeys/state" || p.Secrets != "vault" || p.Providers["openrouter"].ManagementKey != "kv/orkeys/providers/openrouter" {
		t.Fatalf("policy: %+v", p)
	}
	if !p.IgnoresUnmanaged("openrouter", provider.Key{ID: "k1"}) {
		t.Fatal("ignore_unmanaged not read")
	}

	path := filepath.Join(t.TempDir(), "policy.yaml")
	_ = os.WriteFile(path, data, 0o644)
	if _, err := LoadPolicy(path); err == nil || !strings.Contains(err.Error(), "future_provider_field") {
		t.Fatalf("LoadPolicy must reject unknown fields, got %v", err)
	}
}

func TestSecretList(t *testing.T) {
	root := copyRepo(t)
	f := filepath.Join(root, "teams/chat-core/prod-chat-core-dialog.yaml")
	b, _ := os.ReadFile(f)
	body := strings.Replace(string(b), "secret:\n  path: kv/llm/prod/chat-core/dialog\n",
		"secret:\n  - path: kv/llm/prod/chat-core/dialog\n  - path: kv/llm/staging/chat-core/dialog\n    field: OR_KEY\n", 1)
	_ = os.WriteFile(f, []byte(body), 0o644)
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	got := inv.Key("prod-chat-core-dialog").SecretTargets()
	want := []Secret{{"kv/llm/prod/chat-core/dialog", "api_key"}, {"kv/llm/staging/chat-core/dialog", "OR_KEY"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("targets: %v", got)
	}

	_ = os.WriteFile(f, []byte(strings.Replace(body, "field: OR_KEY", "feild: OR_KEY", 1)), 0o644)
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "feild") {
		t.Fatalf("want unknown field error, got %v", err)
	}
}

func TestGitHubWorkflowSameFileOtherInputs(t *testing.T) {
	root := copyRepo(t)
	body := `
name: prod-chat-core-c
kind: production
provider: openrouter
env: prod
service: c
description: d
budget: {limit: 10}
ttl: 30d
secret: {path: kv/llm/c}
consumers:
  - type: github
    repo: a/b
    name: X
    workflows:
      - {workflow: deploy.yml, inputs: {env: prod}}
      - {workflow: deploy.yml, inputs: {env: staging}}
      - {workflow: deploy.yml, ref: release, inputs: {env: prod}}
      - {workflow: deploy.yml}
`
	_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-c.yaml"), []byte(body), 0o644)
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	runs := inv.Key("prod-chat-core-c").Consumers[0].Spec.(*GitHubConsumer).Runs()
	if len(runs) != 4 || runs[0].Inputs["env"] != "prod" || runs[1].Inputs["env"] != "staging" || runs[2].Ref != "release" {
		t.Fatalf("runs: %+v", runs)
	}
}

func TestTrackOnly(t *testing.T) {
	root := copyRepo(t)
	pp := filepath.Join(root, "policy.yaml")
	pb, _ := os.ReadFile(pp)
	const diLine = "    management_key: kv/orkeys/providers/deepinfra\n"
	_ = os.WriteFile(pp, []byte(strings.Replace(string(pb), diLine, diLine+"    options: {track_only: true}\n", 1)), 0o644)
	ep := filepath.Join(root, "teams/chat-core/staging-chat-core-evals.yaml")
	eb, _ := os.ReadFile(ep)
	_ = os.WriteFile(ep, append(eb, "track_only: false\n"...), 0o644)
	key := `
name: prod-chat-core-%s
kind: production
provider: %s
env: prod
description: legacy service
import: {id: %s, name: old}
%s`
	write := func(name, prov, extra string) {
		_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-"+name+".yaml"), []byte(fmt.Sprintf(key, name, prov, name, extra)), 0o644)
	}
	write("tracked", "deepinfra", "")
	write("manual", "openrouter", "track_only: true")
	write("managed", "deepinfra", "track_only: false\nsecret: {path: kv/llm/managed}")
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	for name, want := range map[string]bool{"prod-chat-core-tracked": true, "prod-chat-core-manual": true,
		"prod-chat-core-managed": false, "prod-chat-core-dialog": false, "staging-chat-core-evals": false} {
		if got := inv.Key(name).TrackOnly(); got != want {
			t.Errorf("%s: TrackOnly %v, want %v", name, got, want)
		}
	}
	if _, err := Load(withKinds(t, "  legacy: {ttl: 30d, track_only: true}\n")); err == nil {
		t.Error("track_only on a kind must fail the load")
	}

	for extra, want := range map[string]string{
		"secret: {path: kv/llm/x}": "secret: not allowed with track_only: true",
		"disabled: true":           "disabled: not allowed with track_only: true",
		"budget: {reset: weekly}":  "budget.reset: track_only: true allows only monthly",
		"consumers: [{type: direct, cluster: prod-eu, namespace: chat, restart: [deployment/x]}]": "consumers: not allowed with track_only: true",
	} {
		write("tracked", "deepinfra", extra)
		inv, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, want) {
			t.Errorf("%s: want %q in %s", extra, want, ps)
		}
	}
	_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-tracked.yaml"),
		[]byte("name: prod-chat-core-tracked\nkind: production\nprovider: deepinfra\nenv: prod\ndescription: d\n"), 0o644)
	inv, err = Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, "import: required with track_only: true") || strings.Contains(ps, "secret.path: required") {
		t.Errorf("no import: %s", ps)
	}
}

func TestUnmanagedOptions(t *testing.T) {
	root := copyRepo(t)
	p := filepath.Join(root, "policy.yaml")
	base, _ := os.ReadFile(p)
	const orLine = "    management_key: kv/orkeys/providers/openrouter\n"
	write := func(extra, orOptions string) {
		t.Helper()
		b := strings.Replace(string(base), orLine, orLine+orOptions, 1) + extra
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	load := func(extra, orOptions string) *Policy {
		t.Helper()
		write(extra, orOptions)
		inv, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		return &inv.Policy
	}
	off, on, t1 := provider.Key{ID: "a", Disabled: true}, provider.Key{ID: "a"}, provider.Key{ID: "t1"}

	pol := load("", "")
	if !pol.ReportUnmanaged("openrouter") || !pol.IgnoresUnmanaged("openrouter", off) || pol.IgnoresUnmanaged("openrouter", on) {
		t.Fatal("defaults: report all active keys, ignore disabled keys")
	}
	if pol = load("track_disabled: true\n", ""); pol.IgnoresUnmanaged("openrouter", off) {
		t.Fatal("track_disabled true: report disabled keys")
	}
	pol = load("track_disabled: true\n", "    options: {report_unmanaged: false, ignore_disabled: true, ignore_unmanaged: [t1]}\n")
	if pol.ReportUnmanaged("openrouter") || !pol.ReportUnmanaged("deepinfra") ||
		!pol.IgnoresUnmanaged("openrouter", off) || pol.IgnoresUnmanaged("deepinfra", off) ||
		!pol.IgnoresUnmanaged("openrouter", t1) || pol.IgnoresUnmanaged("deepinfra", t1) {
		t.Fatalf("per provider settings: %+v", pol.Providers["openrouter"].Options)
	}

	write("", "    options:\n      ignore_unmanaged: [a, a, \"\"]\n      region: eu\n")
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(inv.Validate())
	for _, want := range []string{
		"providers.openrouter.options.ignore_unmanaged: key id a is listed twice",
		"providers.openrouter.options.ignore_unmanaged[2]: empty key id",
		"providers.openrouter.options.region: unknown option for openrouter (known: report_unmanaged, ignore_disabled, ignore_unmanaged, track_only)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in %s", want, got)
		}
	}
	for _, bad := range []string{"    options: {ignore_unmanaged: a}\n", "    options: {report_unmanaged: maybe}\n", "    options: {region: [eu]}\n"} {
		write("", bad)
		if _, err := Load(root); err == nil {
			t.Errorf("%s: want a load error", strings.TrimSpace(bad))
		}
	}
}

const voidProviders = providersMap + `  tts:
    kind: void
    options: {console: https://vendor.example/keys}
`

func TestVoidKey(t *testing.T) {
	root := withProviders(t, voidProviders)
	key := `name: prod-chat-core-tts
kind: production
provider: tts
env: prod
description: TTS for the voice gateway.
%s`
	write := func(extra string) *Inventory {
		t.Helper()
		_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-tts.yaml"), []byte(fmt.Sprintf(key, extra)), 0o644)
		inv, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		return inv
	}

	inv := write("")
	if ps := inv.Validate(); len(ps) != 0 {
		t.Fatalf("a void key without secret: %v", ps)
	}
	k := inv.Key("prod-chat-core-tts")
	if k.Budget != (Budget{}) || k.TTL.Duration != 90*24*time.Hour || !inv.Policy.Manual("tts") || inv.Policy.Manual("openrouter") {
		t.Fatalf("defaults: budget %+v, ttl %s", k.Budget, k.TTL.Duration)
	}
	ok := "secret: {path: kv/llm/tts}\ndisabled: true\nconsumers: [{type: direct, cluster: prod-eu, namespace: chat, restart: [deployment/x]}]\n"
	if ps := write(ok).Validate(); len(ps) != 0 {
		t.Fatalf("a void key with secret and consumers: %v", ps)
	}

	for extra, want := range map[string]string{
		"budget: {limit: 10}":      "budget: not allowed for void provider tts",
		"import: {id: x, name: y}": "import: not allowed for void provider tts",
		"track_only: true":         "track_only: not allowed for void provider tts",
		"scopes: [read]":           "scopes: tts keys have no scopes",
		"issued: 2999-01-01":       "issued: 2999-01-01 is in the future",
		"consumers: [{type: direct, cluster: prod-eu, namespace: chat, restart: [deployment/x]}]": "consumers: need secret",
	} {
		if ps := fmt.Sprint(write(extra).Validate()); !strings.Contains(ps, want) {
			t.Errorf("%s: want %q in %s", extra, want, ps)
		}
	}
}

func TestIssued(t *testing.T) {
	root := withProviders(t, voidProviders)
	write := func(prov, issued string) (*Inventory, error) {
		body := "name: prod-chat-core-x\nkind: production\nprovider: " + prov + "\nenv: prod\ndescription: d\n" +
			"secret: {path: kv/llm/x}\nissued: " + issued + "\n"
		_ = os.WriteFile(filepath.Join(root, "teams/chat-core/prod-chat-core-x.yaml"), []byte(body), 0o644)
		return Load(root)
	}
	inv, err := write("tts", "2026-09-01")
	if err != nil {
		t.Fatal(err)
	}
	if k := inv.Key("prod-chat-core-x"); k.Issued.String() != "2026-09-01" || len(inv.Validate()) != 0 {
		t.Fatalf("issued %q, problems %v", k.Issued, inv.Validate())
	}
	if inv, err = write("openrouter", "2026-09-01"); err != nil {
		t.Fatal(err)
	}
	if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, "issued: only for keys that a person makes") {
		t.Errorf("issued on an openrouter key: %s", ps)
	}
	for _, bad := range []string{"2026-9-1", "yesterday", "[2026-09-01]"} {
		if _, err := write("tts", bad); err == nil || !strings.Contains(err.Error(), "want a date YYYY-MM-DD") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestVoidProviderProblems(t *testing.T) {
	for providers, want := range map[string]string{
		providersMap + "  tts: {kind: void, management_key: kv/x}\n":        "providers.tts: management_key, workspace and base_url are not used by void providers",
		providersMap + "  tts: {kind: void, options: {track_only: true}}\n": "providers.tts.options.track_only: not allowed for void providers",
		providersMap + "  tts: {kind: void, options: {project: p}}\n":       "providers.tts.options.project: unknown option for void",
	} {
		inv, err := Load(withProviders(t, providers))
		if err != nil {
			t.Fatal(err)
		}
		if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, want) {
			t.Errorf("want %q in %s", want, ps)
		}
	}
	root := withProviders(t, voidProviders)
	p := filepath.Join(root, "policy.yaml")
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(strings.Replace(string(b), "providers: [openrouter, deepinfra]", "providers: [openrouter, tts]", 1)), 0o644)
	inv, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if ps := fmt.Sprint(inv.Validate()); !strings.Contains(ps, "kinds.personal.providers: a person makes the keys of tts at the vendor") {
		t.Errorf("request kind with a void provider: %s", ps)
	}
}

func TestRequested(t *testing.T) {
	inv, err := Load(withKinds(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind, owner string
		want        bool
	}{
		{"personal", "jdoe", true},
		{"personal", "", false},
		{"production", "", false},
		{"gone", "jdoe", true},
		{"gone", "", false},
	} {
		if got := inv.Policy.Requested(c.kind, c.owner); got != c.want {
			t.Errorf("Requested(%q, %q) = %v", c.kind, c.owner, got)
		}
	}
}
