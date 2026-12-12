"use client";
// Recharts is the heaviest client dependency; load it after first paint behind placeholders
// with the charts' exact heights so nothing shifts when they arrive (CLS).
import dynamic from "next/dynamic";
import { Skeleton } from "./ui/primitives";

export const LazyOutcomeChart = dynamic(() => import("./charts").then((m) => m.OutcomeChart), {
  ssr: false,
  loading: () => <Skeleton className="h-64 w-full" />,
});

export const LazySuccessLatencyCharts = dynamic(() => import("./charts").then((m) => m.SuccessLatencyCharts), {
  ssr: false,
  loading: () => <Skeleton className="h-54 w-full" />,
});
