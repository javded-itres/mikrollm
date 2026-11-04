# Queue Overflow Routing as a Separate Seam (Design Finding)

**English** · [Русский](ru/design/queue-overflow-seam.md)

| Field | Value |
|---|---|
| **Author** | MikraLLM architecture review (improve-codebase-architecture) |
| **Date** | 2026-11-03 |
| **Status** | Implemented (commit `5ace0a5`) |
| **Module** | `github.com/javded-itres/mikrollm/internal/queue` |
| **Scope** | `Engine.Handle` → `Engine.handle` overflow block (`internal/queue/engine.go`) |
| **Skill** | `improve-codebase-architecture` (deepen a small module behind a seam) |

---

## Summary

`internal/queue/engine.go` is a single ~200-line module: admission, slotting, the waiter/`select` loop, `dispatch`/`pickStep`, and the **overflow routing** block. The overflow block is a distinct, cohesive chunk of logic (create a `QueueOverflow` job, recurse into the overflow alias, or `router.Forward`, then record the outcome). Today it lives **inline** inside `handle`, which also owns the `http.ResponseWriter` + waiter machinery. The finding is to extract the overflow block behind a seam — an `OverflowRouter` interface and an `Engine.tryOverflow` method — so the routing logic is independently testable and `handle` shrinks.

This is a **deepening** of an existing module (per the skill): no new subsystem, no new dependency, no behaviour change. The seam is the lever; the goal is testability and navigability, not a feature.

---

## Background & Motivation

### Current state

The chat chain (from `docs/design-request-cache.md`):

```
POST /v1/chat/completions
        │
        ▼
proxy.forward          // auth, ReadAll 32MiB, model, TouchKey
        │
        ├─ queues.Lookup(model) ──► queue.Engine.Handle  // admission + slot + wait
        │                                    │
        │                          Engine.handle:
        │                            ├─ size + enabled checks
        │                            ├─ overflow block  ◄── THIS BLOCK
        │                            ├─ InsertQueueJob + waiter (select ctx/done)
        │                            └─ dispatch / pickStep
        │                                    │
        │                          Engine.run: Forward(..., wt.job.AssignedModel)
        └──────────────────────────► Proxy.Forward
```

The overflow block (approx. lines 113–160 of `engine.go`) is ~40 lines, self-contained, and follows a clean decision tree:

```go
if q.OverflowAfter > 0 && waiting >= q.OverflowAfter && q.OverflowAlias != "" && q.OverflowAlias != alias {
    j := e.newJob(q, alias, k, path, body)
    j.Status = domain.QueueOverflow
    j.AssignedModel = q.OverflowAlias
    now := time.Now().UTC()
    j.StartedAt = &now
    _ = e.st.InsertQueueJob(j)

    if _, ok := e.Lookup(q.OverflowAlias); ok {
        // path A — recurse
        e.handle(ctx, w, k, path, body, q.OverflowAlias, depth+1)
        ...
        return
    }
    // path B — forward
    backend, provider, status, ferr := e.router.Forward(ctx, w, k, path, body, q.OverflowAlias)
    ...
    if ferr != nil && status == 0 { j.Status = domain.QueueError; j.Error = ferr.Error() }
    else if status >= 400 { j.Status = domain.QueueError }
    else { j.Status = domain.QueueDone }
    ...
    return
}
```

Four responsibilities are packed together:
1. **Overflow decision** — `q.OverflowAfter`, `Waiting`, alias liveness.
2. **Job creation** — `QueueOverflow` + `AssignedModel = OverflowAlias` + `StartedAt`.
3. **Branching** — recurse (`handle`) vs. `router.Forward`.
4. **Outcome recording** — `FinishedAt`, `AssignedBackend`, `Provider`, final status (`QueueOverflow`/`QueueError`/`QueueDone`).

### Pain points

1. **Untestable in isolation.** The block is inline in `handle`, which needs a live `http.ResponseWriter`, a `waiter`, and a context. To exercise the overflow chain (overflow → recurse → forward → status) you must drive `handle` end-to-end with a full HTTP exchange — no unit test can cover each branch.
2. **Wrong caller for recursion.** Overflow calls `e.handle` recursively (passing a fresh alias), not `e.Handle`. The public entry is `Handle`, so overflow silently reaches into the private `handle(ctx, …, depth+1)`. That is a seam smell: the recursion crosses a method boundary it should own.
3. **`handle` is ~110 lines.** It mixes admission, slotting, waiting, and overflow. Each of those is a distinct concept; folding them into one method hides the overflow logic and makes `handle` a place where an AI (or a dev) has to read past the waiter machinery to find the overflow tree.
4. **Hot spot.** Overflow appears in `pkg:internal/queue` and in `pkg:internal/proxy` (metrics) and in the A2A hub relay — the queue overflow path is one of the most-changed areas in history, yet it is the least-isolated.

### Why now

The skill's core move is *deepening a small module behind a seam* so the logic becomes easier to test and navigate. The overflow block is exactly that: small, cohesive, currently hidden. Extracting it costs nothing in behaviour and buys:

- a unit-testable seam (`tryOverflow` with a mock `OverflowRouter`),
- a shorter, single-purpose `handle`,
- a natural place for future overflow policy (e.g. per-`Waiting` thresholds, alias fallback chains).

---

## Goals & Non-Goals

### Goals

