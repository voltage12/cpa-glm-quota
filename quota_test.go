package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const fixture = `{"success":true,"code":200,"data":{"limits":[{"type":"TIME_LIMIT","percentage":3},{"type":"TOKENS_LIMIT","unit":"6","number":1,"percentage":71.2,"nextResetTime":1798704000000},{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":24.5,"nextResetTime":1798600000}]}}`

func TestParseQuota(t *testing.T) {
	f, w, e := parseQuota([]byte(fixture))
	if e != nil || f == nil || w == nil || f.Used != 24.5 || f.Remaining != 75.5 || w.Used != 71.2 || f.ResetAt.Unix() != 1798600000 || w.ResetAt.UnixMilli() != 1798704000000 {
		t.Fatalf("unexpected parse: %#v %#v %v", f, w, e)
	}
}

// Current credit-based plans use CREDIT_LIMIT, with the same explicit window
// identifiers and used percentage as legacy token plans.
const creditFixture = `{"code":200,"data":{"limits":[{"type":"CREDIT_LIMIT","unit":6,"number":1,"usage":10000,"percentage":37},{"type":"TIME_LIMIT","unit":5,"number":1,"percentage":99},{"type":"CREDIT_LIMIT","unit":3,"number":5,"usage":2000,"percentage":26}]}}`

func TestCreditQuota(t *testing.T) {
	f, w, e := parseQuota([]byte(creditFixture))
	if e != nil || f == nil || w == nil || f.Used != 26 || f.Remaining != 74 || w.Used != 37 || w.Remaining != 63 || f.ResetAt != nil || w.ResetAt != nil {
		t.Fatalf("unexpected credit parse: %#v %#v %v", f, w, e)
	}
}
func TestCreditAccountThroughDashboard(t *testing.T) {
	old := monitorClient
	defer func() { monitorClient = old }()
	monitorClient = &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != endpoint("cn") || r.Header.Get("Authorization") != "credit-test-key" {
			t.Error("wrong endpoint or authentication")
			return response(401, ""), nil
		}
		return response(200, creditFixture), nil
	})}
	var d dashboard
	d.reset(config{Accounts: []account{{Name: "Lite", Region: "cn", Key: "credit-test-key"}}})
	got := d.snapshot()
	if len(got.Accounts) != 1 || got.Accounts[0].Error != "" || got.Accounts[0].FiveHour == nil || got.Accounts[0].Weekly == nil || got.Accounts[0].FiveHour.Used != 26 || got.Accounts[0].Weekly.Used != 37 || got.Accounts[0].FetchedAt == nil {
		t.Fatalf("credit account not displayed: %#v", got)
	}
}

