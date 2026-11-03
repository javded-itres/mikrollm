package metrics

import (
	"time"

	"github.com/javded-itres/mikrollm/internal/domain"
	"github.com/javded-itres/mikrollm/internal/health"
	"github.com/javded-itres/mikrollm/internal/queue"
	"github.com/javded-itres/mikrollm/internal/store"
)

func collectBackends(st *store.Store, h *health.Checker) error {
	backends, err := st.ListBackends()
	if err != nil {
		return err
	}
	var stat map[int64]domain.HostStatus
	if h != nil {
		stat = h.All()
	}
	backendUp.Reset()
	backendEnabled.Reset()
	backendLatency.Reset()
	backendAge.Reset()
	backendInflight.Reset()
	backendCatalog.Reset()
	backendLoaded.Reset()
	var healthy int
	loaded := map[string]struct{}{}
	now := time.Now()
	for _, b := range backends {
		name, kind := label(b.Name), label(b.Kind)
		en := enabledLabel(b.Enabled)
		backendEnabled.WithLabelValues(name, kind).Set(boolOne(b.Enabled))
		stt := stat[b.ID]
		up := b.Enabled && stt.Healthy
		if h == nil {
			up = b.Enabled
		}
		backendUp.WithLabelValues(name, kind, en).Set(boolOne(up))
		if up {
			healthy++
		}
		if stt.Latency > 0 {
			backendLatency.WithLabelValues(name, kind).Set(stt.Latency.Seconds())
		}
		if !stt.Checked.IsZero() {
			age := now.Sub(stt.Checked).Seconds()
			if age < 0 {
				age = 0
			}
			backendAge.WithLabelValues(name, kind).Set(age)
		}
		inflight := 0
		if h != nil {
			inflight = h.Conns(b.ID)
		}
		backendInflight.WithLabelValues(name, kind).Set(float64(inflight))
		backendCatalog.WithLabelValues(name, kind).Set(float64(len(stt.Models)))
		backendLoaded.WithLabelValues(name, kind).Set(float64(len(stt.Running)))
		for _, m := range stt.Running {
			if m != "" {
				loaded[m] = struct{}{}
			}
		}
	}
	backendsHealthy.Set(float64(healthy))
	loadedModels.Set(float64(len(loaded)))
	return nil
}

func collectModels(st *store.Store, h *health.Checker) error {
	models, err := st.ListModels()
	if err != nil {
		return err
	}
	modelUp.Reset()
	modelInfo.Reset()
	modelContext.Reset()
	configuredModels.Set(float64(len(models)))
	if h == nil {
		loadedModels.Set(0)
	}
	for _, m := range models {
		alias := label(m.Alias)
		en := enabledLabel(m.Enabled)
		modelUp.WithLabelValues(alias, en).Set(boolOne(m.Enabled))
		media := domain.JoinMedia(m.Media)
		modelInfo.WithLabelValues(alias, label(media), label(m.LBPolicy), label(m.PromptCache), enabledLabel(m.HubShare), label(m.Fallback)).Set(1)
		modelContext.WithLabelValues(alias).Set(float64(m.MaxContext))
	}
	return nil
}

func collectBilling(st *store.Store) error {
	now := time.Now().UTC()
	hourStart := now.Truncate(time.Hour)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	windows := []struct {
		name string
		from time.Time
		to   time.Time
	}{
		{"hour", hourStart, hourStart.Add(time.Hour)},
		{"day", dayStart, dayStart.Add(24 * time.Hour)},
		{"all", time.Time{}, time.Time{}},
	}
	billingRequests.Reset()
	billingTokens.Reset()
	billingCost.Reset()
	billingSaved.Reset()
	billingBytes.Reset()
	billingErrors.Reset()
	for _, w := range windows {
		sum, err := st.BillingSince(w.from, w.to)
		if err != nil {
			return err
		}
		billingRequests.WithLabelValues(w.name).Set(float64(sum.N))
		billingTokens.WithLabelValues(w.name, "prompt").Set(float64(sum.Prompt))
		billingTokens.WithLabelValues(w.name, "completion").Set(float64(sum.Completion))
		billingTokens.WithLabelValues(w.name, "cached").Set(float64(sum.Cached))
		billingTokens.WithLabelValues(w.name, "cache_write").Set(float64(sum.CacheWrite))
		billingCost.WithLabelValues(w.name).Set(sum.Cost)
		billingSaved.WithLabelValues(w.name).Set(sum.Saved)
		billingBytes.WithLabelValues(w.name).Set(float64(sum.Bytes))
		billingErrors.WithLabelValues(w.name).Set(float64(sum.Errors))
	}
	mode := label(st.PromptCacheMode())
	promptCache.Reset()
	promptCache.WithLabelValues(mode).Set(1)
	return nil
}

func collectKeys(st *store.Store, keys RPMReader) {
	list, err := st.ListKeys()
	if err != nil {
		return
	}
	apiKeys.Reset()
	apiKeyRPM.Reset()
	apiKeyRPMUsed.Reset()
	apiKeyLastUsed.Reset()
	var on, off int
	now := time.Now()
	for _, k := range list {
		if k.Enabled {
			on++
		} else {
			off++
		}
		prefix, name := label(k.Prefix), label(k.Name)
		apiKeyRPM.WithLabelValues(prefix, name).Set(float64(k.RPM))
		used := 0
		if keys != nil && k.RPM > 0 {
			used = keys.RPMUsed(k.ID)
		}
		apiKeyRPMUsed.WithLabelValues(prefix, name).Set(float64(used))
		if k.LastUsedAt != nil {
			age := now.Sub(*k.LastUsedAt).Seconds()
			if age < 0 {
				age = 0
			}
			apiKeyLastUsed.WithLabelValues(prefix, name).Set(age)
		}
	}
	apiKeys.WithLabelValues("1").Set(float64(on))
	apiKeys.WithLabelValues("0").Set(float64(off))
}

