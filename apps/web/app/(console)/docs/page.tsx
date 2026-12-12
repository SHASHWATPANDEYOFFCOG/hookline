import type { Metadata } from "next";
import { DocsView } from "@/components/views/docs";

export const metadata: Metadata = { title: "API reference" };

export default function Page() {
  return <DocsView />;
}
