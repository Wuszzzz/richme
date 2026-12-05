# RICHME MCP 钱包连接

RICHME 0.73.1 在同一个 Go 服务中提供 `/mcp`，使用官方 Go MCP SDK 的 Streamable HTTP 协议。也提供 `ledger mcp-stdio`，供需要本地进程连接的客户端使用，无需额外安装 Node/Python 服务。Linux/Docker 部署沿用同一个服务和 SQLite 数据目录。

## 数据与权限

连接的是 **RICHME 当前保存的实时账本**。原先的 `pixiu-local` 小组件只读 MCP 保持独立；本连接不直接修改原 Pixiu App 的数据库。

MCP 复用 H5 的业务接口、账本成员权限、计算、审计、版本检查和软删除逻辑。API Key 属于一个现有用户，覆盖该用户当前有权访问的账本；成员权限撤回、用户停用、API Key 撤销或到期后会立即拒绝相应访问。`read` API Key 只允许读取及只读计算；`read_write` 还受账本 owner/editor/viewer 角色约束。

提供 12 个工具，映射当前 181 项钱包操作（91 项读取/计算、90 项写入）。能力目录由 Go 路由和 JSON 请求类型生成，查看源码入口为 `server-go/internal/ledger/mcp_operations.json`。以后增加业务接口后运行：

```sh
cd server-go
go generate ./internal/ledger
```

| 工具 | 用途 |
| --- | --- |
| `richme_status` | 当前连接、账号、权限、版本及北京时间日期 |
| `richme_list_books` | 可访问账本及成员角色 |
| `richme_schema` | 完整账本的业务表、视图、字段及编辑范围 |
| `richme_query_rows` | 所有可用对象的分页、日期、搜索、排序、字段过滤 |
| `richme_dashboard` | 任意起止日期的收支、资产等统计 |
| `richme_workflows` | 所有记账流程、字段和账户要求 |
| `richme_capabilities` | 业务操作发现与详细请求字段，包括预算、计划、基金净值、投资、借贷、保险、AA、目标、附件、导入等 |
| `richme_read` | 执行目录中的读取与只读计算操作 |
| `richme_write` | 执行目录中的写入业务 |
| `richme_write_transaction` | 新增或编辑交易 |
| `richme_delete_transaction` | 软删除指定交易 |
| `richme_save_catalog` | 新增或编辑允许写入的资料 |

不提供任意 SQL、任意 URL 转发、密码/API Key 查询、用户管理、成员权限修改或服务器管理。交易表须通过交易业务写入，不能用资料接口绕过计算。

## API Key 授权

登录 H5，进入 **设置 → MCP 钱包连接 → 创建 API Key**。填写 Key 名称，选择仅读取或读取与写入，以及 30/90/365 天有效期。创建后 API Key 仅显示一次，列表只展示名称、权限和到期时间，可以随时撤销。

通用 MCP 客户端配置：

```text
Transport: Streamable HTTP
URL: http://127.0.0.1:18770/mcp
Authorization: Bearer <API_KEY>
```

API Key 与 H5 登录会话独立；不能拿 H5 session token 调用 `/mcp`。

自定义 HTTP 客户端也可使用 `X-API-Key: <API_KEY>`。两种请求头任选一种，同时发送或重复发送授权头会被拒绝。Key 不放在 URL 查询参数中。

Key 创建和管理使用登录后的 `/api/me/mcp-keys`（GET 列表、POST 创建、DELETE `/{id}` 撤销）。创建响应仅返回一次 `api_key`，列表不包含 Key 明文或哈希。原 `/api/me/mcp-tokens` 和已有 Key 保持兼容。

## 本机 Codex / stdio

也可以由有权读取服务器数据目录的本机管理员生成 API Key 文件。该命令只操作服务器索引库的 `mcp_tokens` 表，不修改任何账本业务记录，不会覆盖已有输出文件；文件权限为 `0600`，数据库只保存 API Key 哈希。

```sh
ledger mcp-key --data-dir /path/to/data --user YOUR_USERNAME \
  --name 'Codex 本机钱包连接' --scope read_write --days 365 \
  --key-file /private/path/richme-mcp-key

codex mcp add richme -- /absolute/path/ledger mcp-stdio \
  --url http://127.0.0.1:18770/mcp \
  --key-file /private/path/richme-mcp-key
```

API Key 文件只保留 API Key 本身及结尾换行。`mcp-stdio` 拒绝其他用户可读的文件，不会把 API Key 或财务数据输出到诊断日志；stdout 只用于 MCP 协议。stdio 与服务端每次调用都检查当前权限和 API Key 状态。

