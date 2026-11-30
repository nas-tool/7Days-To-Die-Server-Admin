# 7dtd-admin 官网

Next.js 16.4.6 + React 19.3.1 + Tailwind CSS v4 + shadcn/ui（new-york / neutral），静态导出。

## 实现约定

- Tailwind v4：PostCSS 使用 `@tailwindcss/postcss`，全局样式用 `@import "tailwindcss"` 与 `@theme inline`
- shadcn/ui：`components.json` 指向 `src/app/globals.css`；组件放 `src/components/ui/`，样式由 `cn()` 合并
- 组件：Button / Badge / Card / Table / Tabs，均使用 shadcn 默认语义变量与 new-york 变体
- 页面：首页只保留 Hero → 技术栈 → 功能 → 能力对比 → 文档入口 → 页脚；快速开始拆到独立的 `/quick-start/` 页，安装命令按 Linux / Windows / 云服务器分 Tab，并从该页引导到分平台文档
- 字体：Geist / Geist Mono，与 shadcn 默认一致
- 帮助文档：Markdown 源文件放在 `content/docs/*.md`，`gray-matter` 读取 frontmatter，构建时由 `react-markdown + remark-gfm + rehype-slug` 渲染为 `/docs/` 与 `/docs/[slug]/` 静态页；`@tailwindcss/typography` 提供 `prose` 排版
- 文档增强：`rehype-highlight` + `highlight.js` 提供代码语法高亮，代码块带复制按钮；`github-slugger` 从标题生成右侧本页目录；`mermaid` 渲染 `mermaid` 代码块；`remark-math` + `rehype-katex` 支持 LaTeX 公式

## 文档结构

文档面向使用者，只写安装、配置与排错，不包含源码构建步骤。

| 文件 | 内容 |
| --- | --- |
| `index.md` | 概览与阅读顺序 |
| `requirements.md` | 支持系统、硬件与带宽推荐 |
| `install-linux.md` | 建账号、systemd 托管、首次登录 |
| `install-windows.md` | 目录约定、NSSM 注册服务、防火墙 |
| `install-cloud.md` | 安全组、反向代理与 HTTPS |
| `configuration.md` | config.yaml 字段、环境变量、目录结构 |
| `ports.md` | 端口清单与连不上排查 |
| `features.md` | 各模块能力 |
| `faq.md` | 常见问题排查 |

新增文档只需在 `content/docs/` 放 `.md` 文件，写好 `title` / `description` / `order` frontmatter，侧栏与索引自动生成。

引用块统一用 `> **提示**：...` 写法，不要用 `::: tip` 容器语法（当前渲染链路不支持）。

## 运行

```bash
pnpm install
pnpm dev      # http://localhost:3100
pnpm build    # 导出到 out/
```
