---
title: Windows 安装
description: 在 Windows 10 / Server 上部署并注册为开机自启服务
order: 4
---

# Windows 安装

适用于 Windows 10、Windows 11 和 Windows Server 2019 及以上（64 位）。建议用 Windows Server，长期挂机更稳。

## 1. 准备目录

把程序放到一个**路径不含中文和空格**的目录，例如 `D:\7dtd-admin`：

```text
D:\7dtd-admin\
├─ 7dtd-admin.exe
├─ config.yaml
└─ data\
```

在目录里新建 `data` 文件夹，用于存放数据库、存档、备份和 SteamCMD。

## 2. 写配置文件

新建 `D:\7dtd-admin\config.yaml`，用正斜杠写路径最省事，避免 YAML 转义问题：

```yaml
listen: 0.0.0.0:7777
dataDir: D:/7dtd-admin/data
logLevel: info

driver:
  kind: native
  native:
    installDir: D:/7dtd-admin/data/server
    extraArgs: []

telnet:
  addr: 127.0.0.1:8081

steamcmd:
  autoInstall: true
  appID: "294420"
```

如果一定要用反斜杠，必须写成双反斜杠或加引号：`dataDir: "D:\\7dtd-admin\\data"`。

## 3. 先手动启动一次

打开 PowerShell（建议以管理员身份）：

```powershell
cd D:\7dtd-admin
.\7dtd-admin.exe -config D:\7dtd-admin\config.yaml
```

浏览器打开 `http://127.0.0.1:7777/`，用 `admin / admin` 登录并改密。确认能进面板后，回到 PowerShell 按 `Ctrl + C` 停止。

## 4. 放行防火墙

面板端口和游戏端口都要放行，游戏端口是 **UDP**：

```powershell
New-NetFirewallRule -DisplayName "7dtd-admin panel" -Direction Inbound -Protocol TCP -LocalPort 7777 -Action Allow
New-NetFirewallRule -DisplayName "7dtd game udp" -Direction Inbound -Protocol UDP -LocalPort 26900-26903 -Action Allow
```

云服务器还要在云厂商的**安全组**里单独放行，Windows 防火墙放行不等于公网可达。

## 5. 注册为 Windows 服务

推荐用 [NSSM](https://nssm.cc/) 把面板做成服务，开机自启、崩溃自动重启。

```powershell
nssm install 7dtd-admin "D:\7dtd-admin\7dtd-admin.exe"
nssm set 7dtd-admin AppParameters "-config D:\7dtd-admin\config.yaml"
nssm set 7dtd-admin AppDirectory "D:\7dtd-admin"
nssm set 7dtd-admin Start SERVICE_AUTO_START
nssm set 7dtd-admin AppStdout "D:\7dtd-admin\data\panel.out.log"
nssm set 7dtd-admin AppStderr "D:\7dtd-admin\data\panel.err.log"
nssm start 7dtd-admin
```

没有 NSSM 也可以用系统自带的 `sc`：

```powershell
sc.exe create 7dtd-admin binPath= "D:\7dtd-admin\7dtd-admin.exe -config D:\7dtd-admin\config.yaml" start= auto
sc.exe start 7dtd-admin
```

> **注意**：用 `sc` 创建的服务无法直接接收控制台输出，出问题时不好排查。排查阶段建议用 NSSM 或前台启动。


## 6. 安装游戏服务端

进入面板「仪表盘」→「安装服务端」，面板会自动下载 SteamCMD 并安装 AppID `294420`。整个过程在任务中心可见。

装完点「启动服务器」。首次启动生成地图需要几分钟，控制台不输出内容属正常现象。

## Windows 上的几个差异

| 行为 | 说明 |
| --- | --- |
| 停止服务器 | Windows 没有 SIGTERM，面板优先通过 Telnet 发送 `shutdown`；失败时只能强制结束进程，此时界面会标注「未走优雅停机」 |
| 重启面板 | 不会影响游戏进程，但不要在任务管理器里结束「进程树」，否则会连带杀掉游戏 |
| 路径大小写 | Windows 不区分大小写，模组目录判重时按不区分处理 |
| 文件替换 | 目标文件被占用时改名会失败，更新模组或配置前先停服更稳妥 |

## 下一步

- [基础配置](/docs/configuration/)
- [端口与网络](/docs/ports/)
- [常见问题](/docs/faq/)
