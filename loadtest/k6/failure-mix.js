// Failure isolation: same as e2e-lag, but the app has one endpoint that fails 100%.
// Compare the healthy routes' lag with the e2e-lag baseline (docs/benchmarks/README.md).
export { options, setup, teardown, default } from "./e2e-lag.js";
