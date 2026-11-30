import type { TocItem } from "@/lib/docs";

export function DocsToc({ items }: { items: TocItem[] }) {
  if (items.length === 0) return null;

  return (
    <aside className="hidden xl:sticky xl:top-20 xl:block xl:self-start">
      <p className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted-foreground">本页目录</p>
      <nav className="flex flex-col gap-1 border-l" aria-label="本页目录">
        {items.map((item) => (
          <a
            key={item.id}
            href={`#${item.id}`}
            className={`-ml-px border-l py-1 text-sm text-muted-foreground transition-colors hover:text-foreground ${
              item.level === 3 ? "pl-6" : "pl-3"
            }`}
          >
            {item.title}
          </a>
        ))}
      </nav>
    </aside>
  );
}