stdio 还支持 `RICHME_MCP_API_KEY_FILE` 指定私有 Key 文件，或通过进程环境变量 `RICHME_MCP_API_KEY` 注入 Key。显式 `--key-file` 优先，其次为环境中的文件路径，最后才使用环境里的 Key 值。旧 `--token-file`、`RICHME_MCP_TOKEN_FILE` 和 `mcp-token` 命令继续兼容。

支持原生 Streamable HTTP 的 Codex 客户端也可以配置：

```toml
[mcp_servers.richme]
url = "http://127.0.0.1:18770/mcp"
bearer_token_env_var = "RICHME_MCP_API_KEY"
```

将 `RICHME_MCP_API_KEY` 注入客户端进程环境，配置文件里只填写环境变量名。

本机已配置的服务器名称为 `richme`，与旧 `pixiu-local` 区分。配置可通过 `codex mcp get richme` 查看。Codex 当前正在运行的工具集合未必自动刷新；在 MCP 设置中重启该连接，再以 `/mcp` 查看是否已连接。配置方式参考 [Codex 官方 MCP 文档](https://developers.openai.com/codex/mcp)。

## 查询与写入示例

先调用 `richme_list_books` 确认账本，再调用 `richme_schema` 或 `richme_workflows`。表和视图使用 `richme_query_rows` 分页，每页最多 500，默认 100；根据 `total` 继续读取。支持 `filters: {"AccountID":"..."}` 等精确字段过滤，字段由服务端白名单验证。

`richme_dashboard` 传入 `book_id/start/end`，日期格式 `YYYY-MM-DD`，含起止当天，按北京时间解释“本周/本月”。各币种应依业务报表的换算与估值状态解释。

基金历史净值、净值工作区、账户持仓和投资收益可先按 `funds`、`nav`、`holdings`、`investment` 在 `richme_capabilities` 中搜索，再以完整操作 ID 获取 `body_schema`、路径参数和查询参数。字段类型来自实际 Go 请求结构；必填及关联要求由 workflows 和业务校验确定。

新增交易示例（ID 先从对应账本读取）：

```json
{
  "book_id": "账本ID",
  "transaction": {
    "kind": "expense",
    "date": "2026-12-05",
    "account_id": "现金账户ID",
    "category_id": "餐饮分类ID",
    "amount": "28.80",
    "remark": "午饭",
    "request_id": "每次新操作生成的唯一ID"
  }
}
```

交易参数中的金额、价格、份额为十进制字符串；`catalog.fields` 按表 schema 的字段类型传值（例如数值字段 `Price`）。修改/删除前先读详情或查询行，取最新 `revision`/`_revision` 或业务 `etag`。交易和资料新增、修改、删除必须提供 `request_id`，重试沿用同一值；同 ID 内容不同或版本落后会返回 409。其他专用业务沿用其原有的版本和执行确认字段，先查能力目录。

附件上传通过 `richme_write` 调用对应操作，提供 `data_base64`、不含路径的 `filename`、`content_type` 和 `form: {"request_id":"唯一ID"}`。文件最大 10 MiB。读取文本附件返回文本，其他文件返回 base64；单次结果最大 16 MiB，超限时使用分页或缩小范围，不会静默截断。

## 服务器部署

外网客户端使用 `https://你的域名/mcp`，继续使用相同 Go 服务、账号和数据库；无需开放另一套数据库端口。已有 HTTPS 反向代理保留原始 Host 即可。stdio 适配器仅允许回环地址使用 HTTP，远程地址必须 HTTPS，且不会向重定向目标转发API Key。当前是独立 API Key 认证，不提供 OAuth 登录流程。

构建需要 Go 1.25 或以上，与当前官方 MCP SDK 要求一致；项目中的 Linux/Docker 构建基础镜像已同步。当前只更新本机运行，未生成发行包，也未部署到外部服务器。

## 验证记录

Go 集成测试通过真实 MCP HTTP 握手和工具调用验证账本/表/流程读取、基金净值、交易新增/修改/软删除、资料版本、附件上传下载、请求重放、只读API Key、viewer/editor、跨账本隔离、API Key到期/撤销、用户停用和跨来源拒绝。

独立 Node MCP SDK 客户端通过 stdio → HTTP → Go 业务链路，在合成账本写入期初 1000、收入 500、支出 28.80，读取交易明细与月度报表，重复同一请求未产生重复账目。私人账本只作读取核验，写入测试均在合成数据中进行。
