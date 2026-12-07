# RICHME

可以自己部署的个人与家庭记账工具。使用 **Go + SQLite + H5**，支持多用户、多账本、同一本账本协作，以及通过 API Key 授权的 MCP 钱包查询与记账。

服务端直接提供网页，不需要 Node.js 运行环境。手机可以使用浏览器、PWA，或仓库里的 Android WebView 外壳。

## 快速运行

在准备部署的服务器上执行：

```sh
git clone https://github.com/Wuszzzz/richme.git
cd richme
docker compose up --build -d
```

打开 <http://127.0.0.1:18770/>，首次创建管理员，再创建账本。默认只绑定服务器回环地址；外部访问可配置自己的 HTTPS 反向代理。数据保存在 `ledger-data` Docker 卷中，升级时保留这个卷。

也可以从源码运行，需要 Go 1.26 和支持 CGO 的 C 编译器：

```sh
cd server-go
go run ./cmd/ledger
```

源码模式同样访问 <http://127.0.0.1:18770/>。前端由 Go 直接提供，不需要启动独立的前端开发服务。完整的 Linux、Docker、systemd、备份和恢复步骤见 [自部署说明](docs/deployment.md)。

## 功能

- 多用户、多账本，账本所有者、编辑和只读权限；账本 emoji 与切换菜单。
- 收入、支出、退款、转账、信用卡、借贷、分期、定存、预算、周期计划。
- 基金、证券、债券、贵金属、数字货币、期货、保险和物品资产记录与历史估值。
- 订阅、心愿、存钱目标、AA 活动、分类标签、人员与机构资料。
- 收支统计、现金流、投资收益、资产负债、明细下钻和 CSV 导出。
- Excel `.xlsx`、CSV、TSV 账单导入；附件、账本导出与服务器备份。
- MCP API Key 的读写权限和有效期管理；API、并发版本校验与幂等写入。
- 手机布局、深浅色、快捷键、离线待同步队列和未保存资料保护。

项目仍在持续开发。现有录入流程覆盖已整理的交易类型，但复杂计息、原始格式迁移、行情来源、Android 真机与离线业务仍需结合实际场景验证。投资相关功能用于记账和分析，不会向银行、基金公司或交易所下单。

最新版本：[0.75.0 更新说明](docs/releases/0.75.0.md)，包含查询与报表、计划与待摊、离线恢复以及导航和同步状态改进。

## 存储与同步

一个服务实例管理一个账号索引库和多个独立 SQLite 账本。不同设备、同一账本的成员通过同一个服务端读写数据。

当前支持 SQLite 自部署；不提供 PostgreSQL/MySQL 驱动，也没有实现 iCloud/CloudKit 双向同步。不要让多个服务实例共同写入同一个数据目录，也不要通过云盘同步正在运行的 SQLite 文件。

## MCP 与 API

在“设置 → MCP 钱包连接”中创建 Key，分别配置账本范围、读写权限与有效期。MCP 入口是服务地址下的 `/mcp`。Key 只显示一次，请在自己的客户端安全保存。

- [MCP 接入](docs/mcp.md)
- [查询与业务 API](docs/api.md)
- [自部署、备份与恢复](docs/deployment.md)
- [结构与兼容性](docs/architecture.md)
- [页面路由与返回](docs/navigation.md)
- [从小贝养基导入基金持仓](docs/xiaobei-import.md)
- [证券市场目录与选择](docs/security-directory.md)
- [剩余计划收支](docs/planned-assets.md)
- [完成度与后续验收](docs/development-status.md)

## 开发检查

Node.js 只用于前端测试，不参与服务运行：

```sh
npm ci
npm test
cd server-go
go test ./...
go vet ./...
```

仓库提供 GitHub Actions，执行源码检查、前端回归、Go 检查和 Docker 验证。提交前请同步目标分支并保留本地改动。

## 资源和许可

本仓库以 [MIT License](LICENSE) 发布。公开版的账户图标是 RICHME 自行绘制的 SVG 文字标识和类型图标，**不是银行官方标志**。仓库不包含 Pixiu/iCost 的安装包、原版图片、真实账本、附件、数据库密钥或私人服务器配置。

Pixiu 等名称仅用于说明数据格式兼容性和功能参考；RICHME 是独立项目。依赖与资源说明见 [第三方说明](THIRD_PARTY_NOTICES.md)。安全问题请参阅 [安全说明](SECURITY.md)。
