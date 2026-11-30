---
title: 概览
description: 7dtd-admin 是什么，以及怎么快速上手
order: 1
---

# 概览

7dtd-admin 是七日杀专用服务端的网页管理面板。它以一个 Go 单文件程序运行，内嵌静态前端，用 SQLite 保存面板数据，通过文件系统、进程信号和 Telnet 三条通道管理游戏进程。

不需要 Docker，不需要额外装数据库，也不需要单独跑一个前端服务。

## 能做什么

- **服务器生命周期**：安装、启动、停止、重启、定时重启、崩溃自动拉起
- **玩家管理**：在线列表、踢人、封禁、白名单、发放物品与礼包
- **配置与模组**：在线改 `serverconfig.xml`、上传/URL 拉取/社区库一键装模组
- **备份与回档**：手动或定时备份，下载到本地，异地 WebDAV 上传
- **观测**：实时日志、游戏控制台指令、资源监控、世界地图、审计日志
- **权限**：多账号 + 角色分权，所有敏感操作进审计链

## 设计边界

- 只做原生进程托管，不做容器运行模式
- 不把配置文件反序列化再写回，避免抹掉注释
- 长操作走后台任务，返回 `job_id` 而不是阻塞请求
- 危险操作分级确认，并写入审计

## 三步开始

1. 选平台安装：[Linux](/docs/install-linux/) · [Windows](/docs/install-windows/) · [云服务器](/docs/install-cloud/)
2. 打开 `http://服务器IP:7777`，用 `admin / admin` 登录并改密
3. 仪表盘点「安装服务端」，装完点「启动服务器」

只想先跑起来，可以看[快速开始](/quick-start/)，里面按平台给了可直接复制的命令。

装之前先对一下[系统要求](/docs/requirements/)，内存不足是最容易踩的坑。

## 阅读顺序

1. [系统要求](/docs/requirements/) — 要什么配置，磁盘留多少
2. [Linux 安装](/docs/install-linux/) — systemd 托管，推荐方案
3. [Windows 安装](/docs/install-windows/) — NSSM 注册服务，防火墙放行
4. [云服务器部署](/docs/install-cloud/) — 安全组、反代、HTTPS
5. [基础配置](/docs/configuration/) — 字段、环境变量、目录结构
6. [端口与网络](/docs/ports/) — 每个端口做什么用
7. [功能说明](/docs/features/) — 各模块能力
8. [常见问题](/docs/faq/) — 连不上、打不开、卡住

源码仓库：[http://10.254.95.104/wanghaoyu/7daytodie-admin](http://10.254.95.104/wanghaoyu/7daytodie-admin)
