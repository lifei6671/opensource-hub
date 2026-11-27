package admin_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestOpenAPICoversImplementedRoutesAndSessionShape(t *testing.T) {
	h := setup(t)
	b, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		OpenAPI    string                    `yaml:"openapi"`
		Paths      map[string]map[string]any `yaml:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `yaml:"properties"`
				Required   []string       `yaml:"required"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err = yaml.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.OpenAPI != "3.1.0" {
		t.Fatal("unexpected OpenAPI version")
	}
	for _, route := range h.router.Routes() {
		if !strings.HasPrefix(route.Path, "/api/") && route.Path != "/healthz" && route.Path != "/readyz" {
			continue
		}
		path := strings.ReplaceAll(strings.ReplaceAll(route.Path, ":id", "{id}"), ":slug", "{slug}")
		if spec.Paths[path][strings.ToLower(route.Method)] == nil {
			t.Errorf("undocumented route %s %s", route.Method, path)
		}
	}
	actual := data(t, h.request(t, "GET", "/api/admin/v1/auth/session", nil, 200))
	schema := spec.Components.Schemas["Session"]
	for field := range actual {
		if schema.Properties[field] == nil {
			t.Errorf("undocumented session field %s", field)
		}
	}
	for _, field := range schema.Required {
		if _, ok := actual[field]; !ok {
			t.Errorf("required session field missing %s", field)
		}
	}
	operation, _ := json.Marshal(spec.Paths["/api/admin/v1/apps/import"]["post"])
	var contract struct {
		Responses map[string]struct {
			Content map[string]struct {
				Schema struct {
					Properties map[string]any
					Required   []string
				}
			}
		}
	}
	if err = json.Unmarshal(operation, &contract); err != nil {
		t.Fatal(err)
	}
	created := h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 201)
	var body map[string]any
	if err = json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	createdSchema := contract.Responses["201"].Content["application/json"].Schema
	for key := range body {
		if createdSchema.Properties[key] == nil {
			t.Errorf("undocumented import201 field %s", key)
		}
	}
	for _, key := range createdSchema.Required {
		if _, ok := body[key]; !ok {
			t.Errorf("missing required import201 field %s", key)
		}
	}
	h.request(t, "POST", "/api/admin/v1/tags", map[string]any{"name": "Tag", "slug": "tag", "sort_order": 999}, 400)
	h.request(t, "POST", "/api/admin/v1/categories", map[string]any{"name": "Category", "slug": "category", "revision": 1}, 400)
	h.request(t, "POST", "/api/admin/v1/articles", map[string]any{"title": "Article", "url": "https://example.com", "id": 999}, 400)
	article := data(t, h.request(t, "POST", "/api/admin/v1/articles", map[string]any{"title": "UTC article", "url": "https://example.com/utc", "published_at": "2026-11-27T12:34:56.789+08:00"}, 201))
	if article["published_at"] != "2026-11-27T04:34:56Z" {
		t.Fatalf("article timestamp not canonical stored UTC: %v", article["published_at"])
	}
}
