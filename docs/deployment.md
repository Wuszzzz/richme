# RICHME 自部署

当前主存储为 SQLite：一个服务实例管理账号索引和多个独立账本，手机、H5 和 WebView 连接同一个服务端。保留原有数据库表与计算。不要让多个 RICHME 服务实例共同写入同一数据目录，也不要用云盘同步正在运行的 SQLite 数据库目录。

## Docker Compose

项目根目录执行：

```sh
docker compose up --build -d
docker compose ps
```

默认只监听服务器本机 `127.0.0.1:18770`，持久化目录为 `ledger-data` 卷。镜像内进程使用普通用户，根文件系统只读，数据卷可写；镜像通过 `/readyz` 检查服务就绪状态。

首次打开网页创建管理员，再创建账本。需要从手机或外网访问时，在前面配置 HTTPS 反向代理。例如服务器上 Caddy 的站点配置（替换为自己的域名）：

```caddyfile
richme.example.com {
    reverse_proxy 127.0.0.1:18770
}
```

已有部署升级时保留原卷；不要执行 `docker compose down -v`。

## Docker 单容器

```sh
docker build --build-arg VERSION=0.74.0 -t richme:0.74.0 .
docker volume create richme-data
docker run -d --name richme \
  -p 127.0.0.1:18770:8080 \
  -v richme-data:/data \
  --restart unless-stopped \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --security-opt no-new-privileges:true \
  richme:0.74.0
```

## Linux 发行包，无需 Docker

支持构建 `linux/amd64` 和 `linux/arm64` 目标；生成的服务端采用静态链接，不要求宿主机安装 Go、Node.js 或 SQLite。发行包包含服务端、H5、systemd 单元和安装脚本。

在具备 Docker Buildx 及相应构建平台的机器上：

```sh
./tools/package-linux.sh linux/amd64 0.74.0
./tools/package-linux.sh linux/arm64 0.74.0
```

发行包和 SHA256 校验文件生成到 `dist/`。打包只包含白名单源文件，不包含本机数据库、账号、临时令牌或工具链缓存。打包在构建机架构上运行 Go 编译器；跨架构时自动使用 Zig 编译 SQLite，无需通过 CPU 模拟器运行 Go 编译器。

解压后可以直接运行：

```sh
tar -xzf richme-0.74.0-linux-amd64.tar.gz -C /你自己的空目录
cd /你自己的空目录
./bin/ledger init --config ./richme.json \
  --data-dir ./data --web-dir ./web \
  --listen 127.0.0.1:18770 --backup-dir ./backups
./bin/ledger serve --config ./richme.json
```

`init` 只创建配置，不会创建账号或覆盖已有配置。数据和备份目录在实际使用时创建。首次管理员通过 H5 初始化。

使用 systemd 的 Linux 服务器也可以运行：

```sh
sudo ./deploy/install.sh
sudo systemctl status richme
sudo journalctl -u richme -n 100
```

安装位置为 `/opt/richme`，配置为 `/etc/richme/config.json`，数据为 `/var/lib/richme`。脚本保留已有配置和数据，更新程序文件后重启服务。安装脚本只适用于 Linux + systemd；容器、Alpine/OpenRC 和无 root 环境使用直接运行方法。

## 初始化配置与环境变量

配置示例：

```json
{
  "listen": "127.0.0.1:18770",
  "web_dir": "/opt/richme/web",
  "storage": {
    "driver": "sqlite",
    "data_dir": "/var/lib/richme"
  },
  "backup": {
    "directory": "/var/lib/richme/backups",
    "interval_hours": 24,
    "retain_days": 30,
    "min_keep": 7
  }
}
```

`interval_hours: 0` 为手动备份；默认 `24`，服务运行期间每 24 小时生成一次完整备份。默认保留30天，且至少保留最近7份；可以通过 `retain_days` 和 `min_keep` 调整。

相对路径按配置文件所在目录解析。优先级为命令行覆盖、环境变量、配置文件、默认值。可用变量：

| 变量 | 用途 |
| --- | --- |
| `LEDGER_CONFIG` | 配置文件路径 |
| `LEDGER_LISTEN` | 监听地址 |
| `LEDGER_DATA_DIR` | SQLite 数据目录 |
| `LEDGER_DB_PATH` | 兼容已有部署，指定索引文件，优先于数据目录变量 |
| `LEDGER_WEB_DIR` | H5 文件目录 |
| `LEDGER_BACKUP_DIR` | 完整服务器备份目录 |
| `LEDGER_BACKUP_INTERVAL_HOURS` | 自动备份间隔，默认24小时，0为手动 |
| `LEDGER_BACKUP_RETAIN_DAYS` | 备份保留天数，默认30 |
| `LEDGER_BACKUP_MIN_KEEP` | 至少保留的备份数量，默认7 |
| `LEDGER_MIN_FREE_MB` | 磁盘可用空间阈值 |

