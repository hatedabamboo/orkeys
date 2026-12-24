package engine

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/hatedabamboo/orkeys/internal/manifest"
	"github.com/hatedabamboo/orkeys/internal/provider"
)

// Candidate is a provider key without a manifest, as input for a manifest with an import block.
type Candidate struct {
	Provider string        `json:"provider"`
	Key      *provider.Key `json:"key"`
	// ByHand: a person makes the keys of the provider. A managed manifest then has no import block: orkeys reads
	// the key ID from the value in the secret.
	ByHand bool `json:"by_hand,omitempty"`
	// Name, Team, Env and Kind are manifest fields that the provider key name and policy.yaml give. Empty when
	// they do not give one value.
	Name string `json:"name,omitempty"`
	Team string `json:"team,omitempty"`
	Env  string `json:"env,omitempty"`
	Kind string `json:"kind,omitempty"`
	// ScopesError says why the scopes of the key are not allowed in a manifest.
	ScopesError string `json:"scopes_error,omitempty"`
}

// Import returns the provider keys that no manifest and no state names.
func (e *Engine) Import(ctx context.Context) ([]Candidate, error) {
	plan, lists, err := e.plan(ctx)
	if err != nil {
		return nil, err
	}
	out := []Candidate{}
	for _, fk := range plan.Unmanaged {
		if k := provider.Find(lists[fk.Provider], fk.ID); k != nil {
			c := Candidate{Provider: fk.Provider, Key: k, ByHand: e.byHand(fk.Provider)}
			e.suggest(&c)
			out = append(out, c)
		}
	}
	// Two keys with one name, for example an old key after a rotation, must not get the same manifest.
	names := map[string]int{}
	for _, c := range out {
		names[c.Name]++
	}
	for i := range out {
		if names[out[i].Name] > 1 {
			out[i].Name, out[i].Team, out[i].Env = "", "", ""
		}
	}
	return out, nil
}

// suggest fills the manifest fields of c that policy.yaml gives.
func (e *Engine) suggest(c *Candidate) {
	pol := e.Inv.Policy
	c.Name, c.Team, c.Env = e.suggestName(undated(c.Key.Name))
	var kinds []string
	for name, kp := range pol.Kinds {
		if kp.Source != manifest.SourceRequest && kp.AllowsProvider(c.Provider) {
			kinds = append(kinds, name)
		}
	}
	if len(kinds) == 1 {
		c.Kind = kinds[0]
	}
	if info, ok := provider.Lookup(pol.ProviderKind(c.Provider)); ok && len(c.Key.Scopes) > 0 && info.CheckScopes != nil {
		if err := info.CheckScopes(c.Key.Scopes); err != nil {
			c.ScopesError = err.Error()
		}
	}
}

// suggestName returns name as a manifest name, with the team and env of its name_prefix. The longest prefix wins:
// prod-chat-core-x is a key of team chat-core, not of team chat. An empty field has no single value.
func (e *Engine) suggestName(name string) (string, string, string) {
	pol := e.Inv.Policy
	naming, err := regexp.Compile(pol.Naming)
	if err != nil || !naming.MatchString(name) || e.Inv.Key(name) != nil {
		return "", "", ""
	}
	for kind, kp := range pol.Kinds {
		// A manifest name must not look like the name of a requested key.
		if kp.Source == manifest.SourceRequest && strings.HasPrefix(name, kind+"-") {
			return "", "", ""
		}
	}
	type match struct{ team, env string }
	var best []match
	longest := -1
	for team := range e.Inv.Teams {
		for _, env := range pol.Envs {
			p := pol.NamePrefixFor(env, team)
			if !strings.HasPrefix(name, p) || len(name) == len(p) || len(p) < longest {
				continue
			}
			if len(p) > longest {
				best, longest = nil, len(p)
			}
			best = append(best, match{team, env})
		}
	}
	if len(best) == 0 {
		return "", "", ""
	}
	team, env := best[0].team, best[0].env
	for _, m := range best[1:] {
		if m.team != team {
			team = ""
		}
		if m.env != env {
			env = ""
		}
	}
	return name, team, env
}

// undated returns name without the date suffix of provider.DatedName. orkeys gives that suffix to the keys it makes.
func undated(name string) string {
	n := len(name) - provider.DatedNameSuffixLen
	if n <= 0 || name[n] != '.' {
		return name
	}
	if _, err := time.Parse("20060102", name[n+1:]); err != nil {
		return name
	}
	return name[:n]
}
