"use client";

import { useEffect, useRef, useState } from "react";

export function MermaidDiagram({ chart }: { chart: string }) {
  const container = useRef<HTMLDivElement | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    const id = `mermaid-${Math.random().toString(36).slice(2)}`;

    import("mermaid")
      .then(async ({ default: mermaid }) => {
        mermaid.initialize({ startOnLoad: false, theme: "neutral" });
        const result = await mermaid.render(id, chart);
        if (!cancelled && container.current) container.current.innerHTML = result.svg;
      })
      .catch((cause: unknown) => {
        if (!cancelled) setError(cause instanceof Error ? cause.message : String(cause));
      });

    return () => {
      cancelled = true;
    };
  }, [chart]);

  if (error) {
    return <pre className="overflow-x-auto rounded-md border bg-muted/50 p-4 text-xs">{error}</pre>;
  }

  return <div ref={container} className="overflow-x-auto rounded-md border bg-muted/30 p-4" data-mermaid="true" />;
}
