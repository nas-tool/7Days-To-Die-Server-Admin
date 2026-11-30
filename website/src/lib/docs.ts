import fs from "node:fs";
import path from "node:path";
import matter from "gray-matter";
import GithubSlugger from "github-slugger";

export interface TocItem {
  id: string;
  title: string;
  level: number;
}

export interface DocMeta {
  slug: string;
  title: string;
  description: string;
  order: number;
}

export interface Doc extends DocMeta {
  content: string;
}

const docsDirectory = path.join(process.cwd(), "content", "docs");

function readDocFiles(): string[] {
  if (!fs.existsSync(docsDirectory)) return [];
  return fs.readdirSync(docsDirectory).filter((file) => file.endsWith(".md"));
}

export function getDocs(): DocMeta[] {
  return readDocFiles()
    .map((file) => {
      const source = fs.readFileSync(path.join(docsDirectory, file), "utf8");
      const { data } = matter(source);
      return {
        slug: file.replace(/\.md$/, ""),
        title: String(data.title ?? file),
        description: String(data.description ?? ""),
        order: Number(data.order ?? 999),
      };
    })
    .sort((a, b) => a.order - b.order);
}

export function getDoc(slug: string): Doc | null {
  const file = path.join(docsDirectory, `${slug}.md`);
  if (!fs.existsSync(file)) return null;
  const source = fs.readFileSync(file, "utf8");
  const { data, content } = matter(source);
  return {
    slug,
    title: String(data.title ?? slug),
    description: String(data.description ?? ""),
    order: Number(data.order ?? 999),
    content,
  };
}

export function getDocToc(content: string): TocItem[] {
  const slugger = new GithubSlugger();
  const items: TocItem[] = [];
  let inCodeBlock = false;

  for (const line of content.split("\n")) {
    if (line.trimStart().startsWith("```")) {
      inCodeBlock = !inCodeBlock;
      continue;
    }
    if (inCodeBlock) continue;
    const match = /^(#{2,3})\s+(.+?)\s*$/.exec(line);
    if (!match) continue;
    const title = match[2].replace(/[*_`]/g, "");
    items.push({ id: slugger.slug(title), title, level: match[1].length });
  }

  return items;
}
