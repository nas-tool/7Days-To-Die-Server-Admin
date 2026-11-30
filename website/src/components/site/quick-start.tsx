"use client";

import { Check, Copy } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

const snippets = {
  linux: {
    label: "Linux",
    code: `# 建运行账号并把单文件程序放进去
sudo useradd -r -m -d /opt/7dtd-admin -s /bin/bash 7dtd
sudo install -m 755 -o 7dtd -g 7dtd \\
  ./7dtd-admin-linux-amd64 /opt/7dtd-admin/7dtd-admin

# 首次启动，浏览器打开 http://IP:7777
sudo -u 7dtd /opt/7dtd-admin/7dtd-admin \\
  -listen 0.0.0.0:7777 -data-dir /opt/7dtd-admin/data`,
  },
  windows: {
    label: "Windows",
    code: `# 解压到 D:\\7dtd-admin 后，在 PowerShell 中运行
cd D:\\7dtd-admin
.\\7dtd-admin.exe -config D:\\7dtd-admin\\config.yaml

# 放行游戏端口（UDP，游戏不走 TCP）
New-NetFirewallRule -DisplayName "7dtd game udp" -Direction Inbound -Protocol UDP -LocalPort 26900-26903 -Action Allow`,
  },
  cloud: {
    label: "云服务器",
    code: `# 1. 安全组入站放行 UDP 26900-26903（游戏）与 TCP 443（面板）
# 2. SSH 登录，按 Linux 步骤安装
ssh ubuntu@<公网IP>

# 3. 反代加 HTTPS，避免把 7777 暴露到公网
sudo apt install -y caddy`,
  },
} as const;

type TabKey = keyof typeof snippets;

export function QuickStart() {
  const [copied, setCopied] = useState<TabKey | null>(null);

  const copy = async (value: string, key: TabKey) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(key);
      window.setTimeout(() => setCopied(null), 1600);
    } catch {
      setCopied(null);
    }
  };

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="border-b py-4">
        <CardTitle className="text-base">安装命令</CardTitle>
      </CardHeader>
      <CardContent className="px-0 py-0">
        <Tabs defaultValue="linux">
          <div className="px-6 py-4">
            <TabsList>
              {(Object.keys(snippets) as TabKey[]).map((key) => (
                <TabsTrigger key={key} value={key}>
                  {snippets[key].label}
                </TabsTrigger>
              ))}
            </TabsList>
          </div>
          {(Object.keys(snippets) as TabKey[]).map((key) => (
            <TabsContent key={key} value={key} className="mt-0">
              <div className="relative">
                <Button
                  variant="outline"
                  size="sm"
                  className="absolute right-4 top-3"
                  onClick={() => void copy(snippets[key].code, key)}
                >
                  {copied === key ? <Check /> : <Copy />}
                  {copied === key ? "已复制" : "复制"}
                </Button>
                <pre className="overflow-x-auto bg-muted/40 px-4 py-4 pr-24 font-mono text-xs leading-6 text-foreground">
                  <code>{snippets[key].code}</code>
                </pre>
              </div>
            </TabsContent>
          ))}
        </Tabs>
      </CardContent>
    </Card>
  );
}