当前仅实现 `sqlite` 驱动；其他驱动会明确报错，不会静默使用本地库。当前没有 PostgreSQL/MySQL 存储实现。

## 服务器备份与恢复

管理员在“设置 → 服务器与备份”创建、下载备份。完整 ZIP 包包含账号、成员权限、全部账本、附件与扩展业务数据；每个数据库快照带 SHA256 校验。创建时短暂停住本实例的接口及计划写入，通过 SQLite 快照操作生成文件，不复制仍在变化的 WAL 文件。

单账本“导出当前账本”用于单本迁移，不包含服务器账号与全部成员关系。

恢复到新的空目录：

```sh
./bin/ledger restore --archive /备份路径/richme-backup-....zip --data-dir ./restored-data
./bin/ledger serve --data-dir ./restored-data --web-dir ./web --listen 127.0.0.1:18770
```

恢复会检查路径、文件数量、大小、内容哈希和 SQLite 完整性，拒绝覆盖非空目录。当前自动恢复最多处理 1000 个数据库文件、总展开大小 8 GiB；更大部署请使用停服后的完整目录／卷备份方法。服务端进程应使用恢复后的目录；替换现有部署前先停服务，再调整配置，保留旧目录便于回退。运行服务的用户必须有数据和备份目录的写权限。

systemd 单元仅允许写 `/var/lib/richme`。若备份放在其他挂载目录，需要同时配置该目录权限和 systemd 的 `ReadWritePaths`，然后重启服务。

## iCloud 的适用范围

Mac 本地运行时，可以将 `backup.directory` 配置为自己已同步的 iCloud Drive 文件夹。RICHME 输出完整的备份 ZIP，Apple 系统负责该文件夹的同步。恢复仍需要显式运行恢复命令。这是文件备份，不是 CloudKit 双向同步；Linux/Android 也不会因此自动获得 iCloud Drive 客户端。

CloudKit 的网站/WebView 接入在技术上可行，但需要自己的 Apple 开发者配置、CloudKit 容器、用户认证和冲突处理。不能复用 Pixiu 的私有容器。当前未实现该接入。

Apple 官方说明：[CloudKit](https://developer.apple.com/icloud/cloudkit/)；[Web Services 初始化和认证](https://developer.apple.com/library/archive/documentation/DataManagement/Conceptual/CloudKitWebServicesReference/SettingUpWebServices.html)。


## 验证范围

源码包含前端回归、Go测试、备份恢复及Docker验收脚本；GitHub Actions在Linux上运行这些检查。实际设备、浏览器通知送达、第三方行情与复杂交易需要结合自己的部署验证，不能把CI通过等同于所有财务场景和Android真机已验收。

## 从浏览器安装到桌面

0.47 起提供 Web App Manifest、192／512 PNG 和安全留白的 maskable 图标，`display: standalone`。安卓 Chrome／Edge 通过浏览器菜单“安装应用／添加到主屏幕”，桌面 Chromium 可使用地址栏安装入口；浏览器提供 `beforeinstallprompt` 时，“设置 → 安装与设备”显示安装按钮，由用户点击后才调用提示。取消后不反复弹窗。现有 Android WebView 外壳继续使用同一 H5，不需要新发行包。

手机必须使用可访问的 HTTPS 服务地址。手机上的 `127.0.0.1` 指手机本机；Mac 的本机开发地址不能直接作为手机服务地址。HTTPS、证书和访问地址使用现有反向代理部署配置；本功能不会自动开放监听、网络端口或绕过浏览器安全限制。

安装只增加启动入口，不创建数据库副本、不移动服务器数据、不自动下载全部账本。首次登录仍需联网；离线需先打开页面并下载当前账本，已有离线队列保留在当前设备。设置页区分离线页面资源是否就绪与完整账本下载，不把浏览器安装成功当成全部财务数据已可离线。页面与安装资源随服务器更新；单独关闭浏览器或换设备不会把本机待同步操作搬到其他设备。

本机已验收manifest及PNG媒体类型、图标尺寸、服务资源、设置入口与390px布局；安装提示的一次消费、取消、安装完成事件和迟到读取通过模拟浏览器事件测试。未在用户Android真机完成实际系统安装，不据此声称真机已验收。


## 浏览器系统通知

用户可在设置主动开启本设备和本账本的到期通知。需要HTTPS与支持Push API的浏览器，服务端需要访问浏览器官方推送服务。完整备份包含通知密钥及设备订阅，请保密；单账本导出不含设备。WebView使用站内提醒。能力和验收边界见[系统通知说明](system-notifications.md)。
