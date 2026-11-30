---
title: 基础配置
description: config.yaml 字段、环境变量、目录结构与反代设置
order: 6
---

# 基础配置

配置来源的优先级：**命令行参数 > 环境变量 > config.yaml > 内置默认值**。

## 最小配置

只写这两项也能跑起来，其余走默认值：

```yaml
listen: 0.0.0.0:7777
dataDir: ./data
```

## 常用字段

### 基础

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `listen` | `127.0.0.1:7777` | 面板监听地址。`0.0.0.0:7777` 才对外，建议配合反代 |
| `dataDir` | `./data` | 数据目录，SQLite、日志、备份、SteamCMD 都在这里 |
| `publicBaseURL` | 空 | 对外访问地址，用于生成 Cookie 的 Secure 属性与通知链接 |
| `trustProxy` | `false` | 面板在反向代理后面时设为 `true`，否则拿不到真实客户端 IP |
| `logLevel` | `info` | `debug` / `info` / `warn` / `error` |
| `githubRepo` | `nas-tool/7Days-To-Die-Server-Admin` | 关于页检查更新的 GitHub 仓库，格式 `owner/repo`；留空即关闭在线更新 |

### 游戏服务端

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `driver.kind` | `native` | 当前只支持原生进程托管 |
| `driver.native.installDir` | `<dataDir>/server` | 服务端安装目录，留空自动使用默认值 |
| `driver.native.userDataDir` | 系统默认 | 存档根目录：Linux 为 `~/.local/share/7DaysToDie`，Windows 为 `%APPDATA%\7DaysToDie` |
| `driver.native.executable` | 自动识别 | 服务端可执行文件，留空自动选 `7DaysToDieServer.x86_64` / `.exe` |
| `driver.native.extraArgs` | `[]` | 追加给服务端的启动参数，如 `["-logfile", "/var/log/7dtd.log"]` |

### Telnet

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `telnet.addr` | `127.0.0.1:8081` | 面板连接游戏 Telnet 的地址，仅本机使用 |
| `telnet.password` | 空 | 留空即可，面板启动服务器时会自动写入 `serverconfig.xml` 并把密码同步到运行期 |

`telnet.password` 通常不需要手填。面板会生成随机密码、写入配置、重启后从数据库读回，不需要人工对齐两边。

### SteamCMD

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `steamcmd.path` | 自动检测 | 已有 SteamCMD 时可指定路径 |
| `steamcmd.autoInstall` | `true` | 允许面板自动下载 SteamCMD 到 `<dataDir>/steamcmd` |
| `steamcmd.appID` | `294420` | 七日杀专用服务端的 AppID，不要改 |
| `steamcmd.branch` | 空 | 空为正式版，`latest_experimental` 为实验分支 |
| `steamcmd.autoUpdate` | `false` | 是否按 cron 自动更新服务端 |

### 备份与健康检查

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `backup.dir` | `<dataDir>/backups` | 备份存放目录，可指向大容量磁盘 |
| `backup.keep` | `14` | 保留份数，超出后删最旧的 |
| `backup.schedule` | `0 4 * * *` | 自动备份时间，cron 表达式 |
| `health.autoRestart` | `true` | 进程意外退出后自动拉起 |
| `health.maxRestartAttempts` | `3` | 连续重启上限，超过后停止尝试并告警 |
| `lifecycle.stopGameOnExit` | `false` | 面板退出时是否停游戏。默认不停，避免升级面板导致停服 |

## 环境变量

所有启动期配置都能用 `SEVEN_DAYS_ADMIN_` 前缀覆盖，适合 Docker 或不便改文件的场景：

```bash
SEVEN_DAYS_ADMIN_LISTEN=0.0.0.0:7777
SEVEN_DAYS_ADMIN_DATA_DIR=/opt/7dtd-admin/data
SEVEN_DAYS_ADMIN_LOG_LEVEL=debug
SEVEN_DAYS_ADMIN_BOOTSTRAP_PASSWORD='至少六位的密码'
```

`BOOTSTRAP_PASSWORD` 只在数据库里**一个账号都没有**时生效，用于首次初始化管理员，之后改它不影响已有账号。

## 命令行参数

```bash
./7dtd-admin \
  -config /opt/7dtd-admin/config.yaml \
  -listen 127.0.0.1:7777 \
  -data-dir /opt/7dtd-admin/data \
  -log-level debug
```

| 参数 | 说明 |
| --- | --- |
| `-config` | 配置文件路径，留空用内置默认值 |
| `-listen` | 覆盖监听地址 |
| `-data-dir` | 覆盖数据目录 |
| `-log-level` | 覆盖日志级别 |
| `-version` | 打印版本号后退出 |

## 目录结构

```text
data/
├─ panel.db          # SQLite：账号、审计、任务记录
├─ logs/             # 面板与游戏日志
├─ server/           # 游戏服务端安装目录
├─ backups/          # 存档备份
├─ steamcmd/         # 自动下载的 SteamCMD
└─ Mods/             # 已启用模组
```

模组的启用/禁用会通过移动目录实现：禁用的模组会被移出 `Mods/`，不会留在游戏加载路径里。

## 修改游戏配置

游戏本身的配置（`serverconfig.xml`）不要手改，在面板「服务器配置」页修改即可。面板按字节定点改写 XML，保留原有注释和格式，不会把整个文件重排。

部分配置项（如端口、地图大小、游戏难度）需要重启服务器才生效，页面会标注哪些项需要重启。

## 反向代理要点

面板依赖 SSE 推送实时日志和任务进度，反代时必须关闭响应缓冲：

- **Caddy**：`reverse_proxy` 块里加 `flush_interval -1`
- **Nginx**：`proxy_buffering off;` 并把 `proxy_read_timeout` 调大

同时设置：

```yaml
publicBaseURL: https://panel.example.com
trustProxy: true
session:
  secure: true
```

配错的典型表现是：页面能打开，但日志不刷新、任务进度卡在某个百分比不动。
