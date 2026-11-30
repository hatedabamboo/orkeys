package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/hatedabamboo/orkeys/internal/gemini"
	"github.com/hatedabamboo/orkeys/internal/httpx"
)

// OptProject is the option of gemini with the Google Cloud project (ID or number) that holds the keys.
// service_account (OptServiceAccount) binds each new key to that service account.
const OptProject = "project"

var geminiOptions = []string{OptProject, OptServiceAccount}

// Google has no per-key limit, no per-key spend, no expiry and no disabled flag for API keys. Spend caps and rate
// limits apply to the whole project. So the adapter is not a Limiter or a Disabler, and a budget is only a metric.
// LimitReset is true so that a kind with a daily or weekly budget can allow gemini too: no period is enforced.
// The last use comes from Cloud Monitoring in 5-minute buckets (see gemini.Client.LastUse).
var geminiCaps = Caps{LimitReset: true, LastUsed: true, LastUsedExact: true, MaxName: gemini.MaxDisplayName}

type geminiAI struct {
	c              *gemini.Client
	selfID         string
	serviceAccount string
	cfgErr         error
	now            func() time.Time
}

// newGemini returns the adapter. c.Key is a service account key file (JSON). Without it, the adapter uses
// Application Default Credentials.
func newGemini(c Config) *geminiAI {
	project := c.Options[OptProject]
	if project == "" {
		project = c.Workspace
	}
	g := &geminiAI{c: gemini.New(c.BaseURL, project, c.Key, c.Timeout), selfID: c.SelfID,
		serviceAccount: c.Options[OptServiceAccount], now: time.Now}
	if project == "" {
		g.cfgErr = fmt.Errorf("gemini: option %s (or workspace) is not set", OptProject)
	}
	return g
}

func (g *geminiAI) Name() string   { return "gemini" }
func (g *geminiAI) SelfID() string { return g.selfID }
func (g *geminiAI) Caps() Caps     { return geminiCaps }

// List returns the keys of the project that can call the Gemini API. Keys of other APIs in the same project are
// not listed, so they never show as unmanaged.
func (g *geminiAI) List(ctx context.Context) ([]Key, error) {
	if g.cfgErr != nil {
		return nil, g.cfgErr
	}
	keys, err := g.c.ListKeys(ctx)
	if err != nil {
		return nil, err
	}
	used, err := g.c.LastUse(ctx, g.now())
	if err != nil {
		return nil, fmt.Errorf("last use from cloud monitoring (needs monitoring.timeSeries.list, for example roles/monitoring.viewer): %w", err)
	}
	matched := map[string]bool{}
	out := make([]Key, 0, len(keys))
	for _, k := range keys {
		if !k.Gemini() || k.DeleteTime != "" {
			continue
		}
		pk := Key{ID: k.ID(), Name: k.DisplayName, CreatedAt: k.Created()}
		if t, ok := used[k.CredentialID()]; ok && k.UID != "" {
			pk.LastUsedAt = &t
			matched[k.CredentialID()] = true
		}
		out = append(out, pk)
	}
	// Keys of other APIs, deleted keys (apikey:UNKNOWN) and OAuth clients also have requests.
	for cred, t := range used {
		if !matched[cred] {
			slog.DebugContext(ctx, "gemini: cloud monitoring credential matches no listed key", "credential_id", cred, "last_use", t)
		}
	}
	return out, nil
}

// Create makes a key that can call only the Gemini API. orkeys picks the key ID, so it can delete a key whose
// create did not finish.
func (g *geminiAI) Create(ctx context.Context, s Spec) (Key, string, error) {
	if g.cfgErr != nil {
		return Key{}, "", g.cfgErr
	}
	if s.ExpiresAt != nil {
		return Key{}, "", errors.New("expiry: gemini keys have no expiry; orkeys rotates them at ttl")
	}
	if len(s.Scopes) > 0 {
		return Key{}, "", errors.New("scopes: gemini keys have no scopes; orkeys restricts each key to the Gemini API")
	}
	if n := utf8.RuneCountInString(s.Name); n > gemini.MaxDisplayName {
		return Key{}, "", fmt.Errorf("name %q: %d characters; gemini allows at most %d", s.Name, n, gemini.MaxDisplayName)
	}
	id, err := gemini.NewKeyID()
	if err != nil {
		return Key{}, "", fmt.Errorf("key id: %w", err)
	}
	k, err := g.c.CreateKey(ctx, id, gemini.Key{
		DisplayName:         s.Name,
		Restrictions:        &gemini.Restrictions{APITargets: []gemini.APITarget{{Service: gemini.Service}}},
		ServiceAccountEmail: g.serviceAccount,
	})
	if err != nil {
		// A 4xx answer to the create request means that Google made no key.
		if st := httpx.StatusOf(err); st >= 400 && st < 500 {
			return Key{}, "", err
		}
		return g.undo(ctx, id, fmt.Errorf("create key: %w", err))
	}
	value := k.KeyString
	if value == "" {
		if value, err = g.c.KeyString(ctx, id); err != nil {
			return g.undo(ctx, id, fmt.Errorf("read key string: %w", err))
		}
		if value == "" {
			return g.undo(ctx, id, errors.New("read key string: empty"))
		}
	}
	name := k.DisplayName
	if name == "" {
		name = s.Name
	}
	created := k.Created()
	if created.IsZero() {
		created = g.now().UTC()
	}
	return Key{ID: id, Name: name, CreatedAt: created}, value, nil
}

// undo deletes a key whose create failed. A key that does not exist is not an error.
func (g *geminiAI) undo(ctx context.Context, id string, err error) (Key, string, error) {
	dctx, cancel := detached(ctx)
	defer cancel()
	if derr := g.c.DeleteKey(dctx, id); derr != nil && !gemini.IsNotFound(derr) {
		return Key{}, "", fmt.Errorf("%w; delete of key %s also failed: %w", err, id, derr)
	}
	return Key{}, "", fmt.Errorf("%w (key %s deleted)", err, id)
}

// Delete deletes the key. Google keeps a deleted key for 30 days, and a person can undelete it in that time.
// It refuses a key that cannot call the Gemini API: the project can hold keys of other APIs.
func (g *geminiAI) Delete(ctx context.Context, id string) error {
	if g.cfgErr != nil {
		return g.cfgErr
	}
	k, err := g.c.GetKey(ctx, id)
	if gemini.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// A DELETE of a deleted key returns a done operation with the whole key, also its value. Do not send it.
	if k.DeleteTime != "" {
		return nil
	}
	if !k.Gemini() {
		return fmt.Errorf("key %s: %w; orkeys does not delete it", id, gemini.ErrNotGemini)
	}
	if err := g.c.DeleteKey(ctx, id); err != nil && !gemini.IsNotFound(err) {
		return err
	}
	return nil
}
