import { describe, expect, it } from "vitest";
import { apiKeySchema, endpointSchema, replaySchema, signupSchema, validateEndpointUrl, eventTypeSchema } from "../schemas";
import { breakerStatus, endpointStatus, outcomeOrder, outcomeStatus, successTone, taskDisplay, taskStatus } from "../status";
import { matchSequence } from "../use-shortcuts";

describe("status mapping", () => {
  it("gives every outcome a non-success tone except success", () => {
    for (const o of outcomeOrder) {
      const s = outcomeStatus(o);
      expect(s.label).not.toBe("");
      if (o === "success") expect(s.tone).toBe("success");
      else expect(s.tone).not.toBe("success");
    }
  });
  it("maps endpoint, breaker and task states to fixed meanings", () => {
    expect(endpointStatus("active").tone).toBe("success");
    expect(endpointStatus("paused").tone).toBe("paused");
    expect(endpointStatus("disabled").tone).toBe("disabled");
    expect(breakerStatus("open").tone).toBe("failing");
    expect(breakerStatus("half_open").tone).toBe("retrying");
    expect(taskStatus("dead").tone).toBe("failing");
    expect(taskStatus("succeeded").tone).toBe("success");
  });
  it("labels a pending task with attempts as retrying", () => {
    expect(taskDisplay("pending", 0).label).toBe("Pending");
    expect(taskDisplay("pending", 2).label).toBe("Retrying");
  });
  it("falls back safely for unknown values", () => {
    expect(endpointStatus("weird").tone).toBe("neutral");
    expect(outcomeStatus("weird").label).toBe("Unknown");
  });
  it("grades success rates", () => {
    expect(successTone(null)).toBe("neutral");
    expect(successTone(0.995)).toBe("success");
    expect(successTone(0.95)).toBe("retrying");
    expect(successTone(0.5)).toBe("failing");
  });
});

describe("form validation", () => {
  it("signup enforces server rules", () => {
    expect(signupSchema.safeParse({ email: "a@b.co", password: "short", tenant_name: "x" }).success).toBe(false);
    expect(signupSchema.safeParse({ email: "nope", password: "long-enough-pw", tenant_name: "x" }).success).toBe(false);
    expect(signupSchema.safeParse({ email: "a@b.co", password: "long-enough-pw", tenant_name: "Acme" }).success).toBe(true);
  });
  it("endpoint URL validation mirrors the SSRF policy", () => {
    expect(validateEndpointUrl("https://hooks.example.com/x")).toBeNull();
    expect(validateEndpointUrl("http://hooks.example.com/x")).toMatch(/https/);
    expect(validateEndpointUrl("https://127.0.0.1/x")).toMatch(/blocked/);
    expect(validateEndpointUrl("https://169.254.169.254/latest")).toMatch(/blocked/);
    expect(validateEndpointUrl("https://localhost/x")).toMatch(/blocked/);
    expect(validateEndpointUrl("https://user:pw@example.com/x")).toMatch(/Credentials/);
    expect(validateEndpointUrl("https://example.com:8443/x")).toMatch(/port/i);
    expect(validateEndpointUrl("not a url")).toMatch(/absolute/);
    expect(validateEndpointUrl("http://127.0.0.1:9000/hooks", true)).toBeNull();
  });
  it("rate limit bounds", () => {
    const base = { url: "https://x.io", event_type_filter: [] };
    expect(endpointSchema.safeParse({ ...base, rate_limit_per_sec: 0 }).success).toBe(false);
    expect(endpointSchema.safeParse({ ...base, rate_limit_per_sec: 1001 }).success).toBe(false);
    expect(endpointSchema.safeParse({ ...base, rate_limit_per_sec: "20" }).success).toBe(true);
  });
  it("event types and API keys", () => {
    expect(eventTypeSchema.safeParse({ name: "invoice.paid" }).success).toBe(true);
    expect(eventTypeSchema.safeParse({ name: "hookline.test" }).success).toBe(false);
    expect(eventTypeSchema.safeParse({ name: "has space" }).success).toBe(false);
    expect(apiKeySchema.safeParse({ name: "k", scopes: [] }).success).toBe(false);
    expect(apiKeySchema.safeParse({ name: "k", scopes: ["root"] }).success).toBe(false);
  });
  it("replay window must be ordered and at most 31 days", () => {
    expect(replaySchema.safeParse({ since: "2026-12-02T00:00", until: "2026-12-01T00:00", statuses: ["dead"] }).success).toBe(false);
    expect(replaySchema.safeParse({ since: "2026-10-01T00:00", until: "2026-12-01T00:00", statuses: ["dead"] }).success).toBe(false);
    expect(replaySchema.safeParse({ since: "2026-12-01T00:00", until: "2026-12-02T00:00", statuses: [] }).success).toBe(false);
    expect(replaySchema.safeParse({ since: "2026-12-01T00:00", until: "2026-12-02T00:00", statuses: ["dead"] }).success).toBe(true);
  });
});

describe("keyboard sequences", () => {
  it("matches single keys and g-sequences", () => {
    expect(matchSequence(["/"], "/")).toBe(true);
    expect(matchSequence(["x", "g", "a"], "g a")).toBe(true);
    expect(matchSequence(["g"], "g a")).toBe(false);
    expect(matchSequence(["g", "m"], "g a")).toBe(false);
  });
});
