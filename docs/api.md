# Go 查询与记账接口

统一前缀 `/api`。除 `/status`、`/setup`、`/login` 外均需 `Authorization: Bearer <登录令牌>`。账本角色决定读写权限。完整结构账本与早期基础账本的数据接口分开；下表为完整结构接口。

| 方法与路径 | 用途 |
| --- | --- |
| `POST /setup` | 仅空实例创建首位管理员 |
| `POST /login`、`POST /logout`、`GET /me` | 会话 |
| `POST /users` | 管理员创建用户 |
| `GET /books` | 当前用户可访问的账本 |
| `POST /full/books` | 创建完整结构的空账本；`name`、`currency: CNY` |
| `POST /full/import?name=账本名` | 导入并校验 JSON 快照，成功后发布为新账本 |
| `GET /books/{book}/members`、`PUT /books/{book}/members` | 成员列表、所有者添加或修改 editor/viewer |
| `DELETE /books/{book}/members/{user}` | 所有者移除非 owner 成员 |
| `GET /books/{book}/native/objects` | 对象、字段和可编辑标记 |
| `GET /books/{book}/native/rows/{object}` | 表／视图查询 |
| `GET /books/{book}/native/dashboard?start=YYYY-MM-DD&end=YYYY-MM-DD` | 收支、资产、分类、每日趋势、日历计数、预算、报销和历史资产曲线 |
| `POST /books/{book}/native/catalog/{table}` | 创建支持维护的资料；`fields` 对象 |
| `PATCH /books/{book}/native/catalog/{table}/{key}` | 修改资料；`fields`、`revision` |
| `DELETE /books/{book}/native/catalog/{table}/{key}` | 软删除资料；`revision` |
| `GET /books/{book}/native/categories/{key}/transactions?start=...&end=...` | 含子分类的期间记录，最多 500 条 |
| `GET /books/{book}/native/operations` | 当前支持写入的业务类型 |
| `POST /books/{book}/native/transactions` | 创建受支持的业务交易 |
| `PUT /books/{book}/native/transactions/{key}` | 修改受支持的交易；需 `revision` |
| `DELETE /books/{book}/native/transactions/{key}` | 删除受支持的交易；需 `revision` |
| `GET /books/{book}/native/holdings` | 基金份额、成本、正式净值市值与收益 |
| `POST /books/{book}/native/funds/{key}/refresh-nav` | 从固定东方财富 HTTPS 来源更新历史公布净值 |
| `POST /books/{book}/native/funds/{key}/nav-refresh-review` | 获取正式净值差异预览，或按原预览/请求ID确认保存；详见[净值核对](fund-nav-review.md) |
| `GET /books/{book}/native/export` | 所有者导出账本数据；不含附件、成员和操作历史 |

查询参数：`limit` 为 1–500，`offset`，`search`，`order=字段名`，`desc=1`，`filter.字段名=值`，`start` 和 `end`。`deleted=1` 包含已删除原始表记录。对象和字段使用服务器白名单，不接受任意 SQL。表记录返回 `_revision`，保存时传回；版本过期返回 409。

例如查询基金档案使用 `GET /books/{book}/native/rows/Fund`；历史净值使用 `GET /books/{book}/native/rows/FundPrice?filter.FundID={基金ID}&order=ChangeDate&desc=1`。所有金额、币种和日期语义仍以对应业务为准。

交易的 `amount`、`price`、`quantity`、`fee` 等使用十进制**字符串**。收入支出最少提供 `kind`、`date`、`account_id`、`category_id`、`amount`；转账使用 `to_account_id`；兑换还需要 `to_amount`。基金交易提供 `fund_id`、基金账户 `account_id`、资金账户 `to_account_id`、`quantity`、`price`，手续费可选。请求去重使用 `request_id`，重放不同内容会返回冲突。

## 扩展业务、附件与服务管理

基础录入现在由 `/native/workflows` 提供分组、账户类型及字段说明；`/native/operations` 保持 kind → 类型 ID 的兼容结构。当前为 88 个流程、86 个基础类型 ID，复杂选项限制见 `coverage.md`。

