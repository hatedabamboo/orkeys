// Package gemini is a client for the Gemini API keys of one Google Cloud project: the API Keys API for the keys,
// and Cloud Monitoring for the last use of each key.
package gemini

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/hatedabamboo/orkeys/internal/httpx"
)

const (
	// DefaultKeysURL is the API Keys API base URL.
	DefaultKeysURL = "https://apikeys.googleapis.com"
	// DefaultMonitoringURL is the Cloud Monitoring API base URL.
	DefaultMonitoringURL = "https://monitoring.googleapis.com"
	// Service is the Gemini API. orkeys restricts each key to it and manages only keys that it allows.
	Service = "generativelanguage.googleapis.com"
	// Scope is the OAuth scope of the management credential. The API Keys API accepts no narrower scope for writes.
	Scope = "https://www.googleapis.com/auth/cloud-platform"
	// MaxDisplayName is the longest display name of a key.
	MaxDisplayName = 63
)

// Operations of the API Keys API usually finish at once. These values bound the wait.
var (
	opTimeout   = 2 * time.Minute
	opPollFirst = 250 * time.Millisecond
	opPollMax   = 4 * time.Second
)

// Key is an API key. The list never returns its key string.
type Key struct {
	// Name is the resource name: projects/<number>/locations/global/keys/<key id>.
	Name                string        `json:"name,omitempty"`
	UID                 string        `json:"uid,omitempty"`
	DisplayName         string        `json:"displayName,omitempty"`
	KeyString           string        `json:"keyString,omitempty"`
	CreateTime          string        `json:"createTime,omitempty"`
	DeleteTime          string        `json:"deleteTime,omitempty"`
	Restrictions        *Restrictions `json:"restrictions,omitempty"`
	ServiceAccountEmail string        `json:"serviceAccountEmail,omitempty"`
}

// Restrictions limit the APIs that a key can call.
type Restrictions struct {
	APITargets []APITarget `json:"apiTargets,omitempty"`
}

// APITarget is one API that a key can call. An empty Methods allows all methods.
type APITarget struct {
	Service string   `json:"service"`
	Methods []string `json:"methods,omitempty"`
}

// ID returns the key ID: the last part of the resource name.
func (k Key) ID() string {
	return k.Name[strings.LastIndex(k.Name, "/")+1:]
}

// Created returns the creation time, or zero when it cannot be parsed.
func (k Key) Created() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, k.CreateTime)
	return t.UTC()
}

// CredentialID returns the value of the credential_id label of the key in Cloud Monitoring: apikey:<uid>. The
// label does not use the key ID. Requests that Cloud Monitoring cannot link to a key have apikey:UNKNOWN.
func (k Key) CredentialID() string { return "apikey:" + k.UID }

// Gemini reports whether the key can call the Gemini API. A key without API restrictions can call all APIs, but
// the Gemini API rejects unrestricted keys, so it does not count.
func (k Key) Gemini() bool {
	if k.Restrictions == nil {
		return false
	}
	for _, t := range k.Restrictions.APITargets {
		if strings.EqualFold(t.Service, Service) {
			return true
		}
	}
	return false
}

// Client calls the API Keys API and Cloud Monitoring for one project.
type Client struct {
	keysBase string
	monBase  string
	project  string
	// credJSON is a service account key. Empty: Application Default Credentials.
	credJSON string
	http     *http.Client
	timeout  time.Duration

	mu sync.Mutex
	ts oauth2.TokenSource
	// quotaProject is the quota_project_id of the credentials file. User credentials need it.
	quotaProject string
}

// New returns a client. base replaces both API base URLs when it is set (tests). credJSON is a service account key
// file. When it is empty, the client uses Application Default Credentials.
func New(base, project, credJSON string, timeout time.Duration) *Client {
	c := &Client{keysBase: DefaultKeysURL, monBase: DefaultMonitoringURL, project: project, credJSON: strings.TrimSpace(credJSON),
		http: &http.Client{Timeout: timeout}, timeout: timeout}
	if base != "" {
		c.keysBase = strings.TrimRight(base, "/")
		c.monBase = c.keysBase
	}
	return c
}

// tokenSource loads the credentials on the first call. A failed load is not kept: the metadata server or the
// credentials file can be ready at the next call.
func (c *Client) tokenSource() (oauth2.TokenSource, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ts != nil {
		return c.ts, c.quotaProject, nil
	}
	// The token source keeps this context for each refresh, so it must not be the context of one call.
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Timeout: c.timeout})
	var creds *google.Credentials
	var err error
	if c.credJSON != "" {
		// Only a service account key. Other types (external_account) can point the token exchange at any URL.
		creds, err = google.CredentialsFromJSONWithType(ctx, []byte(c.credJSON), google.ServiceAccount, Scope)
		if err != nil {
			return nil, "", fmt.Errorf("management key: want a service account key file (JSON): %w", err)
		}
	} else {
		creds, err = google.FindDefaultCredentials(ctx, Scope)
		if err != nil {
			return nil, "", fmt.Errorf("application default credentials: %w", err)
		}
	}
	var f struct {
		QuotaProject string `json:"quota_project_id"`
	}
	if len(creds.JSON) > 0 {
		_ = json.Unmarshal(creds.JSON, &f)
	}
	c.ts, c.quotaProject = oauth2.ReuseTokenSource(nil, creds.TokenSource), f.QuotaProject
	return c.ts, c.quotaProject, nil
}

