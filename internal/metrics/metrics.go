// Package metrics exposes Prometheus metrics for MikroLLM.
//
// Gauges describe the live process: backends, queues, keys, hub, HTTP in flight.
// Histograms and process-local counters reset when the process restarts;
// Prometheus rate() handles that. Token and money totals are counters read
// from SQLite (billing_model), so a restart does not zero the spend.
package metrics

import (
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/javded-itres/mikrollm/internal/domain"
	"github.com/javded-itres/mikrollm/internal/health"
	"github.com/javded-itres/mikrollm/internal/ports"
	"github.com/javded-itres/mikrollm/internal/queue"
	"github.com/javded-itres/mikrollm/internal/store"
)

// Namespace is the prefix of every MikroLLM metric.
const Namespace = "mikrollm"

// Peers is the hub catalog view used for peer gauges.
type Peers interface {
	Peers() (selfID string, peers []domain.HubPeer)
}

// RPMReader reports how many requests a key has used in the open minute.
type RPMReader interface {
	RPMUsed(id int64) int
}

// Deps are the live objects a scrape reads. Nil fields are skipped.
type Deps struct {
	Store   *store.Store
	Queue   *queue.Engine
	Health  *health.Checker
	Auth    RPMReader
	Hub     Peers
	Version string
}

var (
	registerOnce sync.Once
	scrapeMu     sync.Mutex
	global       *Collector

	up = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "up",
		Help:      "1 when the process serves GET /metrics.",
	})

	buildInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "build_info",
		Help:      "1 with the running build version in the version label.",
	}, []string{"version"})

	connections = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "connections_total",
		Help:      "Proxied requests by API key prefix. Resets on process start.",
	}, []string{"key"})

	requests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "requests_total",
		Help:      "Proxied backend requests. path is upstream; HTTP routes are mikrollm_http_requests_total. Resets on process start.",
	}, []string{"model", "backend", "path", "status"})

	requestDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: Namespace,
		Name:      "request_duration_seconds",
		Help:      "Latency of a proxied backend request.",
		Buckets:   []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300},
	}, []string{"model", "backend", "path"})

	modelUp = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "model_up",
		Help:      "1 when the alias is enabled.",
	}, []string{"model", "enabled"})

	modelInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "model_info",
		Help:      "1 for each configured alias. Labels describe media, load balancing, prompt cache, hub share and fallback.",
	}, []string{"model", "media", "lb", "prompt_cache", "shared", "fallback"})

	modelContext = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "model_max_context_tokens",
		Help:      "Configured max context of an alias. 0 means the gateway does not pin it.",
	}, []string{"model"})

	configuredModels = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "configured_models",
		Help:      "Number of configured aliases.",
	})

	loadedModels = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "loaded_models",
		Help:      "Models currently loaded in backend memory (Ollama /api/ps and similar). Cloud catalogs are not counted.",
	})

	backendUp = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backend_up",
		Help:      "1 when the backend is enabled and the last health probe succeeded.",
	}, []string{"backend", "kind", "enabled"})

	backendEnabled = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backend_enabled",
		Help:      "1 when the backend is enabled in config, whether or not the last probe succeeded.",
	}, []string{"backend", "kind"})

	backendLatency = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backend_probe_latency_seconds",
		Help:      "Latency of the last health probe.",
	}, []string{"backend", "kind"})

	backendAge = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backend_probe_age_seconds",
		Help:      "Seconds since the last health probe. Absent until the first probe.",
	}, []string{"backend", "kind"})

	backendInflight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backend_inflight",
		Help:      "Requests the proxy currently holds open on this backend.",
	}, []string{"backend", "kind"})

	backendCatalog = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backend_catalog_models",
		Help:      "Models the last probe saw on this backend. Not exported one series per catalog row.",
	}, []string{"backend", "kind"})

	backendLoaded = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backend_loaded_models",
		Help:      "Models resident in memory on this backend.",
	}, []string{"backend", "kind"})

	backendsHealthy = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "backends_healthy",
		Help:      "Enabled backends whose last probe succeeded.",
	})

	queueWaitingJobs = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_waiting_jobs",
		Help:      "Jobs waiting in the queue.",
	}, []string{"queue"})

	queueRunningJobs = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_running_jobs",
		Help:      "Jobs running in the queue.",
	}, []string{"queue"})

	queueWaitingBytes = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_waiting_bytes",
		Help:      "Bytes of waiting jobs.",
	}, []string{"queue"})

	queueRunningBytes = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_running_bytes",
		Help:      "Bytes of running jobs.",
	}, []string{"queue"})

	queueOldestWait = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_oldest_wait_seconds",
		Help:      "Age of the oldest waiting job.",
	}, []string{"queue"})

	queueStepUsage = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_step_usage",
		Help:      "Busy slots divided by the step cap (0–1, may exceed 1 if the cap changed).",
	}, []string{"queue", "step", "model"})

	queueStepBusy = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_step_busy",
		Help:      "In-flight jobs on a queue step.",
	}, []string{"queue", "step", "model"})

	queueStepCap = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_step_capacity",
		Help:      "Max concurrent jobs of a queue step.",
	}, []string{"queue", "step", "model"})

	queueStepUp = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_step_up",
		Help:      "1 when the step alias still routes to a backend.",
	}, []string{"queue", "step", "model"})

	queueJobs = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_jobs",
		Help:      "Queue jobs still stored, by status (waiting, running, done, error, dropped, overflow, canceled).",
	}, []string{"queue", "status"})

	queueLimitJobs = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_limit_jobs",
		Help:      "MIKROLLM_QUEUE_MAX_JOBS. Older waiting jobs are dropped above this.",
	})

	queueLimitBytes = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_limit_bytes",
		Help:      "MIKROLLM_QUEUE_MAX_BYTES.",
	})

	queueLimitWait = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "queue_limit_wait_seconds",
		Help:      "MIKROLLM_QUEUE_MAX_WAIT in seconds.",
	})

	apiKeys = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "api_keys",
		Help:      "Virtual API keys by enabled flag.",
	}, []string{"enabled"})

	apiKeyRPM = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "api_key_rpm_limit",
		Help:      "Per-key requests-per-minute limit. 0 means unlimited.",
	}, []string{"key", "name"})

	apiKeyRPMUsed = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "api_key_rpm_used",
		Help:      "Requests counted in the current one-minute RPM window.",
	}, []string{"key", "name"})

	apiKeyLastUsed = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "api_key_last_used_seconds",
		Help:      "Seconds since the key was last used. Absent until the first use.",
	}, []string{"key", "name"})

	billingRequests = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "billing_requests",
		Help:      "Requests in a UTC billing window: hour, day, or all. hour and day drop at the boundary.",
	}, []string{"window"})

	billingTokens = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "billing_tokens",
		Help:      "Tokens in a UTC billing window. type is prompt, completion, cached, or cache_write.",
	}, []string{"window", "type"})

	billingCost = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "billing_usage_cost_usd",
		Help:      "Billed USD in a UTC window (usage.cost). Not the cache discount.",
	}, []string{"window"})

	billingSaved = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "billing_saved_usd",
		Help:      "USD saved by prompt cache in a UTC window.",
	}, []string{"window"})

	billingBytes = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "billing_bytes_out",
		Help:      "Response bytes in a UTC billing window.",
	}, []string{"window"})

	billingErrors = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "billing_errors",
		Help:      "Proxied responses with HTTP status >= 400 in a UTC window.",
	}, []string{"window"})

	promptCache = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "prompt_cache",
		Help:      "1 for the global prompt-cache mode (off, auto, on).",
	}, []string{"mode"})

	hubEnabled = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "hub_enabled",
		Help:      "1 when this node participates in the hub.",
	})

	hubPeers = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "hub_peers",
		Help:      "Hub peers by online state. 0 when the hub is off.",
	}, []string{"online"})

	hubPeerAliases = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "hub_peer_aliases",
		Help:      "Aliases announced by hub peers.",
	})

	hubCap = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "hub_cap",
		Help:      "Hub concurrency cap this node announces.",
	}, []string{"kind"})

	hubPublish = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "hub_publish",
		Help:      "1 when MCP or A2A names are published to the hub.",
	}, []string{"kind"})

	policies = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "security_policies",
		Help:      "Guardrail policies by enabled flag.",
	}, []string{"enabled"})

	mcpUpstreams = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "mcp_upstreams",
		Help:      "Configured MCP upstreams by enabled flag.",
	}, []string{"enabled"})

	a2aAgents = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "a2a_agents",
		Help:      "Registered A2A agents by enabled flag.",
	}, []string{"enabled"})

	a2aGroups = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "a2a_groups",
		Help:      "A2A groups on this gateway.",
	})

	a2aMessages = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "a2a_messages",
		Help:      "Stored A2A dialogue rows by status.",
	}, []string{"status"})

	ollamaJobs = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "ollama_jobs",
		Help:      "Model pull and load jobs by status and kind.",
	}, []string{"status", "kind"})

	sqliteBytes = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "sqlite_size_bytes",
		Help:      "SQLite database size (page_count * page_size), not including the WAL file.",
	})

	fallbacks = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "fallbacks_total",
		Help:      "Times a request moved from one alias to its fallback alias.",
	}, []string{"model", "fallback"})

	guardrails = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "guardrail_blocked_total",
		Help:      "Requests blocked by a guardrail policy.",
	}, []string{"policy"})

	rateLimited = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "rate_limited_total",
		Help:      "API key requests rejected by the per-key RPM limit.",
	}, []string{"key"})

	adminLogins = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "admin_login_total",
		Help:      "Admin and MCP password checks. result is ok or fail.",
	}, []string{"result"})

	httpInflight = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: Namespace,
		Name:      "http_inflight",
		Help:      "HTTP requests currently being handled, including the scrape itself.",
	})

	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "http_requests_total",
		Help:      "HTTP requests by method, collapsed route and status. Resets on process start.",
	}, []string{"method", "route", "status"})

	httpDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: Namespace,
		Name:      "http_request_duration_seconds",
		Help:      "HTTP handler latency, including time spent in the queue.",
		Buckets:   []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300},
	}, []string{"method", "route"})

	httpResponseBytes = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "http_response_bytes_total",
		Help:      "Bytes written to HTTP clients.",
	}, []string{"method", "route"})

	httpRequestBytes = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: Namespace,
		Name:      "http_request_bytes_total",
		Help:      "Request body bytes from Content-Length when the client sent it.",
	}, []string{"method", "route"})
)

