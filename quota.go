package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type account struct {
	Name   string `yaml:"name"`
	Region string `yaml:"region"`
	Key    string `yaml:"api-key"`
	KeyEnv string `yaml:"api-key-env"`
}
type config struct {
	Accounts       []account `yaml:"accounts"`
	RefreshSeconds int       `yaml:"refresh-seconds"`
	Demo           bool      `yaml:"demo"`
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func parseConfig(raw []byte) (config, error) {
	var cfg config
	if len(raw) > 0 && yaml.Unmarshal(raw, &cfg) != nil {
		return config{}, errors.New("invalid YAML")
	}
	// yaml.v3 may coerce a float into int; explicitly require an integer node.
	var shape yaml.Node
	if len(raw) > 0 {
		if e := yaml.Unmarshal(raw, &shape); e != nil {
			return config{}, errors.New("invalid YAML")
		}
		if len(shape.Content) > 0 && shape.Content[0].Kind == yaml.MappingNode {
			fields := shape.Content[0].Content
			for i := 0; i+1 < len(fields); i += 2 {
				if fields[i].Value == "refresh-seconds" && fields[i+1].Tag != "!!int" {
					return config{}, errors.New("refresh-seconds must be an integer")
				}
			}
		}
	}
	if cfg.RefreshSeconds == 0 {
		cfg.RefreshSeconds = 60
	}
	if cfg.RefreshSeconds < 30 || cfg.RefreshSeconds > 3600 || len(cfg.Accounts) > 20 {
		return config{}, errors.New("invalid refresh or account count")
	}
	names := map[string]bool{}
	for i := range cfg.Accounts {
		a := &cfg.Accounts[i]
		a.Name = strings.TrimSpace(a.Name)
		a.Region = strings.ToLower(strings.TrimSpace(a.Region))
		if a.Name == "" {
			a.Name = fmt.Sprintf("账号 %d", i+1)
		}
		if len(a.Name) > 160 || names[a.Name] || (a.Region != "cn" && a.Region != "global") {
			return config{}, errors.New("invalid account name or region")
		}
		names[a.Name] = true
		if a.KeyEnv != "" && (a.Key != "" || !envName.MatchString(a.KeyEnv)) {
			return config{}, errors.New("invalid key reference")
		}
		if strings.HasPrefix(a.Key, "${") && strings.HasSuffix(a.Key, "}") {
			a.KeyEnv = strings.TrimSuffix(strings.TrimPrefix(a.Key, "${"), "}")
			if !envName.MatchString(a.KeyEnv) {
				return config{}, errors.New("invalid key reference")
			}
			a.Key = ""
		}
	}
	return cfg, nil
}
func (a account) key() string {
	if a.KeyEnv != "" {
		return strings.TrimSpace(os.Getenv(a.KeyEnv))
	}
	return strings.TrimSpace(a.Key)
}
func endpoint(region string) string {
	if region == "cn" {
		return "https://open.bigmodel.cn/api/monitor/usage/quota/limit"
	}
	if region == "global" {
		return "https://api.z.ai/api/monitor/usage/quota/limit"
	}
	return ""
}

type quotaWindow struct {
	Used      float64    `json:"used_percent"`
	Remaining float64    `json:"remaining_percent"`
	ResetAt   *time.Time `json:"reset_at,omitempty"`
}
type accountResult struct {
	Name      string       `json:"name"`
	Region    string       `json:"region"`
	FiveHour  *quotaWindow `json:"five_hour,omitempty"`
	Weekly    *quotaWindow `json:"weekly,omitempty"`
	Error     string       `json:"error,omitempty"`
	FetchedAt *time.Time   `json:"fetched_at,omitempty"`
	Stale     bool         `json:"stale,omitempty"`
}
type snapshot struct {
	Demo           bool            `json:"demo"`
	RefreshSeconds int             `json:"refresh_seconds"`
	Accounts       []accountResult `json:"accounts"`
}
type upstreamLimit struct {
	Type          string          `json:"type"`
	Unit          json.RawMessage `json:"unit"`
	Number        json.RawMessage `json:"number"`
	Percentage    json.RawMessage `json:"percentage"`
	NextResetTime json.RawMessage `json:"nextResetTime"`
	ResetTime     json.RawMessage `json:"resetTime"`
}

func number(raw json.RawMessage) (float64, bool) {
	s := strings.Trim(string(raw), "\"")
	v, e := strconv.ParseFloat(s, 64)
	return v, e == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}
func timestamp(raw json.RawMessage) *time.Time {
	n, ok := number(raw)
	if !ok || n <= 0 {
		return nil
	}
	if n < 1e12 {
		n *= 1000
	}
	// Reject nonsensical dates and unsafe conversion.
	if n > 253402300799999 {
		return nil
	}
	t := time.UnixMilli(int64(n)).UTC()
	return &t
}
func parseQuota(raw []byte) (five, week *quotaWindow, err error) {
	var envelope struct {
		Code    json.RawMessage `json:"code"`
		Success *bool           `json:"success"`
		Data    struct {
			Limits []upstreamLimit `json:"limits"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return nil, nil, errors.New("上游返回非预期 JSON")
	}
	code, hasCode := number(envelope.Code)
	if hasCode && code == 401 {
		return nil, nil, errors.New("Key 无效或已过期")
	}
	if hasCode && code == 429 {
		return nil, nil, errors.New("查询被限流")
	}
	if (envelope.Success != nil && !*envelope.Success) || (hasCode && code != 200) || (envelope.Success == nil && !hasCode) {
		return nil, nil, errors.New("上游业务请求失败")
	}
	for _, l := range envelope.Data.Limits {
		if l.Type != "TOKENS_LIMIT" && l.Type != "CREDIT_LIMIT" {
			continue
		}
		u, okU := number(l.Unit)
		n, okN := number(l.Number)
		p, okP := number(l.Percentage)
		if !okU || !okN || !okP || p < 0 {
			continue
		}
		if p > 100 {
			p = 100
		}
		reset := timestamp(l.NextResetTime)
		if reset == nil {
			reset = timestamp(l.ResetTime)
		}
		w := &quotaWindow{Used: p, Remaining: 100 - p, ResetAt: reset}
		switch {
		case u == 3 && n == 5:
			if five != nil {
				return nil, nil, errors.New("重复的 5 小时窗口")
			}
			five = w
		case u == 6 && n == 1:
			if week != nil {
				return nil, nil, errors.New("重复的周窗口")
			}
			week = w
		}
	}
	if five == nil && week == nil {
		return nil, nil, errors.New("未识别到 5 小时或周额度窗口")
	}
	return five, week, nil
}

var monitorClient = &http.Client{
	Timeout:       8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func queryAccount(ctx context.Context, client *http.Client, a account) accountResult {
	out := accountResult{Name: a.Name, Region: a.Region}
	key := a.key()
	if key == "" {
		out.Error = "未配置 API Key"
		return out
	}
	target := endpoint(a.Region)
	if target == "" {
		out.Error = "未知地区"
		return out
	}
	// Direct official monitor endpoint; never route through the inference proxy.
	// Some monitor builds accept one authorization form only.
	for i, auth := range []string{key, "Bearer " + key} {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if e != nil {
			out.Error = "创建查询失败"
			return out
		}
		req.Header.Set("Authorization", auth)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Language", "zh-CN,zh")
		req.Header.Set("Content-Type", "application/json")
		resp, e := client.Do(req)
		if e != nil {
			out.Error = "网络错误或查询超时"
			return out
		}
		raw, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
		resp.Body.Close()
		if resp.StatusCode == 401 && i == 0 {
			continue
		}
		switch {
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			out.Error = "认证失败或无查询权限"
			return out
		case resp.StatusCode == 429:
			out.Error = "查询被限流"
			return out
		case resp.StatusCode != 200:
			out.Error = fmt.Sprintf("上游 HTTP %d", resp.StatusCode)
			return out
		case e != nil || len(raw) > 1<<20:
			out.Error = "上游响应读取失败"
			return out
		}
		five, week, e := parseQuota(raw)
		if e != nil {
			if e.Error() == "Key 无效或已过期" && i == 0 {
				continue
			}
			out.Error = e.Error()
			return out
		}
		now := time.Now().UTC()
		out.FetchedAt = &now
		out.FiveHour = five
		out.Weekly = week
		return out
	}
	out.Error = "认证失败"
	return out
}

type dashboard struct {
	mu     sync.Mutex
	cfg    config
	cached snapshot
	last   time.Time
}

var state dashboard

func (d *dashboard) reset(c config) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cfg = c
	d.cached = snapshot{}
	d.last = time.Time{}
}
func (d *dashboard) snapshot() snapshot {
	// Serialize refresh and configuration changes, and share cache among clients.
	// HTTP work is bounded; individual account calls run concurrently.
	d.mu.Lock()
	defer d.mu.Unlock()
	ttl := d.cfg.RefreshSeconds
	if ttl == 0 {
		ttl = 60
	}
	if !d.last.IsZero() && time.Since(d.last) < time.Duration(ttl)*time.Second {
		return d.cached
	}
	s := snapshot{Demo: d.cfg.Demo, RefreshSeconds: ttl, Accounts: []accountResult{}}
	if d.cfg.Demo {
		now := time.Now().UTC()
		t5 := now.Add(2 * time.Hour)
		t7 := now.Add(3 * 24 * time.Hour)
		s.Accounts = []accountResult{
			{Name: "演示 Pro", Region: "cn", FiveHour: &quotaWindow{Used: 68, Remaining: 32, ResetAt: &t5}, Weekly: &quotaWindow{Used: 42, Remaining: 58, ResetAt: &t7}, FetchedAt: &now},
			{Name: "演示 Max", Region: "global", FiveHour: &quotaWindow{Used: 12, Remaining: 88, ResetAt: &t5}, Weekly: &quotaWindow{Used: 85, Remaining: 15, ResetAt: &t7}, FetchedAt: &now},
		}
	} else {
		s.Accounts = make([]accountResult, len(d.cfg.Accounts))
		var wg sync.WaitGroup
		ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
		defer cancel()
		for i, a := range d.cfg.Accounts {
			wg.Add(1)
			go func(i int, a account) { defer wg.Done(); s.Accounts[i] = queryAccount(ctx, monitorClient, a) }(i, a)
		}
		wg.Wait()
		for i, r := range s.Accounts {
			if r.Error != "" && i < len(d.cached.Accounts) {
				old := d.cached.Accounts[i]
				if old.FetchedAt != nil && old.Name == r.Name && old.Region == r.Region {
					old.Stale = true
					old.Error = r.Error
					s.Accounts[i] = old
				}
			}
		}
	}
	d.cached = s
	d.last = time.Now()
	return s
}