| 方法与路径 | 用途 |
| --- | --- |
| `GET /books/{book}/native/workflows` | 分组表单定义和基础类型覆盖清单 |
| `GET /books/{book}/native/transactions/{key}` | 读取可编辑的业务参数；旧记录从原明细还原 |
| `GET /books/{book}/native/portfolio` | 证券、债券、贵金属、数字货币的持仓与移动加权成本 |
| `GET /books/{book}/native/aa/{key}` | AA 活动逐人分摊、垫付、结算和余额 |
| `GET/POST /books/{book}/native/transactions/{key}/attachments` | 附件列表／上传，上传为 multipart 字段 `file`，最多 10 MB |
| `GET/DELETE /books/{book}/native/attachments/{key}` | 附件下载／软删除；删除需 revision |
| `GET/POST /books/{book}/native/schedules` | 周期计划列表／创建 |
| `PUT/DELETE /books/{book}/native/schedules/{key}` | 更新／删除计划 |
| `POST /books/{book}/native/schedules/{key}/execute` | 记入下一笔到期计划；服务端按上海日期检查 |
| `GET /books/{book}/native/budget-rules?at=YYYY-MM-DD` | 新预算方案与指定期间的执行情况 |
| `POST /books/{book}/native/budget-rules` | 创建预算规则 |
| `PUT/DELETE /books/{book}/native/budget-rules/{key}` | 更新／删除预算规则 |
| `POST /books/{book}/native/actions/{wish,renew,batch}/{key}` | 心愿实现、订阅续费、批量模板原子入账 |
| `POST /me/password` | current_password、new_password；撤销旧令牌并返回新 token |
| `GET /users` | 管理员用户列表，不返回密码哈希 |
| `PATCH /users/{user}` | 管理员启用／停用普通用户：disabled |
| `POST /users/{user}/password` | 管理员重设：current_password 为管理员本人密码，new_password 为目标用户新密码 |

扩展交易使用 `object_id` 关联证券／金属／数字货币／债券／理财产品／物品／期货产品；`interest` 为本次利息或理财收益；货币基金分红可传 `reinvest:true`。基金转换使用 `fund_id`、`to_fund_id`、`quantity`、`price`、`to_quantity`、`to_price`、`fee`。批量物品使用 `items:[{object_id,category_id,quantity,price}]`。AA 使用 `event_id`、`people`、`person_id`。

分期开立提供 `periods`、`first_date`、每期 `fee`；逐期入账用 `installment_id`。期货使用 `expiry_date`、`direction:0/1`（多／空）、`quantity`（手）、`price`、开仓 `margin`（0–1 的保证金比例）和 `fee`。

周期计划提供 `name,start,end,unit:day/week/month/year,interval,limit,automatic,paused,template`，更新传 revision；`limit:0` 为不限期。`template` 是固定金额收支、转账或保费操作。自动服务每分钟执行每个到期计划的一笔，追补期间不重复入账；创建人失去编辑权限或被停用后停止执行。

预算规则提供 `name,period:month/quarter/year/custom,start,end,amount,categories,tags,exclude_tags,rollover,paused`；更新传 revision。金额为 CNY；空分类表示全部支出，自定义期间不允许结转。结转包含从开始日以来每期额度减实际支出。

执行操作请求为 `{date,account_id,request_id,revision}`。心愿操作需要记账账户及 WishDetail 版本；订阅续费用 Subscribe 版本和资料内扣款账户；模板整批按所选日期录入。返回 transaction_ids。已有关联的心愿／续订交易需删除后重新执行；撤销续费必须从最新一笔开始。

JSON 备份仍兼容 `pixiu-portable-v1` 原表格式，并新增可选 `files`、`schedules`、`budget_rules`、`action_effects`。附件以 base64 保存并检查 SHA256；导入体最大 512 MB。新周期计划在恢复账本时归属于导入人。原始 Pixiu 导出不包含这些扩展。

Dashboard 新增 `valuation_warnings` 和 `assets_summary.valuation_complete`。信用卡账户同时提供 `BilledBalance` 和 `UnbilledInstallments`；产品总负债包含未出账分期，原 AccountBalance 查询继续保留原结构口径。

离线只允许新增交易进入本机队列，恢复联网后使用原 request_id 发送到同一接口。已有记录的修改和删除继续要求在线版本检查；服务端不会接受任意冲突覆盖。


## 账户流水

`GET /api/books/{book}/native/accounts/{account}/transactions`

支持 `start`／`end`（含端点，可省略）、`search`（备注或交易类型）、`limit`（默认 50，上限 500）、`offset`。要求当前用户属于该账本，只读成员也可查询。按交易合并 `TransBalanceDetail` 后分页，同笔拆分和手续费不会重复占据多行；按日期、时间、原排序和交易 ID 倒序稳定排列。返回 `total`、`rows`、`limit`、`offset`，行含交易 ID、日期、时间、类型、备注、标签和 `ChangeAmount`。该值是所选账户现金变动，不代表投资市值或持仓数量；账户当前估值继续使用 dashboard / portfolio。