// Collector refreshes gauges and emits SQLite-backed counters.
type Collector struct {
	mu   sync.Mutex
	deps Deps
}

// RegisterCollector registers every metric once and returns the process collector.
// Later calls return the same collector.
func RegisterCollector() *Collector {
	registerOnce.Do(func() {
		global = &Collector{}
		prometheus.MustRegister(
			global,
			up, buildInfo, connections, requests, requestDuration,
			modelUp, modelInfo, modelContext, configuredModels, loadedModels,
			backendUp, backendEnabled, backendLatency, backendAge, backendInflight, backendCatalog, backendLoaded, backendsHealthy,
			queueWaitingJobs, queueRunningJobs, queueWaitingBytes, queueRunningBytes, queueOldestWait,
			queueStepUsage, queueStepBusy, queueStepCap, queueStepUp, queueJobs,
			queueLimitJobs, queueLimitBytes, queueLimitWait,
			apiKeys, apiKeyRPM, apiKeyRPMUsed, apiKeyLastUsed,
			billingRequests, billingTokens, billingCost, billingSaved, billingBytes, billingErrors,
			promptCache, hubEnabled, hubPeers, hubPeerAliases, hubCap, hubPublish,
			policies, mcpUpstreams, a2aAgents, a2aGroups, a2aMessages, ollamaJobs, sqliteBytes,
			fallbacks, guardrails, rateLimited, adminLogins,
			httpInflight, httpRequests, httpDuration, httpResponseBytes, httpRequestBytes,
		)
	})
	return global
}

