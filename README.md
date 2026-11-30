# 7Days-To-Die-Server-Admin

<p align="center">
  <img src="./assets/logo.png" alt="7 Days to Die Server Admin" width="420">
</p>

[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](./LICENSE)

七日杀（7 Days to Die）专用服务端的网页管理面板。单个 Go 二进制内嵌前端页面，直接管理本机游戏进程，不依赖容器或独立数据库服务，部署后打开浏览器即可使用。

## 平台介绍

- **服务端管理**：启停、重启、优雅停机、接管已在运行的进程，实时状态与健康检测
- **控制台与日志**：Telnet 实时控制台、日志流与历史检索，指令白名单校验
- **配置编辑**：服务器参数在线编辑，沙盒代码解析与回写，改动前后可对比
- **玩家与模组**：在线玩家、封禁与白名单，模组扫描、上传安装与社区索引
- **存档与备份**：定时备份、保留策略、回档与存档管理
- **世界地图**：按地形着色显示玩家位置与在线状态，支持缩放与拖拽
- **运维能力**：cron 计划任务、操作审计、账号权限、SteamCMD 安装与游戏更新

技术栈为 Go + Next.js：后端单二进制，前端静态导出后内嵌，数据存 SQLite。

## 界面预览

### 世界地图

![世界地图](./assets/world-map.jpg)

### 服务器配置

![服务器配置](./assets/server-config.png)

## 项目信息

- 代码仓库：<https://github.com/nas-tool/7Days-To-Die-Server-Admin>
- 作者：[Haoyu Wang](https://wanghaoyu.com.cn)
- 版本发布：<https://github.com/nas-tool/7Days-To-Die-Server-Admin/releases>
- 开源协议：[AGPL-3.0](./LICENSE)
