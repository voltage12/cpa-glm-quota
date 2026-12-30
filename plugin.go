package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

//go:embed web/index.html
var page []byte

const pluginID = "glm-quota"
const apiPath = "/v0/management/plugins/glm-quota/usage"
const pagePath = "/v0/resource/plugins/glm-quota/panel"

type managementRequest struct {
	Method string
	Path   string
	Query  url.Values
}

type managementResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

func reply(status int, kind string, body []byte) managementResponse {
	h := http.Header{"Content-Type": {kind}, "Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}, "Referrer-Policy": {"no-referrer"}}
	if strings.HasPrefix(kind, "text/html") {
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
		// CPA itself may iframe this static page on the same origin.
	}
	return managementResponse{status, h, body}
}
func jsonReply(status int, v any) managementResponse {
	b, e := json.Marshal(v)
	if e != nil {
		return reply(500, "application/json", []byte(`{"error":"encode_failed"}`))
	}
	return reply(status, "application/json; charset=utf-8", b)
}

func handle(method string, raw []byte) (any, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		var req struct {
			ConfigYAML []byte `json:"config_yaml"`
		}
		if len(raw) > 0 && json.Unmarshal(raw, &req) != nil {
			return nil, errors.New("invalid_configuration")
		}
		cfg, err := parseConfig(req.ConfigYAML)
		if err != nil {
			return nil, errors.New("invalid_configuration")
		}
		state.reset(cfg)
		return map[string]any{
			"schema_version": 6, // Raw JSON management response, compatible with the v8 host.
			"metadata": map[string]any{
				"Name":             "GLM Coding Plan",
				"Version":          "0.1.1",
				"Author":           "voltage12",
				"GitHubRepository": "https://github.com/voltage12/cpa-glm-quota",
				"ConfigFields": []map[string]any{
					{"Name": "accounts", "Type": "array", "Description": "[{name, region: cn|global, api-key or api-key-env}]. Prefer api-key-env."},
					{"Name": "refresh-seconds", "Type": "integer", "Default": 60, "Description": "Server cache TTL (30–3600 seconds)."},
					{"Name": "demo", "Type": "boolean", "Default": false, "Description": "Mock data only; no calls to upstream."},
				},
			},
			"capabilities": map[string]bool{"management_api": true},
		}, nil
	case "management.register":
		return map[string]any{
			"resources": []map[string]string{{"Path": "/panel", "Menu": "GLM Coding Plan", "Description": "独立 GLM 套餐额度面板"}},
			"routes":    []map[string]string{{"Method": "GET", "Path": "/plugins/glm-quota/usage", "Description": "Read-only quota snapshot"}},
		}, nil
	case "management.handle":
		var req managementRequest
		if json.Unmarshal(raw, &req) != nil {
			return nil, errors.New("invalid_request")
		}
		if req.Method != "GET" {
			return jsonReply(405, map[string]string{"error": "method_not_allowed"}), nil
		}
		switch req.Path {
		case pagePath:
			// Public resource contains static UI only. No config, secrets or data.
			return reply(200, "text/html; charset=utf-8", page), nil
		case apiPath:
			return jsonReply(200, state.snapshot()), nil
		default:
			return jsonReply(404, map[string]string{"error": "not_found"}), nil
		}
	default:
		return nil, errors.New("unsupported_method")
	}
}
