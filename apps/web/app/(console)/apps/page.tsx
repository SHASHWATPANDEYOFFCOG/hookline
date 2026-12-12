import type { Metadata } from "next";
import { AppsView } from "@/components/views/apps";

export const metadata: Metadata = { title: "Applications" };

export default function Page() {
  return <AppsView />;
}
