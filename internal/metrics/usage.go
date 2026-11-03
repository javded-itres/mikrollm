package metrics

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/javded-itres/mikrollm/internal/store"
)

var (
	usageRequests = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_requests_total"),
		"Proxied requests stored in SQLite. Does not reset when the process restarts.",
		[]string{"model", "backend", "key"}, nil,
	)
	usageTokens = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_tokens_total"),
		"Tokens stored in SQLite. type is prompt, completion, cached, or cache_write.",
		[]string{"model", "backend", "key", "type"}, nil,
	)
	usageCost = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_cost_usd_total"),
		"Billed USD (usage.cost) stored in SQLite, by model, backend and key prefix.",
		[]string{"model", "backend", "key"}, nil,
	)
	usageSaved = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_saved_usd_total"),
		"USD saved by prompt cache, stored in SQLite.",
		[]string{"model", "backend", "key"}, nil,
	)
	usagePrompt = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_prompt_usd_total"),
		"List-price prompt USD before the cache discount, stored in SQLite.",
		[]string{"model", "backend", "key"}, nil,
	)
	usageDiscount = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_cache_discount_usd_total"),
		"Prompt-cache discount USD stored in SQLite. This is not added on top of usage_cost.",
		[]string{"model", "backend", "key"}, nil,
	)
	usageBytes = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_bytes_out_total"),
		"Response bytes stored in SQLite.",
		[]string{"model", "backend", "key"}, nil,
	)
	usageErrors = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "usage_errors_total"),
		"Proxied responses with HTTP status >= 400, stored in SQLite.",
		[]string{"model", "backend", "key"}, nil,
	)
	keyRequests = prometheus.NewDesc(
		prometheus.BuildFQName(Namespace, "", "api_key_requests_total"),
		"Requests recorded on the key (TouchKey). Does not reset when the process restarts.",
		[]string{"key", "name"}, nil,
	)
)

// Describe implements prometheus.Collector for SQLite-backed counters.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{usageRequests, usageTokens, usageCost, usageSaved, usagePrompt, usageDiscount, usageBytes, usageErrors, keyRequests} {
		ch <- d
	}
}

// Collect emits counters from SQLite so spend survives a restart.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	if c == nil {
		return
	}
	d := c.snapshotDeps()
	if d.Store == nil {
		return
	}
	rows, err := d.Store.UsageByModel()
	if err == nil {
		emitUsage(ch, rows)
	}
	keys, err := d.Store.ListKeys()
	if err != nil {
		return
	}
	for _, k := range keys {
		ch <- prometheus.MustNewConstMetric(keyRequests, prometheus.CounterValue, float64(k.RequestCount), label(k.Prefix), label(k.Name))
	}
}

func emitUsage(ch chan<- prometheus.Metric, rows []store.MetricsUsage) {
	for _, u := range rows {
		model, backend, key := label(u.Model), label(u.Backend), label(u.Key)
		ch <- prometheus.MustNewConstMetric(usageRequests, prometheus.CounterValue, float64(u.N), model, backend, key)
		emitToken(ch, model, backend, key, "prompt", u.Prompt)
		emitToken(ch, model, backend, key, "completion", u.Completion)
		emitToken(ch, model, backend, key, "cached", u.Cached)
		emitToken(ch, model, backend, key, "cache_write", u.CacheWrite)
		ch <- prometheus.MustNewConstMetric(usageCost, prometheus.CounterValue, nonNeg(u.Cost), model, backend, key)
		ch <- prometheus.MustNewConstMetric(usageSaved, prometheus.CounterValue, nonNeg(u.Saved), model, backend, key)
		ch <- prometheus.MustNewConstMetric(usagePrompt, prometheus.CounterValue, nonNeg(u.PromptUSD), model, backend, key)
		ch <- prometheus.MustNewConstMetric(usageDiscount, prometheus.CounterValue, nonNeg(u.Discount), model, backend, key)
		ch <- prometheus.MustNewConstMetric(usageBytes, prometheus.CounterValue, float64(u.Bytes), model, backend, key)
		ch <- prometheus.MustNewConstMetric(usageErrors, prometheus.CounterValue, float64(u.Errors), model, backend, key)
	}
}

func emitToken(ch chan<- prometheus.Metric, model, backend, key, kind string, n int64) {
	ch <- prometheus.MustNewConstMetric(usageTokens, prometheus.CounterValue, float64(n), model, backend, key, kind)
}

func nonNeg(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}
