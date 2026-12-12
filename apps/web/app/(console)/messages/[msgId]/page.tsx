import type { Metadata } from "next";
import { MessageDetailView } from "@/components/views/message-detail";

export const metadata: Metadata = { title: "Message" };

export default function Page() {
  return <MessageDetailView />;
}