func (c *Client) do(ctx context.Context, method, u string, in, out any) error {
	ts, quota, err := c.tokenSource()
	if err != nil {
		return err
	}
	tok, err := ts.Token()
	if err != nil {
		return fmt.Errorf("google access token: %w", err)
	}
	h := http.Header{"Authorization": {"Bearer " + tok.AccessToken}}
	if quota != "" {
		h.Set("X-Goog-User-Project", quota)
	}
	return httpx.Do(ctx, c.http, httpx.Request{Method: method, URL: u, Header: h, In: in, Out: out})
}

// IsNotFound reports a 404.
func IsNotFound(err error) bool { return httpx.StatusOf(err) == http.StatusNotFound }

func (c *Client) keysURL() string {
	return c.keysBase + "/v2/projects/" + url.PathEscape(c.project) + "/locations/global/keys"
}

func (c *Client) keyURL(id string) string { return c.keysURL() + "/" + url.PathEscape(id) }

type keysPage struct {
	Keys          []Key  `json:"keys"`
	NextPageToken string `json:"nextPageToken"`
}

// ListKeys returns all keys of the project, of all APIs. Deleted keys are not in the list.
func (c *Client) ListKeys(ctx context.Context) ([]Key, error) {
	var out []Key
	token := ""
	for {
		u := c.keysURL()
		if token != "" {
			u += "?" + url.Values{"pageToken": {token}}.Encode()
		}
		var pg keysPage
		if err := c.do(ctx, http.MethodGet, u, nil, &pg); err != nil {
			return nil, err
		}
		out = append(out, pg.Keys...)
		if pg.NextPageToken == "" || pg.NextPageToken == token {
			return out, nil
		}
		token = pg.NextPageToken
	}
}

// GetKey returns one key. A deleted key has a DeleteTime for 30 days.
func (c *Client) GetKey(ctx context.Context, id string) (*Key, error) {
	var k Key
	if err := c.do(ctx, http.MethodGet, c.keyURL(id), nil, &k); err != nil {
		return nil, err
	}
	return &k, nil
}

// KeyString returns the value of a key.
func (c *Client) KeyString(ctx context.Context, id string) (string, error) {
	var out struct {
		KeyString string `json:"keyString"`
	}
	if err := c.do(ctx, http.MethodGet, c.keyURL(id)+"/keyString", nil, &out); err != nil {
		return "", err
	}
	return out.KeyString, nil
}

// NewKeyID returns a random key ID. It is not UUID-like, as the API requires, and a key ID stays taken for 30 days
// after a delete, so it must not repeat for the same name.
func NewKeyID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "orkeys-" + hex.EncodeToString(b), nil
}

// CreateKey creates a key with the ID id and waits for it. The result has the key string.
func (c *Client) CreateKey(ctx context.Context, id string, k Key) (*Key, error) {
	var op Operation
	if err := c.do(ctx, http.MethodPost, c.keysURL()+"?"+url.Values{"keyId": {id}}.Encode(), k, &op); err != nil {
		return nil, err
	}
	res, err := c.wait(ctx, op)
	if err != nil {
		return nil, err
	}
	var out Key
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, fmt.Errorf("decode created key: %w", err)
	}
	if out.ID() != id {
		return nil, fmt.Errorf("created key: got name %q, want key id %s", out.Name, id)
	}
	return &out, nil
}

// DeleteKey deletes a key and waits for it. The API keeps a deleted key for 30 days; it can be undeleted in that
// time.
func (c *Client) DeleteKey(ctx context.Context, id string) error {
	var op Operation
	if err := c.do(ctx, http.MethodDelete, c.keyURL(id), nil, &op); err != nil {
		return err
	}
	_, err := c.wait(ctx, op)
	return err
}

// Operation is a long-running operation. Create and delete return one.
type Operation struct {
	Name     string          `json:"name"`
	Done     bool            `json:"done"`
	Error    *Status         `json:"error,omitempty"`
	Response json.RawMessage `json:"response,omitempty"`
}