// SetDeps replaces the objects read on the next scrape.
func (c *Collector) SetDeps(d Deps) {
	if c == nil {
		return
	}
	scrapeMu.Lock()
	c.mu.Lock()
	c.deps = d
	c.mu.Unlock()
	scrapeMu.Unlock()
}

func (c *Collector) snapshotDeps() Deps {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deps
}

// ServeHTTP refreshes gauges, then writes the Prometheus text format.
func (c *Collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.serve(w, r, Deps{}, false)
}

func (c *Collector) serve(w http.ResponseWriter, r *http.Request, d Deps, replace bool) {
	scrapeMu.Lock()
	defer scrapeMu.Unlock()
	if replace {
		c.mu.Lock()
		c.deps = d
		c.mu.Unlock()
	}
	c.snapshotLocked()
	promhttp.HandlerFor(prometheus.DefaultGatherer, promhttp.HandlerOpts{
		ErrorHandling: promhttp.ContinueOnError,
	}).ServeHTTP(w, r)
}

// Snapshot refreshes gauges. Safe to call on a timer and on each scrape.
func (c *Collector) Snapshot() {
	if c == nil {
		return
	}
	scrapeMu.Lock()
	defer scrapeMu.Unlock()
	c.snapshotLocked()
}

func (c *Collector) snapshotLocked() {
	up.Set(1)
	d := c.snapshotDeps()
	ver := d.Version
	if ver == "" {
		ver = "unknown"
	}
	buildInfo.Reset()
	buildInfo.WithLabelValues(ver).Set(1)
	if d.Store != nil {
		collectStore(d)
	}
	if d.Queue != nil {
		collectQueue(d.Queue)
	}
}

