// Package deepinfra is a client for the DeepInfra API token and key limit endpoints.
package deepinfra

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hatedabamboo/orkeys/internal/httpx"
)

// DefaultBaseURL is the DeepInfra API.
const DefaultBaseURL = "https://api.deepinfra.com"

// Token is one API token. The API never returns its secret after create.
type Token struct {
	TokenID    string   `json:"token_id"`
	Name       string   `json:"name"`
	CreatedAt  int64    `json:"created_at"`
	Prefix     string   `json:"prefix"`
	Fragment   string   `json:"fragment"`
	Scopes     []string `json:"scopes"`
	AllowedIPs []string `json:"allowed_ips"`
	// Disabled is read only. The account or DeepInfra disables a token in the dashboard. No API enables it.
	Disabled     bool          `json:"disabled"`
	StatusEvents []StatusEvent `json:"status_events,omitempty"`
}

// StatusEvent is one disable or enable of a token.
type StatusEvent struct {
	Action string `json:"action"`
	At     int64  `json:"at"`
	// By is "account" or "deepinfra".
	By     string `json:"by"`
	Reason string `json:"reason,omitempty"`
}

// Created returns the creation time in UTC.
func (t Token) Created() time.Time { return time.Unix(t.CreatedAt, 0).UTC() }

// CreatedToken is a new token with its secret.
type CreatedToken struct {
	Token
	Secret string `json:"token"`
}

// KeyLimit is the monthly limit and the spend this month of one token.
type KeyLimit struct {
	TokenID string   `json:"token_id"`
	Name    string   `json:"name"`
	Limit   *float64 `json:"limit"`
	Spend   *float64 `json:"spend"`
}

// Scope is one scope that a token can have.
type Scope struct {
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
	// IsSensitive: no API key can grant the scope.
	IsSensitive bool `json:"is_sensitive"`
}

// Client calls the DeepInfra API with one API key.
type Client struct {
	base  string
	token string
	http  *http.Client
}

// New returns a client. An empty base is DefaultBaseURL.
func New(base, token string, timeout time.Duration) *Client {
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: timeout}}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	return httpx.Do(ctx, c.http, httpx.Request{
		Method: method,
		URL:    c.base + path,
		Header: http.Header{"Authorization": {"Bearer " + c.token}},
		In:     in,
		Out:    out,
	})
}

// IsForbidden reports a 401 or 403: the key does not have the scope, or the endpoint needs a dashboard login.
func IsForbidden(err error) bool {
	s := httpx.StatusOf(err)
	return s == http.StatusUnauthorized || s == http.StatusForbidden
}

// TokensFromLimits builds a token list from key limits, for keys without the account_api_key:read scope.
// Scopes, creation times and the disabled flag are unknown.
func TokensFromLimits(limits []KeyLimit) []Token {
	out := make([]Token, 0, len(limits))
	for _, l := range limits {
		out = append(out, Token{TokenID: l.TokenID, Name: l.Name})
	}
	return out
}

// ListTokens returns all tokens of the account. It needs the account_api_key:read scope.
func (c *Client) ListTokens(ctx context.Context) ([]Token, error) {
	var out []Token
	return out, c.do(ctx, http.MethodGet, "/v1/api-tokens", nil, &out)
}

// CreateToken makes a token. It needs the account_api_key scope. DeepInfra allows two tokens with one name.
func (c *Client) CreateToken(ctx context.Context, name string, scopes []string) (*CreatedToken, error) {
	in := map[string]any{"name": name, "scopes": scopes}
	var out CreatedToken
	if err := c.do(ctx, http.MethodPost, "/v1/api-tokens", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteToken revokes a token. It needs the account_api_key scope. A missing token gives 404.
func (c *Client) DeleteToken(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/api-tokens/id/"+url.PathEscape(id), nil, nil)
}

// UpdateScopes replaces the scopes of a token. It needs the account_api_key scope. An API key cannot grant a
// sensitive scope that the token does not have.
func (c *Client) UpdateScopes(ctx context.Context, id string, scopes []string) (*Token, error) {
	var out Token
	if err := c.do(ctx, http.MethodPatch, "/v1/api-tokens/id/"+url.PathEscape(id), map[string]any{"scopes": scopes}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// KeyLimits returns the limit and spend of all tokens. It needs the billing:read scope. DeepInfra sets limits only
// with a dashboard login: POST to this path refuses API keys with 403.
func (c *Client) KeyLimits(ctx context.Context) ([]KeyLimit, error) {
	var out []KeyLimit
	return out, c.do(ctx, http.MethodGet, "/payment/key-limits", nil, &out)
}

// Scopes lists the scopes that a token can have. DeepInfra refuses it to API keys with 401: use KnownScopes.
func (c *Client) Scopes(ctx context.Context) ([]Scope, error) {
	var out []Scope
	return out, c.do(ctx, http.MethodGet, "/v1/api-tokens/scopes", nil, &out)
}

// KnownScopes are the scopes of the DeepInfra API schema. A scope x also grants x:read.
var KnownScopes = []Scope{
	{Name: "inference", IsDefault: true},
	{Name: "models:read", IsDefault: true},
	{Name: "models"},
	{Name: "account:read", IsDefault: true},
	{Name: "lora:read"},
	{Name: "lora"},
	{Name: "voice:read", IsDefault: true},
	{Name: "voice"},
	{Name: "account_scoped_jwt:read"},
	{Name: "account_scoped_jwt"},
	{Name: "batch"},
	{Name: "compute:sandbox"},
	{Name: "compute:agents"},
	{Name: "billing:read"},
	{Name: "metrics"},
	{Name: "account_api_key:read"},
	{Name: "account_api_key", IsSensitive: true},
	{Name: "unrestricted"},
}
