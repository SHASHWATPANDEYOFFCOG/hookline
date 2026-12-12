"use client";
import dynamic from "next/dynamic";
import { PageHeader } from "@/components/common";
import { Card, Skeleton } from "@/components/ui/primitives";
import "@scalar/api-reference-react/style.css";

// Scalar is large; load it only on this page and only in the browser. The spec is the
// committed docs/api/openapi.yaml, copied to /openapi.yaml at build time (no CDN).
const ApiReference = dynamic(() => import("@scalar/api-reference-react").then((m) => m.ApiReferenceReact), {
  ssr: false,
  loading: () => <Skeleton className="h-96 w-full" />,
});

export function DocsView() {
  return (
    <>
      <PageHeader title="API reference" description="Rendered from the same OpenAPI contract the server is tested against." />
      <Card className="overflow-hidden">
        <ApiReference configuration={{ url: "/openapi.yaml", hideClientButton: true, withDefaultFonts: false, hideDarkModeToggle: true }} />
      </Card>
    </>
  );
}
