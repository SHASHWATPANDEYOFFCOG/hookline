// Form validation (react-hook-form + zod). Mirrors server-side rules so users get the same
// answer before submitting; the server remains the authority.
import { z } from "zod";

export const loginSchema = z.object({
  email: z.string().trim().min(1, "Email is required").email("Enter a valid email address"),
  password: z.string().min(1, "Password is required"),
});

export const signupSchema = z.object({
  email: z.string().trim().min(1, "Email is required").email("Enter a valid email address"),
  password: z.string().min(10, "Use at least 10 characters").max(256, "Use at most 256 characters"),
  tenant_name: z.string().trim().min(1, "Workspace name is required").max(200),
});

export const eventTypeName = /^[a-zA-Z0-9_.-]{1,100}$/;

export const eventTypeSchema = z.object({
  name: z
    .string()
    .trim()
    .regex(eventTypeName, "Letters, digits, '.', '_' or '-' (max 100)")
    .refine((v) => v !== "hookline.test", "hookline.test is reserved"),
  description: z.string().max(500).optional(),
});

export const appSchema = z.object({
  name: z.string().trim().min(1, "Name is required").max(200),
  external_uid: z.string().trim().max(200).optional(),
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
  url: z.string().trim().min(1, "URL is required"),
  description: z.string().max(500).optional(),
  rate_limit_per_sec: z.coerce.number().int("Whole numbers only").min(1, "Minimum 1").max(1000, "Maximum 1000"),
  event_type_filter: z.array(z.string()),
});

export const apiKeySchema = z.object({
  name: z.string().trim().min(1, "Name is required").max(200),
  scopes: z.array(z.enum(["messages:write", "messages:read", "config:read", "config:write"])).min(1, "Pick at least one scope"),
});

export const memberSchema = z.object({
  email: z.string().trim().email("Enter a valid email address"),
  role: z.enum(["owner", "admin", "developer", "viewer"]),
});

export const replaySchema = z
  .object({
    since: z.string().min(1, "Required"),
    until: z.string().min(1, "Required"),
    statuses: z.array(z.enum(["dead", "succeeded", "cancelled"])).min(1, "Pick at least one status"),
  })
  .refine((v) => new Date(v.since) < new Date(v.until), { message: "Start must be before end", path: ["until"] })
  .refine((v) => new Date(v.until).getTime() - new Date(v.since).getTime() <= 31 * 86_400_000, {
    message: "The window can be at most 31 days",
    path: ["until"],
  });
