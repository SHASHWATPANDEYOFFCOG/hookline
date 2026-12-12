# Roadmap

## Done (verified in this environment)
Phases 0–3 backend, API contract, console, SDKs, benchmarks, docs — see PROGRESS.md for evidence.

## Next (needs the owner's environment)
1. Install Docker Desktop → run `make up`, real-Redis integration tests (`TEST_REDIS_URL`), chaos scripts with Compose (Redis stop, PostgreSQL restart).
2. Push to GitHub → CI green (go, integration, contract, web, e2e, security, images).
3. VM + DNS → `docs/deploy.md`, public HTTPS URL, restore test, demo video.
4. Re-run Lighthouse and k6 on the target VM (laptop numbers are noisy).

## Later (designed)
- SSE for live attempt markers on the message timeline.
- `kid`-based JWT key set; background re-wrap job for master-key rotation.
- Per-tenant fair claiming; strict per-endpoint FIFO mode.
- Consumer portal with signed magic links (spec stretch).
