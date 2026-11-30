import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableRow } from "@/components/ui/table";

const rows = [
  { name: "进程", value: "原生进程 · 优雅停机" },
  { name: "状态", value: "Telnet + 日志流" },
  { name: "存储", value: "SQLite 本地文件" },
  { name: "实时", value: "SSE 推送" },
  { name: "权限", value: "RBAC + 审计链" },
];

export function TerminalPreview() {
  return (
    <Card className="gap-0 py-0">
      <CardHeader className="border-b py-4">
        <div className="flex items-center justify-between">
          <CardTitle className="text-base">技术实现</CardTitle>
          <Badge variant="outline">v3.4</Badge>
        </div>
        <CardDescription>没有中间层，数据留在自己机器。</CardDescription>
      </CardHeader>
      <CardContent className="px-0 py-0">
        <Table>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.name} className="hover:bg-transparent">
                <TableCell className="w-24 py-3 pl-6 text-muted-foreground">{row.name}</TableCell>
                <TableCell className="py-3 pr-6 font-medium">{row.value}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}
