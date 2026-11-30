import type { ReactNode } from "react";
import { DocsSidebar } from "@/components/site/docs-sidebar";
import { getDocs } from "@/lib/docs";

export default function DocsLayout({ children }: { children: ReactNode }) {
  const docs = getDocs();
  return (
    <div className="mx-auto grid max-w-6xl gap-10 px-6 py-12 md:grid-cols-[200px_1fr]">
      <DocsSidebar docs={docs} />
      <div className="min-w-0">{children}</div>
    </div>
  );
}
