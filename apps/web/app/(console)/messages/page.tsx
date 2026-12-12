import type { Metadata } from "next";
import { MessagesView } from "@/components/views/messages";

export const metadata: Metadata = { title: "Messages" };

export default function Page() {
  return <MessagesView />;
}
