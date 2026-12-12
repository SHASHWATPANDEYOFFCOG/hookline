// Copies the API contract into public/ so /docs renders exactly what the server is tested against.
import { copyFileSync, mkdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
const root = dirname(dirname(fileURLToPath(import.meta.url)));
mkdirSync(resolve(root, "public"), { recursive: true });
copyFileSync(resolve(root, "../../docs/api/openapi.yaml"), resolve(root, "public/openapi.yaml"));