- Extract the overflow block into a private `Engine.tryOverflow` method behind an `OverflowRouter` interface in the same package.
- `tryOverflow` owns the overflow decision, job creation, recursion-vs-forward branch, and outcome recording — all of it, including the recursive `handle` call.
- `handle` calls `tryOverflow` in place of the inline block; nothing else in `handle` changes.
- Existing overflow tests keep passing; add unit tests for the new seam (each branch, no HTTP).

### Non-Goals

- No change to overflow **behaviour**, thresholds, or status semantics.
- No new dependencies, no new subsystem, no new env vars.
- No refactor of the waiter/`select`/`dispatch` machinery.
- No changes to `proxy`, `store`, or `domain` beyond what the seam needs.

---

## Proposal

### Interface

```go
// internal/queue/engine.go

// OverflowRouter is the seam for the overflow routing block. It owns the
// decision, job creation, recursion/forward branch, and outcome recording.
type OverflowRouter interface {
    TryOverflow(ctx context.Context, w http.ResponseWriter, k domain.APIKey,
        path, body string, q domain.Queue, depth int) (done bool, err error)
}
```

`done` reports whether the response was written (so `handle` returns without touching the waiter). `err` carries a non-nil `ferr` from `router.Forward` for the `QueueError` path.

### Method

```go
func (e *Engine) tryOverflow(ctx context.Context, w http.ResponseWriter,
    k domain.APIKey, path, body string, q domain.Queue, depth int) (bool, error) {

    j := e.newJob(q, q.Alias, k, path, body)
    j.Status = domain.QueueOverflow
    j.AssignedModel = q.OverflowAlias
    now := time.Now().UTC()
    j.StartedAt = &now
    _ = e.st.InsertQueueJob(j)

    if _, ok := e.Lookup(q.OverflowAlias); ok {
        if done, err := e.handle(ctx, w, k, path, body, q.OverflowAlias, depth+1); done {
            e.markOverflow(j)
            return true, err
        }
        e.markOverflow(j)
        return true, nil
    }

    backend, provider, status, ferr := e.router.Forward(ctx, w, k, path, body, q.OverflowAlias)
    e.markOutcome(j, backend, provider, status, ferr)
    return true, ferr
}
```

`markOutcome` folds the four-line outcome recording (finish, assign backend/provider, clear body, status) into one helper — the seam's own detail.

### Wiring

`handle` replaces the inline block with a single call:

```go
if q.OverflowAfter > 0 && waiting >= q.OverflowAfter && q.OverflowAlias != "" && q.OverflowAlias != alias {
    if done, _ := e.tryOverflow(ctx, w, k, path, body, q, depth); done {
        return
    }
}
```

The `OverflowRouter` can be satisfied by the `Engine` itself (`e.tryOverflow`), by a standalone struct, or by a mock in tests. No other package changes.

### Tests

- `tryOverflow` recursion branch (alias lyes) → `done=true`, status `QueueOverflow`.
- `tryOverflow` forward branch (alias dead) → `done=true`, status from `router.Forward`.
- `router.Forward` returns `status>=400` → `QueueError`.
- `router.Forward` returns error → `QueueError` with `j.Error`.
- Existing `engine_test.go` / `proxy`/`admin` overflow checks keep passing unchanged.

---

## Impact & Effort

| Axis | Assessment |
|---|---|
| **Modules touched** | `internal/queue` only (`engine.go`, `engine_test.go`) |
| **Behaviour change** | None (identical decision tree) |
| **Backwards compat** | Full — public API (`Handle`, `Lookup`, env) untouched |
| **Effort** | Small — ~one focused PR: interface + method + helper + tests |
| **Risk** | Low — mechanical extraction; tests gate the seam |

---

## Open Questions

1. **Who owns the seam?** Engine itself (`e.tryOverflow`) vs. a separate `OverflowRouter` struct. The skill leans toward a *separate* struct for clearer ownership — but that needs the `Engine` to pass itself (`e`) into the router for the recursive `handle` call.
2. **Return value.** `done bool` vs. a richer result. `done` is enough for the current use; revisit if overflow policy grows (alias fallback chains).
3. **Naming.** `tryOverflow` vs. `resolveOverflow` vs. `routeOverflow`.

---

## Next Steps

1. Confirm the seam owner (Q1) and return value (Q2).
2. Extract `tryOverflow` + `markOutcome`; replace the inline block in `handle`.
3. Add unit tests for each branch.
4. `make test`; keep existing overflow coverage green.

---

## Done (implemented in `5ace0a5`)

The seam is extracted and live. Divergences from the proposal above:

- **Return value.** `tryOverflow` returns a single `bool` (`done`) rather than `(bool, error)` — `handle` only needs the `done` signal and the outcome is already written to the job record, so the extra `err` was dropped.
- **No `OverflowRouter` interface.** The seam is the private `Engine.tryOverflow` method (owner = Engine itself), not a separate `OverflowRouter` struct. The recursive `handle` call stays on the `Engine`, so no self-passing is required.
- **`markOutcome` is a pure helper.** It owns just the status resolution (the fourth responsibility) and is unit-tested directly (`TestMarkOutcome`, all three branches). The job creation / recursion-vs-forward branch live entirely inside `tryOverflow`.
- **Guard preserved.** `depth > 2` (original behaviour) becomes the overflow-loop guard; nothing else changed.

Result: `handle` shrinks (~110 → ~70 lines), the overflow block is behind a single seam, and the full overflow chain keeps passing through the existing `TestQueueOverflowAfterWaiting` while `TestMarkOutcome` covers the pure status logic in isolation.
