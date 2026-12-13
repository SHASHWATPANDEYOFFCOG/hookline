export declare class WebhookVerificationError extends Error {
}
export interface VerifyOptions {
    /** The raw request body exactly as received (string or bytes). Do not re-serialise JSON. */
    payload: string | Uint8Array;
    headers: Headers | Record<string, string | string[] | undefined>;
    /** Current secret, plus the previous one during a 24 h rotation window. */
    secrets: string[];
    /** Clock tolerance in seconds (default 300). */
    toleranceSeconds?: number;
    /** Override "now" (seconds) for tests. */
    nowSeconds?: number;
}
/** Throws WebhookVerificationError unless the delivery is authentic and fresh; returns the webhook-id. */
export declare function verifyWebhook(opts: VerifyOptions): Promise<string>;
