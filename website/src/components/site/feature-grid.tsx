import { Boxes, FileText, Globe2, HardDrive, ShieldCheck, TerminalSquare } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";

const features: { title: string; description: string; icon: LucideIcon }[] = [
  { title: "进程托管", description: "启停、崩溃接管、优雅停机。", icon: TerminalSquare },
  { title: "日志与控制台", description: "实时日志、指令目录、执行回显。", icon: FileText },
  { title: "玩家与物品", description: "在线状态、背包、传送、礼包。", icon: Boxes },
  { title: "模组社区库", description: "精选开源模组，一键安装。", icon: Globe2 },
  { title: "备份与回档", description: "本地快照 + WebDAV 异地。", icon: HardDrive },
  { title: "权限与审计", description: "分级授权，操作留痕。", icon: ShieldCheck },
];

export function FeatureGrid() {
  return (
    <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
      {features.map((feature) => {
        const Icon = feature.icon;
        return (
          <Card key={feature.title} className="gap-4 py-5">
            <CardHeader className="px-5">
              <div className="flex items-center justify-between">
                <Icon className="size-4 text-muted-foreground" aria-hidden="true" />
              </div>
              <CardTitle className="text-base">{feature.title}</CardTitle>
              <CardDescription>{feature.description}</CardDescription>
            </CardHeader>
          </Card>
        );
      })}
    </div>
  );
}