func TestQuotaUnknownAndErrors(t *testing.T) {
	for _, v := range []string{
		`{"success":false,"code":401,"msg":"secret"}`,
		`{"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","percentage":12}]}}`,
		`{"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":null}]}}`,
		`{"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":12},{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":22}]}}`,
		"html",
	} {
		if _, _, e := parseQuota([]byte(v)); e == nil {
			t.Fatal("expected error")
		}
	}
	f, w, e := parseQuota([]byte(`{"code":200,"data":{"limits":[{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":0}]}}`))
	if e != nil || f == nil || f.Remaining != 100 || w != nil {
		t.Fatal("missing weekly must stay unknown")
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}
func TestQueryTwoRegionsAndAuthFallback(t *testing.T) {
	for _, region := range []string{"cn", "global"} {
		var calls atomic.Int32
		client := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != endpoint(region) || r.Method != "GET" {
				t.Fatal("wrong target")
			}
			if calls.Add(1) == 1 {
				if r.Header.Get("Authorization") != "fake-token" {
					t.Fatal("wrong admission")
				}
				return response(200, `{"code":401,"success":false}`), nil
			}
			if r.Header.Get("Authorization") != "Bearer fake-token" {
				t.Fatal("wrong fallback")
			}
			return response(200, fixture), nil
		})}
		got := queryAccount(context.Background(), client, account{Name: "test", Region: region, Key: "fake-token"})
		b, _ := json.Marshal(got)
		if got.Error != "" || got.FiveHour == nil || got.Weekly == nil || calls.Load() != 2 || strings.Contains(string(b), "fake-token") {
			t.Fatalf("unexpected result: %s", b)
		}
	}
}
func TestQueryDoesNotLeakError(t *testing.T) {
	client := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		return response(200, `{"success":false,"code":500,"message":"fake-token"}`), nil
	})}
	got := queryAccount(context.Background(), client, account{Name: "test", Region: "cn", Key: "fake-token"})
	b, _ := json.Marshal(got)
	if got.Error == "" || strings.Contains(string(b), "fake-token") {
		t.Fatal("error leakage")
	}
}
func TestConfigAndDemo(t *testing.T) {
	t.Setenv("LOCAL_GLM_FAKE", "fake-token")
	c, e := parseConfig([]byte("accounts:\n  - name: first\n    region: cn\n    api-key-env: LOCAL_GLM_FAKE\n"))
	if e != nil || len(c.Accounts) != 1 || c.Accounts[0].key() != "fake-token" {
		t.Fatal("env config failed")
	}
	c, e = parseConfig([]byte("accounts:\n  - name: first\n    region: cn\n    api-key: '${LOCAL_GLM_FAKE}'\n"))
	if e != nil || c.Accounts[0].key() != "fake-token" {
		t.Fatal("interpolation failed")
	}
	for _, bad := range []string{"refresh-seconds: 0.1", "refresh-seconds: 5", "accounts: [{region: evil}]", "accounts: [{region: cn, name: A}, {region: cn, name: A}]"} {
		if _, e := parseConfig([]byte(bad)); e == nil {
			t.Fatal("bad config accepted")
		}
	}
	var d dashboard
	d.reset(config{Demo: true, RefreshSeconds: 60})
	a, b := d.snapshot(), d.snapshot()
	if !a.Demo || len(a.Accounts) != 2 || !a.Accounts[0].FetchedAt.Equal(*b.Accounts[0].FetchedAt) {
		t.Fatal("demo cache")
	}
	d.reset(config{RefreshSeconds: 60, Accounts: []account{{Name: "new", Region: "cn"}}})
	s := d.snapshot()
	if s.Demo || len(s.Accounts) != 1 || s.Accounts[0].Error == "" || s.Accounts[0].FetchedAt != nil {
		t.Fatal("cache not cleared")
	}
}
func TestManagementBoundary(t *testing.T) {
	req, _ := json.Marshal(managementRequest{Method: "GET", Path: pagePath})
	result, e := handle("management.handle", req)
	if e != nil {
		t.Fatal(e)
	}
	resp := result.(managementResponse)
	if resp.StatusCode != 200 || !strings.Contains(string(resp.Body), "GLM Coding Plan") || !strings.Contains(resp.Headers.Get("Content-Security-Policy"), "connect-src 'self'") {
		t.Fatal("static page missing")
	}
	invalid, _ := json.Marshal(managementRequest{Method: "GET", Path: "/v0/resource/plugins/glm-quota/usage"})
	result, e = handle("management.handle", invalid)
	if e != nil || result.(managementResponse).StatusCode != 404 {
		t.Fatal("resource leaked dynamic data")
	}
}
func TestRedirectDisabled(t *testing.T) {
	if monitorClient.CheckRedirect(nil, nil) != http.ErrUseLastResponse || monitorClient.Timeout > 10*time.Second {
		t.Fatal("unsafe transport configuration")
	}
}

func TestIndependentAccountsCacheAndPartialFailure(t *testing.T) {
	old := monitorClient
	defer func() { monitorClient = old }()
	var calls atomic.Int32
	var fail atomic.Bool
	monitorClient = &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		switch r.Header.Get("Authorization") {
		case "alpha":
			return response(200, fixture), nil
		case "beta":
			if fail.Load() {
				return response(429, ""), nil
			}
			return response(200, fixture), nil
		default:
			return response(401, ""), nil
		}
	})}
	var d dashboard
	d.reset(config{RefreshSeconds: 60, Accounts: []account{{Name: "A", Region: "cn", Key: "alpha"}, {Name: "B", Region: "global", Key: "beta"}}})
	result := d.snapshot()
	if len(result.Accounts) != 2 || result.Accounts[0].Error != "" || result.Accounts[1].Error != "" || calls.Load() != 2 {
		t.Fatal("account results missing")
	}
	d.snapshot()
	if calls.Load() != 2 {
		t.Fatal("cache ignored")
	}
	fail.Store(true)
	d.mu.Lock()
	d.last = time.Now().Add(-time.Minute)
	d.mu.Unlock()
	result = d.snapshot()
	if result.Accounts[0].Error != "" || result.Accounts[0].Stale || result.Accounts[1].Error == "" || !result.Accounts[1].Stale || result.Accounts[1].Weekly == nil {
		t.Fatal("partial failure or stale data handling failed")
	}
}
