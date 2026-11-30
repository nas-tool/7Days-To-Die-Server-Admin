import Link from "next/link";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getDocs } from "@/lib/docs";

export default function DocsIndexPage() {
  const docs = getDocs().filter((doc) => doc.slug !== "index");

  return (
    <div className="space-y-8">
      <div>
        <h1 className="text-3xl font-semibold tracking-tight">帮助文档</h1>
        <p className="mt-2 text-muted-foreground">7dtd-admin 的安装、配置与功能说明。</p>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        {docs.map((doc) => (
          <Link key={doc.slug} href={`/docs/${doc.slug}/`}>
            <Card className="h-full gap-3 py-5 transition-colors hover:bg-muted/50">
              <CardHeader className="px-5">
                <CardTitle className="text-base">{doc.title}</CardTitle>
                <CardDescription>{doc.description}</CardDescription>
              </CardHeader>
            </Card>
          </Link>
        ))}
      </div>
    </div>
  );
}
