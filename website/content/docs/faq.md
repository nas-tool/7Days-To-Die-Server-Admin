---
title: 常见问题
description: 装不上、连不上、卡住时的排查顺序
order: 9
---

# 常见问题

## 面板打不开

先确认进程和端口：

```bash
sudo systemctl status 7dtd-admin
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:7777/health
```

- 本机 `curl` 返回 200，但外网打不开 → 安全组 / 防火墙没放行，或 `listen` 还是 `127.0.0.1`
- 本机也不通 → 看 `journalctl -u 7dtd-admin -n 50`，常见是端口被占用或配置文件语法错误
- 报 `bind: address already in use` → 换端口，或 `ss -lntp | grep 7777` 找出占用者

## 登录后立刻被踢回登录页

基本是 Cookie 的 Secure 属性与实际访问协议不一致：

| 情况 | 处理 |
| --- | --- |
| 用 HTTPS 访问，但 `session.secure` 是 `false` | 改成 `true`，或设置 `publicBaseURL: https://...` |
| 用 HTTP 访问，但 `session.secure` 是 `true` | 改成 `false` |
| 面板在反代后面 | 设置 `trustProxy: true` |

## 默认账号密码是什么

首次启动时数据库为空，会创建 `admin / admin`。登录后强制改密，改完才能用其他功能。

如果已经把密码忘了，且没有其他管理员账号，只能停掉面板、备份并删除 `data/panel.db` 里的账号数据后重新初始化——这会丢掉审计与任务记录，操作前先备份。

## 玩家连不上服务器

按这个顺序查，绝大多数是第 2 条：

1. 面板仪表盘是否显示「运行中」
2. 端口是否只放行了 **TCP**，游戏走的是 **UDP 26900–26903**
3. 云服务器安全组是否放了同样的 UDP 段
4. `ServerPort` 是否被改过，玩家要用同样端口连接
5. `ss -lunp | grep 26900` 确认端口真的在监听

## 面板显示服务器已停止，但进程还在

先看是不是被系统杀掉了：

```bash
dmesg -T | grep -i "killed process"
```

出现 `Out of memory: Killed process ... 7DaysToDieServer` 就是内存不足。4 GB 机器跑服务端很容易触发，加 swap 只能缓解：

```bash
sudo fallocate -l 4G /swapfile
sudo chmod 600 /swapfile
sudo mkswap /swapfile && sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
```

根因还是内存不够，长期方案是升到 8 GB 以上。

## 重启面板后游戏也停了

systemd 单元少了这两行：

```ini
KillMode=process
SendSIGKILL=no
```

默认的 `control-group` 模式会把同 cgroup 内的子进程一起杀掉。加上后 `systemctl restart 7dtd-admin` 只重启面板。

Windows 上不要用任务管理器「结束进程树」，同样会连带杀掉游戏。

## 官方 WebDashboard 打不开

该版本官方 WebDashboard 只提供 HTTP，不支持 HTTPS。访问 `https://` 一定失败：

```text
http://服务器IP:8089/app
```

登录需要先创建 Web 令牌：

```text
webtokens add <名称> <密钥> <等级>
```

密钥只允许字母、数字和下划线，带连字符会创建失败。另外要在 `serveradmin.xml` 里给对应等级开放 webdashboard 权限。

## 模组全部显示损坏

检查模组包里的 `ModInfo.xml`。7DtD 官方格式是**属性式**：

```xml
<Name value="模组名"/>
<DisplayName value="显示名"/>
```

面板同时兼容文本式 `<Name>模组名</Name>`，但两者都没有时会标记为 `broken`。手工改过的 ModInfo 最常见的问题就是标签写成了文本式却忘了闭合。

## 模组装完没生效

模组变更需要**重启游戏服务器**才会加载。面板在安装或启用/禁用后会提示「需要重启」，回仪表盘点一次重启即可。

另外确认模组适配的服务端版本。社区库卡片上标注的版本是发布包自己声明的，安装前和服务器版本核对一下。

## 大文件上传或备份卡住

长操作都走后台任务，返回的是 `job_id`，不会阻塞请求。上传大备份、SteamCMD 下载、模组拉取都在「任务中心」里看进度和输出。

如果任务一直停在某个百分比：

- 看任务详情里的日志输出，通常能直接看到网络错误
- SteamCMD 下载慢多为线路问题，可换镜像或稍后重试
- 面板重启会把未完成的非终态任务标为 `interrupted`，需要重新发起

## 实时日志不动 / 进度条不刷新

面板用 SSE 推送日志和任务进度。反向代理默认会缓冲响应，导致数据被攒着不发。

- Nginx：`proxy_buffering off;`
- Caddy：`flush_interval -1`

浏览器装了广告拦截插件也可能拦截 `/events`，可先换无痕窗口验证。

## 存档在哪，换机器怎么迁移

存档默认在系统用户目录下：

| 平台 | 路径 |
| --- | --- |
| Linux | `~/.local/share/7DaysToDie/Saves` |
| Windows | `%APPDATA%\7DaysToDie\Saves` |

迁移时先停服，把整个存档目录和 `serverconfig.xml` 一起拷到新机器相同相对位置，再改新机器的 `userDataDir` 指过去。

面板的「备份」页也能直接下载存档 zip，适合跨机器搬。

## 更新面板会中断游戏吗

不会。`lifecycle.stopGameOnExit` 默认为 `false`，面板退出不停游戏。升级流程就是替换二进制后 `systemctl restart`。

需要注意的是**任务**：面板重启时正在跑的备份或 SteamCMD 任务会被标记为中断，需要重新发起。建议避开自动备份时段升级。
