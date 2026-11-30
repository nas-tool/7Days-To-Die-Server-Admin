---
title: 功能说明
description: 面板各模块的能力
order: 8
---

# 功能说明

## 服务器

查看运行状态、游戏内时间、血月倒计时，执行启动、停止、重启。停止按 `saveworld → 等待写盘 → shutdown → 降级 SIGTERM` 顺序执行。

## 日志与控制台

运行日志与控制台独立分页。日志支持级别筛选、关键词高亮、暂停、导出；控制台支持指令目录、快捷模板、历史指令上下翻阅与原始指令开关。

## 玩家

在线玩家、玩家档案、会话与封禁记录；支持踢人、封禁、白名单、传送、物品发放与指令礼包。

## 物品与实体

物品库从游戏 `items.xml` 解析，支持中文名与 ID 搜索。实体列表读取 Telnet `le` 输出，显示类型、血量、坐标与状态。

## 模组

扫描 `Mods` 与 `DisabledMods` 目录，支持上传、远程 URL 拉取、在线更新、启停与删除。社区库内置开源服务端模组目录，一键从 GitHub Release 安装。

## 备份

本地快照、保留策略、WebDAV 异地上传与回档。回档属于高风险操作，需二次确认。

## 系统

资源监控、世界地图、公开状态页、计划任务、审计日志、账号与权限管理。

## 数据流

```mermaid
flowchart LR
  Browser[浏览器] --> HTTP[httpapi]
  HTTP --> Service[service]
  Service --> Driver[driver]
  Driver --> Game[游戏进程]
  Service --> DB[(SQLite)]
  Driver --> Telnet[Telnet]
```

