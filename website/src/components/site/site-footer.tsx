import { Button } from "@/components/ui/button";

export function SiteFooter() {
  return (
    <footer className="border-t">
      <div className="mx-auto flex max-w-6xl flex-col gap-4 px-6 py-10 sm:flex-row sm:items-center sm:justify-between">
        <div className="space-y-1">
          <p className="text-sm font-medium">7dtd-admin</p>
          <p className="text-sm text-muted-foreground">七日杀服务端管理面板</p>
        </div>
        <div className="flex items-center gap-3">
          <Button variant="ghost" size="sm" asChild>
            <a href="http://10.254.95.104/wanghaoyu/7daytodie-admin" target="_blank" rel="noreferrer">
              源码
            </a>
          </Button>
          <Button size="sm" asChild>
            <a href="/docs/">阅读文档</a>
          </Button>
        </div>
      </div>
    </footer>
  );
}
