package provider

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/hatedabamboo/orkeys/internal/deepinfra"
	"github.com/hatedabamboo/orkeys/internal/httpx"
)

var defaultDeepInfraScopes = []string{"inference"}

type deepInfra struct {
	c      *deepinfra.Client
	selfID string
}

func newDeepInfra(c Config) *deepInfra {
	return &deepInfra{c: deepinfra.New(c.BaseURL, c.Key, c.Timeout), selfID: c.SelfID}
}

func (d *deepInfra) Name() string   { return "deepinfra" }
func (d *deepInfra) SelfID() string { return d.selfID }

// DeepInfra sets limits and disables tokens only with a dashboard login. List reports both, so a limit or a disable
// made in the dashboard shows in plan and in the exporter.
var deepInfraCaps = Caps{Scopes: true}

func (d *deepInfra) Caps() Caps { return deepInfraCaps }

func (d *deepInfra) List(ctx context.Context) ([]Key, error) {
	limits, err := d.c.KeyLimits(ctx)
	if err != nil {
		return nil, fmt.Errorf("key limits: %w", err)
	}
	tokens, err := d.c.ListTokens(ctx)
	if deepinfra.IsForbidden(err) {
		tokens = deepinfra.TokensFromLimits(limits)
	} else if err != nil {
		return nil, err
	}
	byID := make(map[string]deepinfra.KeyLimit, len(limits))
	for _, l := range limits {
		byID[l.TokenID] = l
	}
	out := make([]Key, 0, len(tokens))
	for _, t := range tokens {
		k := Key{ID: t.TokenID, Name: t.Name, Disabled: t.Disabled, Scopes: t.Scopes}
		if t.CreatedAt > 0 {
			k.CreatedAt = t.Created()
		}
		if l, ok := byID[t.TokenID]; ok {
			k.LimitUSD = l.Limit
			k.SpendMonthUSD = l.Spend
			k.UsageUSD = l.Spend
			// A limit of 0 refuses all requests.
			k.Disabled = k.Disabled || l.Limit != nil && *l.Limit == 0
			if l.Limit != nil {
				k.LimitReset = "monthly"
			}
		}
		out = append(out, k)
	}
	return out, nil
}

// Create makes a token without a limit. The budget is only a metric: DeepInfra refuses limit changes from API keys.
func (d *deepInfra) Create(ctx context.Context, s Spec) (Key, string, error) {
	scopes := s.Scopes
	if len(scopes) == 0 {
		scopes = defaultDeepInfraScopes
	}
	t, err := d.c.CreateToken(ctx, s.Name, scopes)
	if err != nil {
		return Key{}, "", err
	}
	return Key{ID: t.TokenID, Name: t.Name, CreatedAt: t.Created()}, t.Secret, nil
}

// checkDeepInfraScopes refuses unrestricted and account_api_key. An unrestricted key has every non-sensitive scope,
// also scopes that DeepInfra adds later. An account_api_key key manages keys, and no API key can grant it.
func checkDeepInfraScopes(scopes []string) error {
	for _, s := range []string{"unrestricted", "account_api_key"} {
		if slices.Contains(scopes, s) {
			return fmt.Errorf("%s is not allowed", s)
		}
	}
	return nil
}

func (d *deepInfra) Delete(ctx context.Context, id string) error {
	err := d.c.DeleteToken(ctx, id)
	if httpx.StatusOf(err) == http.StatusNotFound {
		return nil
	}
	return err
}
