import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { DocsToc } from "@/components/site/docs-toc";
import { Markdown } from "@/components/site/markdown";
import { getDoc, getDocToc, getDocs } from "@/lib/docs";

export function generateStaticParams() {
  return getDocs().map((doc) => ({ slug: doc.slug }));
}

export async function generateMetadata({
  params,
}: {
  params: Promise<{ slug: string }>;
}): Promise<Metadata> {
  const { slug } = await params;
  const doc = getDoc(slug);
  return { title: doc ? `${doc.title} · 7dtd-admin 文档` : "文档" };
}

export default async function DocPage({ params }: { params: Promise<{ slug: string }> }) {
  const { slug } = await params;
  const doc = getDoc(slug);
  if (!doc) notFound();

  return (
    <div className="grid gap-10 xl:grid-cols-[minmax(0,1fr)_180px]">
      <article className="min-w-0">
        <Markdown content={doc.content} />
      </article>
      <DocsToc items={getDocToc(doc.content)} />
    </div>
  );
}
