package bru

import (
	"strings"
	"testing"
)

func TestParseCurlChromeDevToolsAndAuth(t *testing.T) {
	raw := `curl 'https://api.example.com/v1/users/profile?active=true&role=admin' \
  -H 'Accept: application/json' \
  -H 'Authorization: Bearer secret-jwt-123' \
  -H 'Content-Type: application/json' \
  --data-raw $'{"name":"Mario","note":"it\'s ok"}' \
  --compressed`

	req, err := ParseCurl(raw)
	if err != nil {
		t.Fatalf("ParseCurl failed: %v", err)
	}
	if req.Method != MethodPost {
		t.Errorf("expected inferred POST, got %s", req.Method)
	}
	if req.URL != "https://api.example.com/v1/users/profile?active=true&role=admin" {
		t.Errorf("unexpected URL: %q", req.URL)
	}
	if req.AuthType != "bearer" || req.AuthBearerToken != "secret-jwt-123" {
		t.Errorf("expected bearer auth, got type=%q token=%q", req.AuthType, req.AuthBearerToken)
	}
	if req.BodyType != "json" {
		t.Errorf("expected json body type, got %q", req.BodyType)
	}
	if !strings.Contains(req.BodyContent, `"name": "Mario"`) || !strings.Contains(req.BodyContent, `it's ok`) {
		t.Errorf("unexpected body content: %q", req.BodyContent)
	}
	if len(req.Params) != 2 {
		t.Errorf("expected 2 synced query params, got %+v", req.Params)
	}
	if req.Name == "" {
		t.Error("expected inferred request name")
	}
}

func TestParseCurlGetWithDataAndBasicAuth(t *testing.T) {
	raw := `curl -G -u admin:s3cr3t --data-urlencode "q=hello world" --url https://api.example.com/search`
	req, err := ParseCurl(raw)
	if err != nil {
		t.Fatalf("ParseCurl failed: %v", err)
	}
	if req.Method != MethodGet {
		t.Errorf("want GET, got %s", req.Method)
	}
	if req.AuthType != "basic" || req.AuthBasicUser != "admin" || req.AuthBasicPassword != "s3cr3t" {
		t.Errorf("basic auth mismatch: %q %q %q", req.AuthType, req.AuthBasicUser, req.AuthBasicPassword)
	}
	if !strings.Contains(req.URL, "q=hello+world") {
		t.Errorf("expected query param appended to URL, got %q", req.URL)
	}
}

func TestParseCurlFormUrlEncoded(t *testing.T) {
	raw := `curl -X POST https://auth.example.com/token -H "Content-Type: application/x-www-form-urlencoded" -d "grant_type=client_credentials" -d "scope=read write"`
	req, err := ParseCurl(raw)
	if err != nil {
		t.Fatalf("ParseCurl failed: %v", err)
	}
	if req.BodyType != "formUrlEncoded" {
		t.Fatalf("want formUrlEncoded, got %q", req.BodyType)
	}
	if !strings.Contains(req.BodyContent, "grant_type: client_credentials") || !strings.Contains(req.BodyContent, "scope: read write") {
		t.Errorf("unexpected form body: %q", req.BodyContent)
	}
}

func TestExportCurlResolvedAndRaw(t *testing.T) {
	coll := &BrunoCollection{
		Name:              "Demo",
		ActiveEnvironment: "Dev",
		Environments: []*BrunoEnvironment{
			{
				Name: "Dev",
				Variables: map[string]string{
					"baseUrl": "https://dev.example.com",
					"token":   "tok-999",
					"userId":  "42",
				},
			},
		},
		CollectionHeaders: []BruHeader{
			{Name: "X-Coll", Value: "yes", Enabled: true},
		},
	}
	req := &BrunoRequest{
		Name:            "Update User",
		Method:          MethodPut,
		URL:             "{{baseUrl}}/users/{{userId}}",
		Headers:         []BruHeader{{Name: "X-Req", Value: "1", Enabled: true}},
		AuthType:        "bearer",
		AuthBearerToken: "{{token}}",
		BodyType:        "json",
		BodyContent:     `{"id":"{{userId}}","note":"it's fine"}`,
	}

	resolved := ExportCurl(req, coll, ExportCurlOptions{ResolveVars: true})
	for _, want := range []string{
		"curl --request PUT",
		"--url 'https://dev.example.com/users/42'",
		"--header 'X-Coll: yes'",
		"--header 'X-Req: 1'",
		"--header 'Content-Type: application/json'",
		"--header 'Authorization: Bearer tok-999'",
		`--data '{"id":"42","note":"it'\''s fine"}'`,
	} {
		if !strings.Contains(resolved, want) {
			t.Errorf("resolved curl missing %q:\n%s", want, resolved)
		}
	}

	raw := ExportCurl(req, coll, ExportCurlOptions{ResolveVars: false})
	for _, want := range []string{
		"--url '{{baseUrl}}/users/{{userId}}'",
		"--header 'Authorization: Bearer {{token}}'",
		`"id":"{{userId}}"`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("raw curl missing %q:\n%s", want, raw)
		}
	}

	// Round-trip: exported resolved cURL parses cleanly back into an equivalent request!
	rt, err := ParseCurl(resolved)
	if err != nil {
		t.Fatalf("round-trip ParseCurl failed: %v\ncurl:\n%s", err, resolved)
	}
	if rt.Method != MethodPut || rt.URL != "https://dev.example.com/users/42" || rt.AuthBearerToken != "tok-999" {
		t.Fatalf("round-trip mismatch: method=%s url=%q token=%q", rt.Method, rt.URL, rt.AuthBearerToken)
	}
}
