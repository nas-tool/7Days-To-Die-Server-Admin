---
title: Linux 安装
description: 在 Ubuntu / Debian 上把面板装成开机自启的系统服务
order: 3
---

# Linux 安装

以下命令以 Ubuntu 22.04 为例，Debian 及其他使用 systemd 的发行版基本一致。全程用 `sudo` 或 root 执行。

## 1. 创建运行账号

面板和游戏服务端都以独立账号运行，不要用 root。

```bash
sudo useradd -r -m -d /opt/7dtd-admin -s /bin/bash 7dtd
sudo mkdir -p /opt/7dtd-admin/data
sudo chown -R 7dtd:7dtd /opt/7dtd-admin
```

## 2. 放置程序

把发布包里的 Linux 单文件二进制复制到安装目录。它没有外部依赖，不需要装运行时。

```bash
sudo install -m 755 -o 7dtd -g 7dtd ./7dtd-admin-linux-amd64 /opt/7dtd-admin/7dtd-admin
sudo /opt/7dtd-admin/7dtd-admin -version
```

能打印出版本号就说明可以在本机运行了。

## 3. 写配置文件

```bash
sudo -u 7dtd tee /opt/7dtd-admin/config.yaml >/dev/null <<'EOF'
listen: 0.0.0.0:7777
dataDir: /opt/7dtd-admin/data
logLevel: info

driver:
  kind: native
  native:
    installDir: /opt/7dtd-admin/data/server
    extraArgs: []

telnet:
  addr: 127.0.0.1:8081

steamcmd:
  autoInstall: true
  appID: "294420"
EOF
```

`installDir` 留空时默认用 `<dataDir>/server`，面板会自动下载安装服务端，不用提前准备。

> **端口说明**：面板默认使用 `7777`，与游戏服务端的 `26900`（游戏）、`8081`（Telnet）、`8080`（WebDashboard）都不冲突，不需要额外改端口。如果机器上已有其他程序占用 `7777`，用 `-listen` 参数换一个空闲端口即可。


## 4. 注册 systemd 服务

```bash
sudo tee /etc/systemd/system/7dtd-admin.service >/dev/null <<'EOF'
[Unit]
Description=7dtd-admin panel
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=7dtd
Group=7dtd
WorkingDirectory=/opt/7dtd-admin
ExecStart=/opt/7dtd-admin/7dtd-admin -config /opt/7dtd-admin/config.yaml
Restart=on-failure
RestartSec=5
LimitNOFILE=65535
# 关键：重启面板时不要连带杀掉游戏进程
KillMode=process
SendSIGKILL=no

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now 7dtd-admin
```

**`KillMode=process` 和 `SendSIGKILL=no` 不能省。** 少了这两行，执行 `systemctl restart 7dtd-admin` 会把同组的游戏进程一起杀掉，表现为「只是升级面板，结果服也停了」。

## 5. 首次登录

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:7777/health
```

返回 `200` 后打开 `http://服务器IP:7777/`，默认账号 `admin / admin`。登录后会强制弹出改密窗口，改完才能使用其他功能。

## 6. 安装游戏服务端

进入面板「仪表盘」，点「安装服务端」。面板会自动下载 SteamCMD，再通过 SteamCMD 安装 AppID `294420`，全过程在任务中心显示进度。

装完点「启动服务器」。第一次启动要生成地图，可能需要几分钟，属正常现象。

## 常用运维命令

```bash
sudo systemctl status 7dtd-admin     # 查看状态
sudo journalctl -u 7dtd-admin -f     # 跟踪面板日志
sudo systemctl restart 7dtd-admin    # 重启面板，不影响游戏
sudo systemctl stop 7dtd-admin       # 停止面板
```

## 缺少依赖

极少数精简系统缺少运行库，启动时报共享库错误时装上：

```bash
sudo apt install -y ca-certificates libpulse0
```

`ca-certificates` 影响 SteamCMD 的 HTTPS 下载，`libpulse0` 是部分服务端版本启动时需要的音频库。

## 下一步

- [基础配置](/docs/configuration/)：改端口、接反向代理、改数据目录
- [端口与网络](/docs/ports/)：放行哪些端口给玩家
