import { ArrowRight, Check } from "lucide-react";
import { FeatureGrid } from "@/components/site/feature-grid";
import { TerminalPreview } from "@/components/site/terminal-preview";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

const highlights = [
  "原生进程托管",
  "实时日志与控制台",
  "玩家与模组管理",
  "备份与权限审计",
];

const capabilities = [
  { name: "进程托管", official: true, admin: true },
  { name: "玩家管理", official: true, admin: true },
  { name: "物品 / 实体", official: true, admin: true },
  { name: "实时日志与控制台", official: true, admin: true },
  { name: "指令目录与历史", official: false, admin: true },
  { name: "权限分级与审计", official: false, admin: true },
  { name: "模组社区库", official: false, admin: true },
  { name: "备份与 WebDAV", official: false, admin: true },
];

const docLinks = [
  { title: "安装部署", description: "Linux、Windows、云服务器", href: "/docs/install-linux/" },
  { title: "基础配置", description: "端口、目录、反向代理", href: "/docs/configuration/" },
  { title: "端口与网络", description: "放行哪些端口给玩家", href: "/docs/ports/" },
  { title: "常见问题", description: "连不上、打不开、卡住", href: "/docs/faq/" },
];

function Mark({ yes }: { yes: boolean }) {
  return yes ? (
    <Check className="size-4 text-foreground" aria-label="支持" />
  ) : (
    <span className="text-muted-foreground" aria-label="不支持">—</span>
  );
}

export default function Home() {
  return (
    <main>
      <section id="top" className="mx-auto max-w-6xl px-6 py-16 md:py-24">
        <div className="grid items-center gap-12 lg:grid-cols-[1.05fr_0.95fr]">
          <div className="space-y-6">
            <div className="flex flex-wrap items-center gap-2">
              <Badge>v3.4</Badge>
              <span className="text-sm text-muted-foreground">开源 · 自托管 · 七日杀服务端</span>
            </div>
            <h1 className="text-4xl font-semibold tracking-tight md:text-6xl">
              七日杀服务器
              <br />
              管理面板
            </h1>
            <p className="max-w-xl text-lg text-muted-foreground">
              Go 单二进制、SQLite 本地存储、Telnet 直连。启停、日志、玩家、模组和备份在同一处完成。
            </p>
            <div className="flex flex-wrap gap-3">
              <Button asChild>
                <a href="/quick-start/">快速开始</a>
              </Button>
              <Button variant="outline" asChild>
                <a href="/docs/">阅读文档</a>
              </Button>
            </div>
            <ul className="grid gap-2 pt-2 text-sm sm:grid-cols-2">
              {highlights.map((item) => (
                <li key={item} className="flex items-center gap-2 text-muted-foreground">
                  <Check className="size-4 text-foreground" aria-hidden="true" />
                  {item}
                </li>
              ))}
            </ul>
          </div>

          <TerminalPreview />
        </div>
      </section>

      <section className="border-y bg-muted/30">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-4 px-6 py-5">
          <p className="text-sm font-medium">技术栈</p>
          <div className="flex flex-wrap gap-2">
            {["Go", "React", "Next.js", "Tailwind CSS", "SQLite", "Telnet", "SSE"].map((item) => (
              <Badge key={item} variant="secondary">
                {item}
              </Badge>
            ))}
          </div>
        </div>
      </section>

      <section id="features" className="mx-auto max-w-6xl px-6 py-16">
        <div className="mb-8 space-y-2">
          <h2 className="text-2xl font-semibold tracking-tight">功能</h2>
          <p className="text-muted-foreground">按实际运维流程组织，不做无关功能。</p>
        </div>
        <FeatureGrid />
      </section>

      <section className="border-y bg-muted/30">
        <div className="mx-auto max-w-6xl px-6 py-16">
          <h2 className="mb-8 text-2xl font-semibold tracking-tight">能力对比</h2>
          <div className="rounded-lg border bg-background">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>能力</TableHead>
                  <TableHead className="text-right">官方 Web 面板</TableHead>
                  <TableHead className="text-right">7dtd-admin</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {capabilities.map((item) => (
                  <TableRow key={item.name}>
                    <TableCell className="font-medium">{item.name}</TableCell>
                    <TableCell className="text-right"><span className="inline-flex justify-end"><Mark yes={item.official} /></span></TableCell>
                    <TableCell className="text-right"><span className="inline-flex justify-end"><Mark yes={item.admin} /></span></TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </div>
      </section>

      <section id="docs" className="mx-auto max-w-6xl px-6 py-16">
        <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
          <div className="space-y-2">
            <h2 className="text-2xl font-semibold tracking-tight">帮助文档</h2>
            <p className="text-muted-foreground">安装、配置与排错，按使用顺序组织。</p>
          </div>
          <Button variant="outline" size="sm" asChild>
            <a href="/docs/">
              查看全部
              <ArrowRight />
            </a>
          </Button>
        </div>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {docLinks.map((item) => (
            <a key={item.href} href={item.href} className="group">
              <Card className="h-full gap-1 py-4 transition-colors group-hover:border-foreground/25">
                <CardHeader className="px-5">
                  <CardTitle className="flex items-center justify-between text-sm">
                    {item.title}
                    <ArrowRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                  </CardTitle>
                  <CardDescription>{item.description}</CardDescription>
                </CardHeader>
              </Card>
            </a>
          ))}
        </div>
      </section>
    </main>
  );
}
