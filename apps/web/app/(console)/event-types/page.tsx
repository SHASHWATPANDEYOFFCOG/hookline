import type { Metadata } from "next";
import { EventTypesView } from "@/components/views/event-types";

export const metadata: Metadata = { title: "Event types" };

export default function Page() {
  return <EventTypesView />;
}
