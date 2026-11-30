"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import type { DocMeta } from "@/lib/docs";
import { cn } from "@/lib/utils";

export function DocsSidebar({ docs }: { docs: DocMeta[] }) {
  const pathname = usePathname();

  return (
    <aside className="md:sticky md:top-20 md:self-start">
      <p className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted-foreground">文档</p>
      <nav className="flex flex-col gap-1" aria-label="文档导航">
        {docs.map((doc) => {
          const href = doc.slug === "index" ? "/docs/" : `/docs/${doc.slug}/`;
          const active = pathname === href;
          return (
            <Link
              key={doc.slug}
              href={href}
              className={cn(
                "rounded-md px-3 py-2 text-sm transition-colors",
                active
                  ? "bg-primary text-primary-foreground"
                  : "text-muted-foreground hover:bg-muted hover:text-foreground",
              )}
            >
              {doc.title}
            </Link>
          );
        })}
      </nav>
    </aside>
  );
}
