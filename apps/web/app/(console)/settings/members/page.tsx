import type { Metadata } from "next";
import { MembersView } from "@/components/views/settings";

export const metadata: Metadata = { title: "Members" };

export default function Page() {
  return <MembersView />;
}
