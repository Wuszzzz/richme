# 结构与兼容性

RICHME 使用一个 Go 服务提供静态 H5、API 与 MCP，并通过 SQLite 保存账号、成员权限和多个独立账本。浏览器和 Android WebView 复用同一套页面。

| 路径 | 内容 |
| --- | --- |
| `server-go/cmd/ledger` | 启动、初始化、维护和 MCP 入口 |
| `server-go/internal/ledger` | 用户、账本、权限、API、MCP、备份 |
| `server-go/internal/pixiucore` | 兼容数据结构、业务写入、计算、报表与导入 |
| `server-go/internal/runtimeconfig` | JSON、环境变量和命令行配置 |
| `web` | 无需前端构建的 H5、PWA 和设备离线队列 |
| `tests` | 前端交互与数据流回归，使用合成数据 |
| `deploy` | Docker、Linux、systemd 与备份示例 |
| `android` | Android WebView 外壳 |

账本兼容结构包含 111 张基础业务表和 253 个视图，以及 RICHME 自身的权限、版本、审计和业务扩展。结构清单只包含 DDL 与内置字典；真实用户和账目在第一次启动后保存在配置的数据目录中。

资金、持仓与历史资产通过已记录交易和报价计算。缺少估值资料时保留待估值状态；版本冲突不会自动覆盖其他成员的新数据。写入请求保留幂等标记，离线同步按所属账号和账本协调。

原有数据格式的兼容性不等于所有旧产品行为已经完整验证。复杂交易、计算边界和设备行为需要结合自己的场景测试。行情接口是外部公开来源，可用性与数据频率由来源决定。

当前仅有 SQLite 存储驱动。设备间共享使用同一个 RICHME 服务；iCloud/CloudKit、外置 PostgreSQL/MySQL 和多实例并发写同一目录不属于当前能力。
