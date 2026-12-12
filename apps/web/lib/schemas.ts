// Form validation (react-hook-form + zod). Mirrors server-side rules so users get the same
// answer before submitting; the server remains the authority.
//
// Uses zod/mini (functional, tree-shakeable): the classic `zod` barrel shipped ~130 KiB of
// compressed JS to every page with a form (measured with `next analyze`, docs/benchmarks/frontend.md).
import * as z from "zod/mini";

const msg = (error: string) => ({ error });

export const loginSchema = z.object({
  email: z.string().check(z.minLength(1, msg("Email is required")), z.email(msg("Enter a valid email address"))),
  password: z.string().check(z.minLength(1, msg("Password is required"))),
});

export const signupSchema = z.object({
  email: z.string().check(z.minLength(1, msg("Email is required")), z.email(msg("Enter a valid email address"))),
  password: z.string().check(z.minLength(10, msg("Use at least 10 characters")), z.maxLength(256, msg("Use at most 256 characters"))),
  tenant_name: z.string().check(z.trim(), z.minLength(1, msg("Workspace name is required")), z.maxLength(200)),
});

export const eventTypeName = /^[a-zA-Z0-9_.-]{1,100}$/;

export const eventTypeSchema = z.object({
  name: z.string().check(
    z.trim(),
    z.regex(eventTypeName, msg("Letters, digits, '.', '_' or '-' (max 100)")),
    z.refine((v) => v !== "hookline.test", msg("hookline.test is reserved")),
  ),
  description: z.optional(z.string().check(z.maxLength(500))),
});

export const appSchema = z.object({
  name: z.string().check(z.trim(), z.minLength(1, msg("Name is required")), z.maxLength(200)),
  external_uid: z.optional(z.string().check(z.trim(), z.maxLength(200))),
});

/** validateEndpointUrl gives instant feedback; the server also SSRF-checks resolved IPs. */
export function validateEndpointUrl(raw: string, allowHttp = false): string | null {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return "Enter an absolute URL, e.g. https://example.com/webhooks";
  }
  if (u.protocol !== "https:" && !(allowHttp && u.protocol === "http:")) return "Use https://";
  if (u.username || u.password) return "Credentials in the URL are not allowed";
  if (u.port && u.port !== "443" && u.port !== "80" && !allowHttp) return "Only ports 80 and 443 are allowed";
  const host = u.hostname.toLowerCase();
  if (!allowHttp && (host === "localhost" || host.endsWith(".localhost") || /^(127\.|10\.|192\.168\.|169\.254\.|0\.)/.test(host) || host === "[::1]")) {
    return "Private, loopback and link-local addresses are blocked";
  }
  return null;
}

export const endpointSchema = z.object({
  url: z.string().check(z.trim(), z.minLength(1, msg("URL is required"))),
  description: z.optional(z.string().check(z.maxLength(500))),
  rate_limit_per_sec: z.coerce.number().check(
    z.refine((n) => Number.isInteger(n), msg("Whole numbers only")),
    z.gte(1, msg("Minimum 1")),
    z.lte(1000, msg("Maximum 1000")),
  ),
  event_type_filter: z.array(z.string()),
});

export const apiKeySchema = z.object({
  name: z.string().check(z.trim(), z.minLength(1, msg("Name is required")), z.maxLength(200)),
  scopes: z.array(z.enum(["messages:write", "messages:read", "config:read", "config:write"])).check(z.minLength(1, msg("Pick at least one scope"))),
});

export const memberSchema = z.object({
  email: z.string().check(z.email(msg("Enter a valid email address"))),
  role: z.enum(["owner", "admin", "developer", "viewer"]),
});

export const replaySchema = z
  .object({
    since: z.string().check(z.minLength(1, msg("Required"))),
    until: z.string().check(z.minLength(1, msg("Required"))),
    statuses: z.array(z.enum(["dead", "succeeded", "cancelled"])).check(z.minLength(1, msg("Pick at least one status"))),
  })
  .check(
    z.refine((v) => new Date(v.since) < new Date(v.until), { error: "Start must be before end", path: ["until"] }),
    z.refine((v) => new Date(v.until).getTime() - new Date(v.since).getTime() <= 31 * 86_400_000, {
      error: "The window can be at most 31 days",
      path: ["until"],
    }),
  );
