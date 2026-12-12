import type { Metadata } from "next";
import { ApiKeysView } from "@/components/views/settings";

export const metadata: Metadata = { title: "API keys" };

export default function Page() {
  return <ApiKeysView />;
}
