# ADR-004: Direct AI provider abstraction with selective, validated interpretation

Status: Proposed | Date: 2026-12-20
Spec/plan: [spec.md](spec.md) / [plan.md](plan.md) | Owner/review: agent draft for maintainer review | Rules: NH-03, NH-04, NH-06, BE-05

## Context and options

The existing Assistant is a JSON proxy to one configurable URL with no API-key
storage, model/provider configuration, image input, structured output, budgets,
or retry policy. The task explicitly requires flexibility across providers and
direct NodeHerder→provider communication without depending on `llmproxy` or
OpenCode. Coding-agent subscriptions are not application API entitlements.
Local VLMs are not practical on the low-spec target host.

Options:

1. Keep using the Assistant URL proxy for vision.
2. Depend on a central external gateway/proxy/OpenCode.
3. Add narrow direct Go provider adapters in the backend, with configuration,
   encrypted keys, strict validation, selective async invocation, and a
   provider-agnostic request contract.

## Decision

Adopt **option 3**.

- **Provider adapters:** direct HTTP adapters for provider APIs (initial
  candidates: OpenAI, Google Gemini, Anthropic; optional OpenAI-compatible/
  self-hosted endpoint and OpenRouter). Each adapter maps a narrow normalized
  request/response; no single provider's schema leaks into domain/UI.
- **Configuration:** task→provider/model mapping, enabled/disabled per feature/
  camera, timeout/retry caps, concurrency/rate limits, daily/monthly budget,
  max image count/size/detail; provider/model IDs and prices stay configurable
  and are not hard-coded as permanent assumptions.
- **Secrets:** API keys stored in encrypted custody (ADR-003), write-only via
  UI/API, never in `VITE_*`, browser storage, logs, errors, or response bodies.
- **Selective invocation:** only asynchronous jobs after a qualifying event/
  session; input is a bounded structured summary plus a small number of
  downscaled keyframes (not raw video/every frame). Deduplicate/cache by target
  and input hash; no frame-loop AI calls. AI is optional/degraded without
  affecting local CV/automations.
- **Validation:** every response is bounded, JSON/schema/range validated, and
  treated as untrusted text; render escaped plain text, never `v-html`, and
  never map model output directly to device commands. Store provider/model/
  prompt version, input refs/hash, usage/cost, status, latency.
- **Destination policy:** public provider endpoints use explicit HTTPS allow/
  review; self-hosted/local endpoints require an operator-configured private
  destination allowlist. Do not reuse the public-only integration HTTP client
  unchanged, and do not permit arbitrary user-supplied URLs.
- **Operations:** worker-owned jobs, bounded queue, context timeouts, retry
  only transient errors with backoff, circuit breaker/provider health, sanitized
  failure categories, and budget refusal. Record usage/health in system health;
  no secrets or household payloads in logs/metrics.
- **Coding-agent/API distinction:** document that interactive coding-agent
  subscriptions do not provide application inference keys; users must configure
  API access or an explicit self-hosted endpoint.

## Consequences

- Multiple adapters and contract tests must be maintained as provider APIs
  evolve; provider/model/price verification belongs in Phase 6 research.
- Enabling cloud AI sends selected household images/text to a third party;
  explicit opt-in, minimization, retention/zero-training review, and privacy
  documentation are prerequisites. No cloud call occurs by default.
- Local VLMs remain optional future adapters requiring separate hardware; not
  part of MVP acceptance.
- The Assistant feature remains independent unless a later spec migrates it;
  this ADR creates no dependency on it or on any gateway/coding-agent runtime.
