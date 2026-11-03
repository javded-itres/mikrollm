package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/javded-itres/mikrollm/internal/domain"
	"github.com/javded-itres/mikrollm/internal/store"
)

func TestRouteCollapsesIDs(t *testing.T) {
	cases := map[string]string{
		"/health":                      "/health",
		"/v1/chat/completions":         "/v1/chat/completions",
		"/v1/videos/vid_123":           "/v1/videos/{id}",
		"/v1/videos/vid_123/content":   "/v1/videos/{id}/content",
		"/v1/images/img_9":             "/v1/images/{id}",
		"/admin/models":                "/admin/models",
		"/admin/models/12/settings":    "/admin/models",
		"/admin/videos/job/content":    "/admin/videos/{id}/content",
		"/mcp/u/files":                 "/mcp/{name}",
		"/a2a/u/holix":                 "/a2a/{name}",
		"/a2a/connect":                 "/a2a/connect",
		"/.well-known/agent-card.json": "/.well-known",
		"/nope":                        "other",
	}
	for in, want := range cases {
		if got := Route(in); got != want {
			t.Fatalf("%s -> %s, want %s", in, got, want)
		}
	}
}

func TestScrapeExportsUsageAndBilling(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/m.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	RecordProxied("sk-abc", "qwen", "ollama", 200, 20*time.Millisecond)
	st.Log("sk-abc", "qwen", "ollama", 200, 20*time.Millisecond, 50, domain.TokenUsage{
		PromptTokens: 10, CompletionTokens: 4, CachedTokens: 2, CacheWriteTokens: 1,
		Cost: 0.25, HasCost: true, SavedUSD: 0.05, HasSaved: true, PromptUSD: 0.3, CacheDiscount: 0.05, HasDiscount: true,
	})
	c := RegisterCollector()
	rec := httptest.NewRecorder()
	c.serve(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil), Deps{Store: st, Version: "test-metrics"}, true)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, needle := range []string{
		`mikrollm_up 1`,
		`mikrollm_build_info{version="test-metrics"} 1`,
		`mikrollm_usage_cost_usd_total{backend="ollama",key="sk-abc",model="qwen"} 0.25`,
		`mikrollm_usage_tokens_total{backend="ollama",key="sk-abc",model="qwen",type="prompt"} 10`,
		`mikrollm_usage_tokens_total{backend="ollama",key="sk-abc",model="qwen",type="cached"} 2`,
		`mikrollm_billing_usage_cost_usd{window="all"} 0.25`,
		`mikrollm_billing_tokens{type="completion",window="all"} 4`,
		`mikrollm_requests_total{backend="ollama",model="qwen",path="upstream",status="200"}`,
		`mikrollm_sqlite_size_bytes`,
		`mikrollm_prompt_cache{mode=`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("missing %s\n%s", needle, body)
		}
	}
}

func TestEmitUsageLocalRegistry(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(promCollect(func(ch chan<- prometheus.Metric) {
		emitUsage(ch, []store.MetricsUsage{{
			Model: "m", Backend: "b", Key: "k", N: 3, Prompt: 9, Cost: 1.5, Bytes: 8, Errors: 1,
		}})
	}))
	families, err := reg.Gather()
	if err != nil || len(families) == 0 {
		t.Fatal(err)
	}
}

type promCollect func(ch chan<- prometheus.Metric)

func (p promCollect) Describe(ch chan<- *prometheus.Desc) {
	ch <- usageRequests
}

func (p promCollect) Collect(ch chan<- prometheus.Metric) { p(ch) }
