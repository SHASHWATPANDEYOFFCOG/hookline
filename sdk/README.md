# Verify SDKs

Small, dependency-free helpers for the receiving side of a Hookline webhook. Both implement
[Standard Webhooks](https://www.standardwebhooks.com) verification: HMAC-SHA256 over
`{webhook-id}.{webhook-timestamp}.{raw body}`, constant-time comparison, a 5-minute timestamp
tolerance, and several secrets at once so a 24-hour secret rotation needs no downtime.

Delivery is at-least-once: store the `webhook-id` of each processed delivery and ignore repeats.

## Go

```bash
go get github.com/SHASHWATPANDEYOFFCOG/hookline/sdk/verify-go@main
```

```go
import verify "github.com/SHASHWATPANDEYOFFCOG/hookline/sdk/verify-go"

func handler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	// Current secret, plus the previous one while a rotation is in progress.
	if err := verify.Request(r, body, []string{os.Getenv("HOOKLINE_SECRET")}); err != nil {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	// ... deduplicate on r.Header.Get("webhook-id"), then process body ...
	w.WriteHeader(http.StatusNoContent)
}
```

## TypeScript (Node 22.6+, Deno, Bun, browsers, edge runtimes)

```bash
pnpm add "github:SHASHWATPANDEYOFFCOG/hookline#path:sdk/verify-ts"
```

The compiled JavaScript and type declarations are committed in `verify-ts/dist` (CI fails if
they drift from the source), so installing runs no build scripts. It is a single file with no
dependencies, so copying [`verify-ts/src/index.ts`](verify-ts/src/index.ts) into your project
works too.

```ts
import { verifyWebhook, WebhookVerificationError } from "@hookline/verify";

export async function POST(req: Request) {
  const payload = await req.text(); // the raw body: never re-serialise parsed JSON
  try {
    const id = await verifyWebhook({ payload, headers: req.headers, secrets: [process.env.HOOKLINE_SECRET!] });
    // ... deduplicate on id, then process payload ...
    return new Response(null, { status: 204 });
  } catch (err) {
    if (err instanceof WebhookVerificationError) return new Response("invalid signature", { status: 401 });
    throw err;
  }
}
```

## Tests

```bash
cd sdk/verify-go && go test ./...
cd sdk/verify-ts && node --test "test/*.test.ts"
```

Both suites check the published Standard Webhooks test vector, tampered bodies, expired and
future timestamps, and verification during a secret rotation.
