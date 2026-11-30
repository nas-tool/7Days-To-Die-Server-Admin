import type { Metadata } from "next";
import { ArrowRight } from "lucide-react";
import { QuickStart } from "@/components/site/quick-start";
import { Button } from "@/components/ui/button";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";

export const metadata: Metadata = {
  title: "快速开始 · 7dtd-admin",
  description: "在 Linux、Windows 或云服务器上安装并启动 7dtd-admin。",
};

const entries = [
  {
    title: "系统要求",
    description: "支持的系统、内存与磁盘推荐、带宽估算",
    href: "/docs/requirements/",
  },
  {
    title: "Linux 安装",
    description: "建运行账号、systemd 托管、首次登录",
    href: "/docs/install-linux/",
  },
  {
    title: "Windows 安装",
    description: "目录约定、NSSM 注册服务、放行 UDP 端口",
    href: "/docs/install-windows/",
  },
  {
    title: "云服务器部署",
    description: "安全组规则、反向代理与 HTTPS",
    href: "/docs/install-cloud/",
  },
];

export default function QuickStartPage() {
  return (
    <main className="mx-auto max-w-4xl px-6 py-12">
      <div className="mb-8 space-y-2">
        <h1 className="text-3xl font-semibold tracking-tight">快速开始</h1>
        <p className="text-muted-foreground">
          选一个平台，把单文件程序放上去就能跑。完整步骤和排错见下方对应文档。
        </p>
      </div>

      <QuickStart />

      <p className="mt-4 text-sm text-muted-foreground">
        启动后访问{" "}
        <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">http://服务器IP:7777</code>
        ，默认账号{" "}
        <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">admin / admin</code>
        ，首次登录会强制改密。
      </p>

      <section className="mt-10">
        <div className="mb-3 flex items-end justify-between">
          <h2 className="text-lg font-semibold tracking-tight">分平台文档</h2>
          <Button variant="ghost" size="sm" asChild>
            <a href="/docs/">
              全部文档
              <ArrowRight />
            </a>
          </Button>
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          {entries.map((entry) => (
            <a key={entry.href} href={entry.href} className="group">
              <Card className="h-full gap-1 py-4 transition-colors group-hover:border-foreground/25">
                <CardHeader className="px-5">
                  <CardTitle className="flex items-center justify-between text-sm">
                    {entry.title}
                    <ArrowRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                  </CardTitle>
                  <CardDescription>{entry.description}</CardDescription>
                </CardHeader>
              </Card>
            </a>
          ))}
        </div>
      </section>
    </main>
  );
}
