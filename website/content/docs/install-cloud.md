---
title: 云服务器部署
description: 在阿里云 / 腾讯云 / 华为云上开一台机器并对外开放
order: 5
---

# 云服务器部署

云服务器和物理机的安装步骤一样，多出来的只有两件事：**安全组**和**公网访问方式**。下面以常见的轻量应用服务器为例。

## 1. 选配置

| 玩家规模 | 建议规格 | 说明 |
| --- | --- | --- |
| 2–4 人 | 2 核 4 GB | 只适合小图、少量建造，建议加 swap |
| 4–8 人 | 4 核 8 GB | 最常见的入门档 |
| 8–16 人 | 4 核 16 GB | 内存优先于 CPU |
| 16 人以上 | 8 核 16 GB 起 | 同时提高带宽 |

镜像选 **Ubuntu 22.04 / 24.04 LTS** 或 Debian 12，纯净系统即可，不需要装宝塔之类的面板。

带宽按「每名玩家 0.5–1 Mbps 上行」估算，8 人服建议 10 Mbps 以上；按流量计费的机型要注意游戏是持续上传。

> **系统盘**：系统盘至少 40 GB。七日杀服务端本体约 12 GB，加上存档和 14 份备份，20 GB 很快就会满。


## 2. 配置安全组

在云控制台的「安全组 / 防火墙」里加规则：

| 方向 | 协议 | 端口 | 来源 | 用途 |
| --- | --- | --- | --- | --- |
| 入站 | TCP | 22 | 你的 IP | SSH 登录 |
| 入站 | TCP | 443 | 0.0.0.0/0 | 面板 HTTPS（反代后） |
| 入站 | UDP | 26900-26903 | 0.0.0.0/0 | 游戏端口，必须开放 |
| 入站 | TCP | 7777 | 你的 IP | 面板直连，仅供调试 |

**不要把 7777 对全网开放。** 面板是管理后台，暴露在公网等于把服务器控制权交出去，正确做法是反代加 HTTPS，或只允许自己的 IP 访问。

游戏端口只放 UDP 是本项目最常见的踩坑点：只开 TCP 时服务器能启动、面板也正常，但玩家始终连不上。

## 3. SSH 登录并安装

```bash
ssh ubuntu@你的公网IP
```

然后按 [Linux 安装](/docs/install-linux/) 走一遍：建账号、放二进制、写配置、注册 systemd。

面板监听建议改成只监听本机，由反向代理对外：

```yaml
listen: 127.0.0.1:7777
```

## 4. 反向代理加 HTTPS

### Caddy（推荐，自动申请证书）

```bash
sudo apt install -y caddy
sudo tee /etc/caddy/Caddyfile >/dev/null <<'EOF'
panel.example.com {
    reverse_proxy 127.0.0.1:7777 {
        flush_interval -1
    }
}
EOF
sudo systemctl reload caddy
```

`flush_interval -1` 让 Caddy 不缓冲响应，否则面板的实时日志和任务进度会卡住不动。域名 A 记录指到公网 IP，证书会自动签发。

### Nginx

```nginx
server {
    listen 443 ssl;
    server_name panel.example.com;

    ssl_certificate     /etc/letsencrypt/live/panel.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/panel.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:7777;
        proxy_http_version 1.1;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # 面板使用 SSE 推送日志与任务进度，必须关闭缓冲
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
    }
}
```

## 5. 告诉面板它在反代后面

代理生效后修改 `config.yaml`，否则登录 Cookie 的 Secure 属性和公告里的链接会不对：

```yaml
publicBaseURL: https://panel.example.com
trustProxy: true

session:
  secure: true
```

改完重启面板：

```bash
sudo systemctl restart 7dtd-admin
```

## 6. 验收

```bash
curl -sI https://panel.example.com/health | head -1
```

返回 `200` 后，用浏览器登录，依次确认：

1. 仪表盘能显示主机资源
2. 任务中心有实时连接指示
3. 「日志」页能看到滚动输出

如果登录后立刻被踢回登录页，多半是 `session.secure` 与访问协议不一致，或 `trustProxy` 没开。

## 成本提示

游戏服务器是持续占用型负载，不要用突发性能实例（共享 CPU 的入门款），CPU 积分耗尽后帧率和生成速度会断崖式下跌。选通用型或计算型实例更稳。