// Status is the error of a failed operation.
type Status struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// wait polls op until it is done and returns its response.
func (c *Client) wait(ctx context.Context, op Operation) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	delay := opPollFirst
	for {
		if op.Done {
			if op.Error != nil {
				return nil, fmt.Errorf("operation %s: code %d: %s", op.Name, op.Error.Code, op.Error.Message)
			}
			return op.Response, nil
		}
		if !strings.HasPrefix(op.Name, "operations/") {
			return nil, fmt.Errorf("operation %q: not done and has no operation name", op.Name)
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, fmt.Errorf("operation %s: not done: %w", op.Name, ctx.Err())
		case <-t.C:
		}
		delay = min(2*delay, opPollMax)
		name := op.Name
		op = Operation{}
		// The operation name has a slash. It is a path, not one path segment.
		if err := c.do(ctx, http.MethodGet, c.keysBase+"/v2/"+name, nil, &op); err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("operation %s: not done: %w", name, ctx.Err())
			}
			return nil, fmt.Errorf("operation %s: %w", name, err)
		}
		if op.Name == "" {
			op.Name = name
		}
	}
}

// Windows of the last-use query. The fine window has 5-minute buckets. It covers the rotation checks, which run
// one or two days after the switch with the default grace periods. The coarse window has 1-day buckets for the
// unused-key check. Cloud Monitoring keeps these metrics for 6 weeks.
const (
	fineWindow   = 7 * 24 * time.Hour
	fineBucket   = 5 * time.Minute
	coarseWindow = 42 * 24 * time.Hour
	coarseBucket = 24 * time.Hour
)

// LastUse returns the time of the last Gemini API request per credential ID (the credential_id label of the
// consumed_api resource, see Key.CredentialID). The time is the end of the last 5-minute bucket with requests, so it
// is up to 5 minutes late. Buckets end at now, never later. A request older than 7 days has the end of its day
// bucket. Cloud Monitoring shows a request up to about 4 minutes after it. Failed requests count: a client with a
// revoked key still has the key.
func (c *Client) LastUse(ctx context.Context, now time.Time) (map[string]time.Time, error) {
	out, err := c.lastUse(ctx, now, coarseWindow, coarseBucket)
	if err != nil {
		return nil, err
	}
	fine, err := c.lastUse(ctx, now, fineWindow, fineBucket)
	if err != nil {
		return nil, err
	}
	for id, t := range fine {
		out[id] = t
	}
	return out, nil
}

type timeSeriesPage struct {
	TimeSeries []struct {
		Resource struct {
			Labels map[string]string `json:"labels"`
		} `json:"resource"`
		Points []struct {
			Interval struct {
				EndTime string `json:"endTime"`
			} `json:"interval"`
			Value struct {
				Int64Value  *string  `json:"int64Value"`
				DoubleValue *float64 `json:"doubleValue"`
			} `json:"value"`
		} `json:"points"`
	} `json:"timeSeries"`
	NextPageToken string `json:"nextPageToken"`
}

func (c *Client) lastUse(ctx context.Context, now time.Time, window, bucket time.Duration) (map[string]time.Time, error) {
	q := url.Values{
		"filter": {`metric.type="serviceruntime.googleapis.com/api/request_count" AND resource.type="consumed_api" AND ` +
			`resource.labels.service="` + Service + `"`},
		"interval.startTime":           {now.Add(-window).UTC().Format(time.RFC3339)},
		"interval.endTime":             {now.UTC().Format(time.RFC3339)},
		"aggregation.alignmentPeriod":  {strconv.Itoa(int(bucket.Seconds())) + "s"},
		"aggregation.perSeriesAligner": {"ALIGN_SUM"},
		// One series per credential, the sum of all methods, versions and response codes.
		"aggregation.crossSeriesReducer": {"REDUCE_SUM"},
		"aggregation.groupByFields":      {"resource.labels.credential_id"},
		"view":                           {"FULL"},
	}
	base := c.monBase + "/v3/projects/" + url.PathEscape(c.project) + "/timeSeries"
	out := map[string]time.Time{}
	token := ""
	for {
		if token != "" {
			q.Set("pageToken", token)
		}
		var pg timeSeriesPage
		if err := c.do(ctx, http.MethodGet, base+"?"+q.Encode(), nil, &pg); err != nil {
			return nil, err
		}
		for _, ts := range pg.TimeSeries {
			id := ts.Resource.Labels["credential_id"]
			if id == "" {
				continue
			}
			for _, p := range ts.Points {
				if !positive(p.Value.Int64Value, p.Value.DoubleValue) {
					continue
				}
				t, err := time.Parse(time.RFC3339Nano, p.Interval.EndTime)
				if err != nil {
					return nil, fmt.Errorf("time series of %s: point end time %q: %w", id, p.Interval.EndTime, err)
				}
				if t.After(out[id]) {
					out[id] = t.UTC()
				}
			}
		}
		if pg.NextPageToken == "" || pg.NextPageToken == token {
			return out, nil
		}
		token = pg.NextPageToken
	}
}

func positive(i *string, d *float64) bool {
	if i != nil {
		n, err := strconv.ParseInt(*i, 10, 64)
		return err == nil && n > 0
	}
	return d != nil && *d > 0
}

// ErrNotGemini is the error for a key that cannot call the Gemini API.
var ErrNotGemini = errors.New("key is not restricted to " + Service)