// RecordProxied counts one finished backend call. Money and tokens are stored
// in SQLite by store.Log and exported as mikrollm_usage_* counters.
func RecordProxied(prefix, model, backend string, status int, latency time.Duration) {
	model, backend, prefix = label(model), label(backend), label(prefix)
	connections.WithLabelValues(prefix).Inc()
	requests.WithLabelValues(model, backend, "upstream", strconv.Itoa(status)).Inc()
	if latency > 0 {
		requestDuration.WithLabelValues(model, backend, "upstream").Observe(latency.Seconds())
	}
}

// RecordFallback counts a credit or health fallback hop.
func RecordFallback(from, to string) {
	fallbacks.WithLabelValues(label(from), label(to)).Inc()
}

// RecordGuardrail counts a blocked guardrail.
func RecordGuardrail(policy string) {
	guardrails.WithLabelValues(label(policy)).Inc()
}

// RecordRateLimited counts an RPM rejection.
func RecordRateLimited(prefix string) {
	rateLimited.WithLabelValues(label(prefix)).Inc()
}

// RecordAdminLogin counts a password check.
func RecordAdminLogin(ok bool) {
	result := "fail"
	if ok {
		result = "ok"
	}
	adminLogins.WithLabelValues(result).Inc()
}

func label(s string) string {
	return storeLabel(s)
}

// storeLabel is assigned to store.metricLabel without an import cycle in tests.
// The real helper lives here so metrics does not export store's unexported name.
func storeLabel(s string) string {
	return clipLabel(s)
}

// Store wraps ports.Store and counts proxied calls.
type Store struct {
	ports.Store
}

// NewStore wraps st so each Log updates request counters.
func NewStore(st ports.Store) *Store {
	return &Store{Store: st}
}

// Log writes the request and updates process-local counters.
func (s *Store) Log(prefix, model, backend string, status int, latency time.Duration, bytesOut int64, u domain.TokenUsage) {
	s.Store.Log(prefix, model, backend, status, latency, bytesOut, u)
	RecordProxied(prefix, model, backend, status, latency)
}

func collectStore(d Deps) {
	st := d.Store
	if err := collectBackends(st, d.Health); err != nil {
		log.Printf("metrics backends: %v", err)
	}
	if err := collectModels(st, d.Health); err != nil {
		log.Printf("metrics models: %v", err)
	}
	if err := collectBilling(st); err != nil {
		log.Printf("metrics billing: %v", err)
	}
	collectKeys(st, d.Auth)
	collectOps(st)
	collectHub(st, d.Hub)
	sqliteBytes.Set(float64(st.SQLiteBytes()))
}

func boolOne(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func enabledLabel(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
