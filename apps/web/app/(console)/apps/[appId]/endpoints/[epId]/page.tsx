import type { Metadata } from "next";
import { EndpointDetailView } from "@/components/views/endpoint-detail";

export const metadata: Metadata = { title: "Endpoint" };

export default function Page() {
  return <EndpointDetailView />;
}
