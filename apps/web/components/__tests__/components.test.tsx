import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api/client";
import { endpointStatus, outcomeStatus } from "@/lib/status";
import { JsonViewer } from "../json-viewer";
import { KpiCard } from "../kpi-card";
import { ErrorState } from "../states";
import { StatusBadge } from "../status-badge";

describe("StatusBadge", () => {
  it("always renders a text label next to the colour", () => {
    render(<StatusBadge info={endpointStatus("paused")} />);
    const badge = screen.getByText("Paused");
    expect(badge.closest("[data-tone]")).toHaveAttribute("data-tone", "paused");
    expect(badge.closest("[data-tone]")?.querySelector("svg")).not.toBeNull();
  });
  it("keeps the label for screen readers in compact mode", () => {
    render(<StatusBadge info={outcomeStatus("timeout")} compact />);
    expect(screen.getByText("Timeout")).toHaveClass("sr-only");
  });
});

describe("KpiCard", () => {
  it("shows the delta direction against the previous period", () => {
    render(<KpiCard label="Lag" value="120 ms" delta={0.25} higherIsBetter={false} />);
    expect(screen.getByText("+25.0% vs previous 24 h")).toBeInTheDocument();
  });
  it("says when there is no baseline instead of inventing one", () => {
    render(<KpiCard label="Messages" value="0" delta={null} />);
    expect(screen.getByText("no previous data")).toBeInTheDocument();
  });
});

describe("ErrorState", () => {
  it("shows the problem detail and request id", async () => {
    const retry = vi.fn();
    const err = new ApiError({ type: "x", title: "Not found", status: 404, detail: "Endpoint was not found.", request_id: "req_abc123" });
    render(<ErrorState error={err} onRetry={retry} />);
    expect(screen.getByText("Endpoint was not found.")).toBeInTheDocument();
    expect(screen.getByText("req_abc123")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledOnce();
  });
});

describe("JsonViewer", () => {
  it("renders payload values as text, never HTML", () => {
    const { container } = render(<JsonViewer value={{ html: "<img src=x onerror=alert(1)>", n: 1 }} />);
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByText('"<img src=x onerror=alert(1)>"')).toBeInTheDocument();
  });
});
