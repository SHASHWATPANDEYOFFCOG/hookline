import type { Metadata } from "next";
import { AppDetailView } from "@/components/views/app-detail";

export const metadata: Metadata = { title: "Application" };

export default function Page() {
  return <AppDetailView />;
}