func collectOps(st *store.Store) {
	en, dis := st.CountByEnabled("security_policies")
	policies.Reset()
	policies.WithLabelValues("1").Set(float64(en))
	policies.WithLabelValues("0").Set(float64(dis))

	en, dis = st.CountByEnabled("mcp_upstreams")
	mcpUpstreams.Reset()
	mcpUpstreams.WithLabelValues("1").Set(float64(en))
	mcpUpstreams.WithLabelValues("0").Set(float64(dis))

	en, dis = st.CountByEnabled("a2a_upstreams")
	a2aAgents.Reset()
	a2aAgents.WithLabelValues("1").Set(float64(en))
	a2aAgents.WithLabelValues("0").Set(float64(dis))

	a2aGroups.Set(float64(st.CountOne(`SELECT COUNT(*) FROM a2a_groups`)))

	a2aMessages.Reset()
	for _, row := range st.CountGrouped(`SELECT status, '', COUNT(*) FROM a2a_messages GROUP BY status`) {
		a2aMessages.WithLabelValues(label(row.A)).Set(float64(row.N))
	}

	ollamaJobs.Reset()
	for _, row := range st.CountGrouped(`SELECT status, kind, COUNT(*) FROM ollama_jobs GROUP BY status, kind`) {
		ollamaJobs.WithLabelValues(label(row.A), label(row.B)).Set(float64(row.N))
	}

	queueJobs.Reset()
	queueWaitingJobs.Reset()
	queueRunningJobs.Reset()
	queueWaitingBytes.Reset()
	queueRunningBytes.Reset()
	queueOldestWait.Reset()
	for _, row := range mustQueue(st) {
		q, status := label(row.Queue), label(row.Status)
		queueJobs.WithLabelValues(q, status).Set(float64(row.N))
		switch row.Status {
		case domain.QueueWaiting:
			queueWaitingJobs.WithLabelValues(q).Set(float64(row.N))
			queueWaitingBytes.WithLabelValues(q).Set(float64(row.Bytes))
			queueOldestWait.WithLabelValues(q).Set(row.Oldest.Seconds())
		case domain.QueueRunning:
			queueRunningJobs.WithLabelValues(q).Set(float64(row.N))
			queueRunningBytes.WithLabelValues(q).Set(float64(row.Bytes))
		}
	}
}

func mustQueue(st *store.Store) []store.QueueLoad {
	rows, err := st.QueueLoad()
	if err != nil {
		return nil
	}
	return rows
}

func collectHub(st *store.Store, peers Peers) {
	cfg, err := st.HubSettings()
	hubEnabled.Set(0)
	hubPeers.Reset()
	hubPeerAliases.Set(0)
	hubCap.Reset()
	hubPublish.Reset()
	if err != nil {
		return
	}
	hubEnabled.Set(boolOne(cfg.Enabled))
	caps := cfg.Caps.Norm()
	hubCap.WithLabelValues("chat").Set(float64(caps.Chat))
	hubCap.WithLabelValues("images").Set(float64(caps.Images))
	hubCap.WithLabelValues("videos").Set(float64(caps.Videos))
	hubPublish.WithLabelValues("mcp").Set(boolOne(cfg.Enabled && cfg.ShareMCP))
	hubPublish.WithLabelValues("a2a").Set(boolOne(cfg.Enabled && cfg.ShareA2A))
	var online, offline, aliases int
	if cfg.Enabled && peers != nil {
		_, list := peers.Peers()
		for _, p := range list {
			if p.Online {
				online++
			} else {
				offline++
			}
			aliases += len(p.Aliases)
		}
	}
	hubPeers.WithLabelValues("1").Set(float64(online))
	hubPeers.WithLabelValues("0").Set(float64(offline))
	hubPeerAliases.Set(float64(aliases))
}

func collectQueue(q *queue.Engine) {
	lim := q.Limits()
	queueLimitJobs.Set(float64(lim.MaxJobs))
	queueLimitBytes.Set(float64(lim.MaxBytes))
	queueLimitWait.Set(lim.MaxWait.Seconds())

	snap := q.Snapshot()
	queueStepUsage.Reset()
	queueStepBusy.Reset()
	queueStepCap.Reset()
	queueStepUp.Reset()
	for _, v := range snap {
		for i, step := range v.Steps {
			name := label(v.Name)
			idx := strconvI(i)
			model := label(step.Alias)
			usage := 0.0
			if step.Cap > 0 {
				usage = float64(step.Busy) / float64(step.Cap)
			}
			queueStepUsage.WithLabelValues(name, idx, model).Set(usage)
			queueStepBusy.WithLabelValues(name, idx, model).Set(float64(step.Busy))
			queueStepCap.WithLabelValues(name, idx, model).Set(float64(step.Cap))
			queueStepUp.WithLabelValues(name, idx, model).Set(boolOne(step.Healthy))
		}
	}
}

func strconvI(i int) string {
	return itoa(i)
}
