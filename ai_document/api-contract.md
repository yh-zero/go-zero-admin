# API 契约（前后端共同遵守）

本文规定后台与 App 的对外行为。改动先更新契约，再同步两端。🚧 表示约定或真实联调尚未完成，✅ 表示对应范围已联调。

## 响应与认证

### 响应格式

业务成功与常规业务错误使用 HTTP 200 信封：`{ "code": 200, "msg": "操作成功", "result": {} }`。HTTP 200 不等于业务成功；`/ready` 未就绪返回 HTTP 503。错误响应可不包含 `result`。成功由 `httpx.SetOkHandler` 包装，错误走 xerr，不另造信封。

### 验证码与登录

验证码和登录公开，刷新须提供刷新令牌，其他认证接口须有有效会话。

- `GET /v1/sys/auth/captcha` 返回 `enabled/captcha_id/image_base64/expires_at`。启用时 ID 为 64 位 hex、图片为 PNG data URI、时间为 Unix 秒；关闭时分别为空串、空串、0。前端仅在明确收到 `enabled:false` 时隐藏验证码，配置失败暂停登录。
- `POST /v1/sys/auth/login` 返回 `access_token/expires_at/refresh_token/refresh_expires_at/session_id`。`POST /v1/sys/auth/refresh` 一次性轮换刷新令牌，并发使用同一令牌至多成功一次。刷新时账号不存在返回 401，查询账号遇到数据库错误返回 505，客户端保留当前会话。
- 连续 5 次密码失败临时锁定 15 分钟，只影响新登录；到期重新计数，管理员可提前解锁，业务码 10008。
- 登录、退出、撤销会话和账号变更等事务外安全事件在结果确定后由 admin-rpc 单独排队，按事件发生时间写入 `sys_audit_log` 的 `module=security`。异常登录先核对历史再记录本次登录，安全事件和提醒可能稍后可见。不保存密码、令牌或完整请求体。
- 异常登录：已有成功登录后，本次 IP 和设备均不在最近 30 天记录中时生成 `abnormal_login`；全局工作区和安全中心提示最近 7 天数量。用户可关闭当前提醒，新异常重新提醒。

### 会话与权限

- 请求头：`Authorization: Bearer <access_token>`；多部门用户可传 `X-Dept-Id`，但必须是服务端允许的部门。权限码格式为 `sys:<模块>:<动作>`，前端隐藏不能替代服务端鉴权。
- 退出、撤销、改密或启停状态实际变化后，旧访问令牌和刷新令牌失效；重新启用不恢复旧令牌。刷新返回的 `expires_at` 不晚于会话绝对到期时间。
- `POST /v1/sys/auth/logout` 接收 `all_devices`；`GET /v1/sys/auth/sessions` 返回设备字段 `id/device_name/ip/user_agent/created_at/last_seen_at/expires_at/is_current`，`DELETE /v1/sys/auth/sessions/:id` 仅撤销本人会话。
- `GET /v1/sys/auth/security-events` 接收 `page/page_size/action`，仅返回本人事件：`id/action/result/ip/user_agent/detail/created_at`，`abnormal_count` 为最近 7 天异常数。
- 登录签发、改密和启停使用同一用户行锁；App 审核状态变化同样使旧会话失效。浏览器刷新使用 Web Locks，旧标签页不得清除另一标签页的新会话。

## 通用结构

| 项 | 约定 |
|---|---|
| JSON 字段 | snake_case |
| 时间 | int64 Unix 秒；步骤内部时间戳可用毫秒 |
| ID | 业务实体为 int64；会话等字符串标识按接口定义 |
| 分页 | `page/page_size`，默认 1/20，最大 100；响应 `list/total` |
| 部分更新 | 省略/null 保持，显式空值只清空允许字段；数组空集是否清空按接口定义 |

### 账号与密码

- 用户名创建时 2–64 字符；登录和筛选上限 64。
- ✅ 设置类密码至少 8 个 Unicode 字符、最多 72 字节，必须同时包含字母和数字；自助改密不得复用当前密码。强度不足返回业务码 10009。App 注册保留 8–64 字符且不超过 72 字节。
- 用户/部门 `status` 仅 1/2；`dept_id:0` 表示未分配，`avatar_file_id:0` 表示解绑。

### 错误码

| code | 含义 |
|---|---|
| 200 | 成功 |
| 400 | 参数或业务校验失败 |
| 401 | 登录过期或未登录 |
| 402/403/404/409/429 | 令牌失败/无权限/不存在/版本或幂等冲突/用量或限流拒绝 |
| 499/504 | 请求取消/请求超时，写操作结果可能未知，先查询现状 |
| 500/503/505/506 | 内部错误/服务不可用/数据库失败/更新未生效 |
| 10001-10009 | 用户与认证业务码；10008 临时锁定，10009 密码强度不足 |
| 20001-20007 | 角色、菜单、部门、字典、API 业务码 |

## 模块路由

### 可选设备示例

仅在[设备示例](module-example.md)生成的开发副本中注册，默认平台不开放这些路由。前缀为 `/v1/sys/device`。设备字段为 `id、asset_code、name、dept_id、owner_id、version`，归属人和部门取自可信会话，资产编号创建后不可改，软删除后保留编号。

- `GET /list` 接受可选 `page、page_size、keyword`，返回 `list、total`。`GET /:id` 返回 `device`，详情与列表使用相同数据范围。
- `POST /create` 接收 `asset_code、name`。`PUT /:id` 接收 `name、version`。`DELETE /:id/:version` 按原版本删除。写入成功返回空结果。缺权限返回业务码 403，不存在或超出数据范围返回 404，重复编号或版本冲突返回 409。
- `POST /export` 接受可选 `keyword`，按相同数据范围导出 UTF-8 CSV，超过 1000 条时拒绝并提示缩小筛选范围。创建、更新、删除、导出的按钮权限分别为 `sys:device:create`、`sys:device:update`、`sys:device:delete`、`sys:device:export`。

### 默认路由

完整 HTTP 签名从 [admin.api](../go-zero-admin/application/admin/api/desc/admin.api) 按模块查阅。下文 HTTP 短路径接在对应模块前缀后，健康检查 `/ping`、`/ready` 直接从根路径访问。

- [后台模块](../go-zero-admin/application/admin/api/desc/sys)共用 `/v1/sys`，后接认证 `/auth`、用户 `/user`、角色 `/role`、菜单 `/menu`、部门 `/dept`、字典 `/dict`、文件 `/file`、审计 `/audit`、个人资料 `/profile`、API 资源 `/api` 或租户 `/tenant`。
- [通知](../go-zero-admin/application/admin/api/desc/sys/notification.api)用 `/v1/sys/notification`，[异步导出](../go-zero-admin/application/admin/api/desc/sys/export.api)用 `/v1/sys/export`。
- [App 独立认证域](../go-zero-admin/application/admin/api/desc/app/app.api)用 `/v1/app`，[后台 App 管理](../go-zero-admin/application/admin/api/desc/sys/app.api)用 `/v1/sys/app`。
- [AI、工作流与知识库](../go-zero-admin/application/admin/api/desc/sys/ai.api)用 `/v1/sys/ai`，[用量与额度](../go-zero-admin/application/admin/api/desc/sys/ai_usage.api)用 `/v1/sys/ai/usage`。

## 后台管理行为

### 健康与审计

- 普通操作审计和事务外安全事件使用独立的有界内存队列。审计慢、队列满或投递失败不改变业务结果。队列满、写入失败、停机未排空或进程异常退出可能丢失记录，按投递指标监控。业务事务内的校验、登录失败计数、锁定和会话撤销仍同步完成。请求截止时间已过或连接中断时，返回结果可能未知，先核对业务状态。

- `/ping` 返回存活。`/ready` 检查必要 RPC、MySQL 和 Redis，并要求数据库迁移版本唯一、与当前服务匹配且 `dirty=false`。未就绪时返回 HTTP 503。已有租户启用前也检查其独立数据库，通过后才恢复路由。
- 审计记录操作者、路径、结果和耗时，不记录密码、令牌或完整请求体。普通写请求的 `created_at` 为请求结束时的 Unix 秒，排队不改变事件时间。列表的 `dept_id` 来自本次请求实际使用的后台部门，0 表示无部门，历史记录或缺少可信部门信息时为空。
- 列表支持 username/method/path/ip、时间及耗时筛选。`POST /v1/sys/audit/export` 复用筛选导出 UTF-8 CSV（含 BOM），单批最多 10000 行，做公式注入转义。同步及新生成的异步审计 CSV 均在末尾追加 `dept_id`，未记录时留空，已生成文件保持原样。`Audit.RetentionDays=0` 不自动删除，正值按事件时间保留，必须覆盖异常登录回溯期和最近 7 天的提醒窗口。

### 用户、角色与数据范围

- ✅ `GET /v1/sys/user/:id/permissions` 仅超级管理员。返回目标用户角色、授权来源、接口判定和数据范围；`dept_id` 省略使用默认部门，越界 403，停用用户无有效权限。
- ✅ `POST /v1/sys/user/import` 同时要求导入和新增用户权限。CSV 为 UTF-8（可带 BOM），表头 `username,dept_id,real_name`，最多 64 KiB/100 行；先预检，再用相同 CSV、`confirm=true` 和 `row_numbers` 确认。部门必须有效且在操作者范围内，重复账号不覆盖，新账号默认停用。
- ✅ `GET /v1/sys/dept/directory` 使用独立菜单和接口授权，只返回当前部门启用且未删除的直属成员，支持搜索和负责人标记；无有效部门返回 403。
- 用户查询、写入和用户导出分别使用角色的 `read_data_scope/write_data_scope/export_data_scope`。各字段接受 `INHERIT/ALL/DEPT_AND_CHILDREN/DEPT/SELF`，新增和存量默认 INHERIT，继承该角色的 `data_scope`。更新省略保留原值，显式 INHERIT 恢复继承。每次仅合并当前部门域下授予相应接口操作的有效角色范围。用户权限说明中的可见人数按用户列表查询计算。越界目标返回 403，`dept_id=0` 不代表全部部门，`SELF` 不能创建他人。个人资料和认证状态固定本人；`GET /v1/sys/menu/my`、`GET /v1/sys/menu/my/perm-codes` 与本人通知接口只依赖有效会话，不要求菜单管理权限。
- 角色 `code` 创建后不可修改；主部门实际变更和角色分配仅超级管理员执行，禁止移除最后一个有效超级管理员。角色菜单编辑必须携带 `expected_menu_ids`，不一致返回 409，整次回滚；`[]` 表示空集，比较忽略顺序和重复项。
- 修改角色基础、读取、写入或导出范围时，`PUT /v1/sys/role/:id` 在 `expected_scope_values` 对象中提交所改字段在详情中的原值，键名与更新字段一致。缺少实际变更字段的原值返回 400，原值过期返回 409，整次更新回滚。角色表单只发送改动的字段，各范围独立比较。普通资料编辑及旧客户端原样回传当前范围可省略该对象。
- 委派共享角色时，服务端校验目标绑定域中的操作权及对应动作的数据范围。全局绑定要求拥有全局域的对应操作权，无法确定覆盖关系的自定义策略由超级管理员维护。
- 管理员重置密码时，目标在其用户写入范围内且启用；只有全局超级管理员可重置全局超级管理员的密码。本人通过个人改密入口核验原密码。
- 创建角色时授予初始菜单、通过通用角色编辑写入菜单集合（含清空），以及专用菜单分配，均要求在当前部门拥有分配菜单的操作权；仅编辑角色资料无需此权限。
- 用户详情返回 `role_bindings_version`，对应本次读取的角色及部门域绑定集合。用户列表仅返回概要，绑定版本从详情取得。更新用户携带 `role_ids`（含清空）或实际变更主部门时，须提交该次详情的 `expected_role_bindings_version`。缺失或格式无效返回 400，绑定已改变返回 409 并回滚整次编辑；普通资料编辑无需版本。冲突后重新加载详情方可重试。
- 角色详情可选 `include_menu_impact=true` 返回 `menu_impact`，需同时具备目标角色菜单授权管理能力。包含去重绑定人数、可见部门和各部门人数、隐藏部门数、全局域及未分配部门标志、绑定快照。普通管理员只见当前部门明细，超级管理员可见全部；停用但未删除的绑定用户计入影响。授权弹窗按打开时的菜单基线展示新增与撤销，并在保存时提交 `expected_impact_snapshot`。人员或绑定域变化返回 409，即使各部门人数相同也需重新核对。未请求预览的现有接口调用仍按原菜单集合校验。
- 业务角色编码不得使用保留主体或域标识。后台显示和返回业务编码，服务端为 Casbin 分离用户和角色标识；策略与版本在同一事务变更，两端按版本对账，非法快照整份拒绝。
- 创建、编辑、删除和菜单更新提交后按实际变化失效角色 ID/Code 缓存；已删除角色不可恢复。
- 用户删除或更新提交后，头像引用对账失败只记录服务端错误，不返回用户变更失败，后续沿用原操作重试。撤销会话失败仍按安全策略处理。
- 部门负责人使用 `leader_user_id`，0 表示未关联；正值必须是操作者范围内的启用账号，不自动授予角色。部门直属成员沿用用户列表权限，人数不可见时前端显示“—”，不解释为无人。存在子部门、归属用户或成员授权时禁止停用/删除。

### 菜单、字典与 API

- 菜单与字典的 PUT 仅提交改动字段。可选对象 `expected_values` 携带这些字段的原始值，包含该对象时必须逐字段对应，`api_ids` 按集合、`items` 按有序内容比较。空数组、空字符串、0、false 均为有效原值。事务锁内发现旧值变化时拒绝整次写入并返回业务码 409，重新读取后由用户确认。省略整个对象的旧客户端仍支持部分更新。

- `GET /v1/sys/menu/my` 同时返回 `list` 和 `perm_codes`，按钮码由同一批当前部门的有效菜单记录生成，过滤空值、重复项和已关闭的文件权限。空集合返回 `[]`。保留 `GET /v1/sys/menu/my/perm-codes` 用于兼容，服务端操作仍独立鉴权。
- `GET /v1/sys/dict/code/:code` 的 code 从路径绑定。角色、菜单、字典创建时 status 默认 1，仅允许 1/2；角色 data_scope 默认 SELF。
- 菜单创建、移动和子树删除在同一事务处理授权关系及软删除，已删除菜单不能恢复。`POST /v1/sys/api/sync` 按实际注册路由增量 upsert，返回 `added/updated/removed`，`removed` 固定 0。
- 菜单/按钮通过 `sys_permission(menu_id,api_id)` 显式关联 API；角色授权按映射重建，策略只使用 `sub/dom/obj/act`。无映射不隐式获得 API 权限。
- 菜单创建和更新接受 `api_ids`，管理树回显已绑定的 ID 集合。更新时省略该字段保留关联，显式空数组清除全部，非空数组替换集合。未知 API 拒绝整次写入。
- 实际修改 API 关联时，操作者须拥有所增减的接口操作权。菜单已被角色引用时，变更关联或启停带有效 API 关联的菜单，均须有权为每个受影响角色分配菜单，且变更前后的授权均在可委派范围内。涉及自己绑定的角色或内置超级管理员角色，由全局超级管理员维护。状态不变时，省略或原样保存关联不触发委派。
- 非超级管理员不能修改内置超级管理员角色或自己绑定的角色，也不能授予超出自身权限和数据范围的操作。
- ✅ 权限映射完整性检查读取实际注册路由和初始化 SQL：受保护路由必须存在 `sys_permission`，public、本人和仅超级管理员路由必须显式分类；缺失映射或未知 `api_id` 测试失败。

### 通知与任务中心

- `GET /v1/sys/notification/my` 返回本人可见通知、未读数，支持 unread_only 和分页。传 `unread_count_only=true` 时仅统计本人可见的未读通知，忽略分页及 unread_only 筛选，返回 `list=[]`、`total=unread_count`。独立菜单权限不影响本人通知。仅启用通知保留期后，才会分批清理超过保留期的已过期、已下线通知和已读记录。
- `POST /v1/sys/notification/my/read` 支持单条或全部已读，只操作当前会话用户，不依赖菜单权限。通知链接只允许以 `/` 开头的站内路径。
- 管理接口 `GET/POST /v1/sys/notification`、`POST /:id/offline` 需要 `sys:notification:manage`。通知级别为 info/success/warning/error，受众支持 ALL、USER、DEPT、ROLE；过期、下线、未发布记录不可见。
- 账号临时锁定、管理员强制下线、用户导入完成和导出任务完成/失败写入通知；通知失败不掩盖原业务结果。

### 异步导入导出中心

- 任务列表、详情和文件限创建者在创建时的部门身份访问。越出归属的详情和文件按不存在处理。下载用户文件时还须具备当前用户导出权限，且文件中的用户均在当前可导出范围内；范围收窄后可按新范围重新创建任务。

- 用户导入仍使用 `POST /v1/sys/user/import` 的预检与确认流程。用户管理和审计日志列表按当前筛选条件直接创建导出任务；导出接口提供 `POST /v1/sys/export/tasks`、`GET /tasks`、`GET /tasks/:id` 和 `GET /tasks/:id/download`，管理权限为 `sys:export:manage`。不再提供独立导出中心菜单，任务查看和下载位于通知中心的“导出任务”页签。
- 导出类型 users/audit，params 必须是 JSON 对象字符串；任务 pending/running/succeeded/failed，执行采用条件更新原子抢占，防止重复执行。用户导出沿用当前数据范围，审计导出沿用现有筛选，单批最多 10000 行，超过上限直接失败，不静默截断。完成/失败状态更新必须实际影响一行，状态已变化时不发送误导通知。
- 结果以 UTF-8 CSV（含 BOM）保存于任务表，上限 16,777,215 字节，超限明确失败。下载单独设置 30 秒 HTTP 预算。完成或失败通知创建人。启动和运行期间持续领取 pending 任务，running 超过 10 分钟可重新领取，仅当前领取者可写入终态。正常停机中断生成时按原领取凭据退回 pending，退回未确认时由超时接管机制恢复。

- `Export.RetentionDays=0` 默认长期保留。启用后，已成功或失败且完成时间早于保留期的任务从列表隐藏，详情和下载返回业务码 404。后台分批删除任务和 CSV 正文。待执行、运行中或完成时间缺失的任务保留。

### 文件与引用

- 基础版关闭文件服务，当前菜单和权限码隐藏文件入口、`sys:file:*` 与 `sys:app:user:avatar`。后台用户列表、详情和个人资料隐藏头像 ID、地址，库中绑定保留。修改其他资料时省略 `avatar_file_id`，不要回传 0。
- 关闭期间，已通过鉴权的有效文件请求和头像写入返回 HTTP 503、业务码 503。删除仍绑定头像的后台用户也会被拒绝（业务码 503），须先启用文件服务。切换模式后刷新页面重新获取权限。

- 上传前持久登记对象键，确认文件记录和完成登记在同一事务内提交。multipart 转发仅在完整读完文件且字节数与表单一致后提交，读写异常取消上传流。存储或提交结果未知时由后台核对数据库归属，清理未发布对象。首次确认删除成功后至少等待两分钟，复查成功才移除登记。清理失败、进程中断和迟到回执均不能替代复查。已生效的文件继续走原删除和引用规则。

- 文件列表支持名称、类型、扩展名、大小、时间和 `cleanup_pending_only` 筛选；详情及引用仅上传者可读，统计按当前上传者汇总。历史 `sha256` 可为空。
- `POST /v1/sys/file/upload` 接收 `name/content_base64/scene/visibility`，`POST /upload-multipart` 接收 file 及 scene/visibility。单文件最大 10 MiB；头像仅 JPEG/PNG/GIF，拒绝 HTML/SVG 和路径型名称，服务端推断 MIME。
- 私有文件链接、删除和引用新增验证上传者；公开文件链接允许已认证用户读取。头像引用按 `(file_id,ref_type,ref_id)` 幂等维护，删除文件同时检查计数和明细。
- 删除先锁文件并核对上传者和引用，软删后停止提供链接和新增引用；对象存储确认删除后记录 `object_cleaned_at`，未完成时可用原删除操作重试。
- 引用移除没有 HTTP 入口，仅由内部 RPC 按业务类型/ID 处理；`keep_file_id` 省略时精确移除 `FileID`，传入时必须为 0，表示全部释放。App 自查头像固定 `public_only`，后台为 App 设置头像只接受管理员本人上传的公开文件。

## App 认证与管理

### App 认证与个人资料

- App 公开端点仅 register/login/options/email-code；其余请求校验 App 会话和用户当前状态。后台与 App 使用不同 JWT、签发者及 Redis 命名空间，不能交叉访问。
- `POST /v1/app/auth/register` 接收 account/password/nickname/email_code，注册后为 pending，审核 active 后才可登录。`login/refresh` 返回 `access_token/expires_at/refresh_token/refresh_expires_at/session_id/user`，刷新原子轮换；`logout` 接收 `all_devices`。
- `POST /auth/email-code` 接收 account，SMTP 验证码默认 600 秒，成功后原子消费，输错不删除；缺 SMTP 配置明确返回不可用，不伪造发送成功。账号规范化后最长 128 字节。
- `GET /v1/app/profile` 返回 user；`PUT` 接收可选 nickname，省略/null 保持、空串清空。`GET /v1/app/membership` 返回当前用户有效会员 list，不接受 user_id 或 access_token 字段。

### 后台 App 管理、会员与反馈

- 后台 App 用户支持列表、详情、审核、头像和会话管理。`POST /users/:id/review` 接收 status/reason 及 `expected_status/expected_reason`，不一致返回 409；`PUT /users/:id/avatar` 接收 file_id（0 解绑）。会话列表最多 20 条，只含安全设备字段，撤销后旧会话失效。
- `PUT /users/:id` 仅允许 nickname/remark，省略/null 保持、空串清空，备注最多 500 字符，内部备注不出现在 App 侧。
- `POST /v1/sys/app/memberships` 接收 user_id/plan_code/benefits/request_id/duration_days（1..3650），request_id 必填且幂等；`DELETE /memberships/:id` 撤销。有效期为 starts_at <= 当前时间 < expires_at 且未撤销。
- `GET /v1/sys/app/membership-plans` 只返回启用 `app_membership_plan` 字典项，不新增套餐销售系统。
- App `POST /v1/app/feedback` 接收非空纯文本 content（≤2000 字符），初始 pending；本人只能读取自己的反馈。后台列表和回复使用可信 Actor 与 Casbin，回复最多 2000 字符，状态仅 pending/resolved。
- App 导航包含 APP用户、会员管理和意见反馈。菜单可见性与接口授权独立，新增操作默认仅关联超级管理员。

## 租户

- 租户路由仅平台超级管理员：`POST /v1/sys/tenant/create`、列表、详情、start/stop/delete/reset-admin。创建返回 tenant/admin_password，重置返回 new_password，仅当次展示，列表和详情不返回密钥。
- 创建、列表与详情的租户信息含 `instance_id`（UUID）。启用、停用、重置管理员和删除必须在 JSON 体携带操作对象原有的 `instance_id`，删除还须提供 `confirm_slug`。缺少或格式错误返回 400，实例已更换按不存在处理。刷新列表后重新确认操作，禁止用新实例标识自动重试旧请求。
- 创建进入 creating，管理员与桶就绪后可标记 `admin_account_ready`，应用就绪并装载路由后为 active；删除先持久化 deleting，再清理路由、容器和对象存储，全部完成后软删除，失败可重试。
- `slug=platform` 为保留标识，`localhost/platform.localhost` 保留给平台；平台别名 `platform-api` 与租户别名 `<slug>-api` 分开。详情抽屉只读。

## AI HTTP 与执行约定

统一前缀 `/v1/sys/ai`，仅后台认证用户访问，Actor 由服务端生成。会话、工作流、任务和知识库仅本人可读写，越权或不存在均返回 404。列表默认 1/20、最大 100，query 去空白且最多 128 字符。

- AI 页面包含 `/ai/chat`、`/ai/knowledge`、`/ai/workflows`、`/ai/tasks`、`/ai/tools`。操作码按 conversation/workflow/task/kb/tool 独立配置，菜单可见性与 Casbin 路由权限分别校验，初始化仅授予超级管理员。
- `GET /tools` 返回工具 name/description/parameters_schema/capabilities。`capabilities={retrieval_configured,analysis_configured,ingestion_mode}`，只表示客户端配置，不代表供应商实时健康，不暴露地址或密钥。
- 对话支持创建、分页、重命名/置顶、详情游标、删除和反馈。`GET /conversations/:id` 接收 before_id/page_size（默认 20，最大 20），返回 conversation/messages/has_more/next_before_id。
- 发送统一使用 `POST /v1/sys/ai/messages/stream`：request_id 为规范 UUID，conversation_id=0 自动新建，content 非空且最多 16000 字节，可选 kb_id/grounded/doc_id；request_id 在用户内幂等，载荷变化返回 400。
- 消息持久化 user/assistant 状态，running/succeeded/failed；失败助手正文为空，终帧前的部分内容不落库。done 仅在消息对成功提交后返回，result 含 conversation_id/conversation/user_message/ai_message。断流或未知结果按原 request_id 重查，不自动重放模型。
- 指定知识库必须先校验归属；grounded=true 无片段时直接说明资料不足，不调用聊天模型。`doc_id>0` 必须配合 kb_id>0 和 grounded=true，未就绪返回 409。来源取实际送模片段，不允许模型伪造。
- 模型 Key 来自 `AI_<PROVIDER>_KEY`，空白即关闭；关闭时发送返回 503，不生成伪造回答，密钥不回显、不记录。历史只使用 succeeded 消息，token 未知不补造。

### SSE 协议

| event | data 字段 | 说明 |
|---|---|---|
| meta | conversation_id、user_message_id、ai_message_id | 首帧，消息对预留成功后下发 |
| delta | content | 助手正文增量 |
| tool | name、status(start/done) | 工具提示，不代表执行结果或费用 |
| done | tokens、usage_complete、result | 成功终帧，消息均为 succeeded |
| error | code、msg | 业务失败终帧，语义同统一信封 |

- 客户端必须携带 `Accept: text/event-stream`；只有发送路由启用 SSE。开流前错误走统一 JSON，开流后写入或 Flush 失败立即结束连接。心跳使用 `: ping`，中断后按原请求重查。
- 业务整体截止时间由 AI.TimeoutSeconds（1..90 秒）控制；done 后才允许前端精确回填缓存，断流或边界不确定时重新读取。

### 工作流执行定义与运行记录

`definition` 为 `{"steps":[{"name":"步骤名","tool":"text_stats","input":{"text":"示例"},"approval":true}]}`，1..32 步，步骤 input 为对象，name 最多 128 字符。仅手动执行，新增或更新 interval_seconds 非 0 返回 400。

- [工作流与任务](../go-zero-admin/application/admin/api/desc/sys/ai.api)均分页列出摘要。工作流列表含 `step_count`，`definition` 为空串，详情返回完整定义。任务列表和 `meta_only=true` 的任务详情不加载输入、结果、定义和步骤，完整详情才返回这些内容。
- 工作流更新和恢复都须携带 `expected_revision`，版本冲突返回 409。写入时在同一事务归档旧快照并递增版本。`/workflows/:id/revisions` 分页返回历史，按版本读取完整快照，恢复快照不执行任务。
- 已保存流程用 `POST /workflows/:id/run`，未保存草稿用 `POST /tasks/run`（`workflow_id=0`）。两者均按 `request_id` 提交，返回 `task_id/status`，按相同规则在后台执行。
- 任务保存 `created_by/workflow_snapshot/next_step`，审批在对应步骤执行前暂停（含最后一步），approve/reject 必须携带 expected_step 并原子比较，迟到或重放不得改变下一审批点。取消通过原子状态转换阻止后续步骤。
- steps 含 index/id/name/tool/input/output/status/error/started_at/completed_at，任务和步骤状态原子提交；累计记录≤128KiB。步骤可选 usage，缺字段或 complete=false 表示未知，零值不代表免费。
- `running` 任务超过 100 秒未更新时，后台轮询或详情查询会将其标记为失败，保留已有用量和结果。步骤记录接近上限时，错误与完成时间以任务级字段为准。外部执行结果可能未知，禁止自动重放。
- 运行记录支持两条本人终态任务只读对照，不触发模型，不将文字差异解释为质量提升。
- 工具仅使用服务端注册表；version:2 支持稳定步骤 ID 和受限 `$ref` 引用，禁止表达式、脚本和原型属性。审批使用本次任务快照，后续流程修改不影响。

## 知识库与向量检索

### 归属、降级与检索

- 🚧 知识库仅创建者可读写，越权与不存在均返回 404；操作码为 `sys:ai:kb:list/create/edit/delete`。页面为 `/ai/knowledge`。
- [知识库](../go-zero-admin/application/admin/api/desc/sys/ai.api)创建、普通列表和详情均返回 `capabilities`，详情含状态统计。普通列表读取 `list/total`，`choices_only=true` 时读取 `choices/total`，选项只含 ID 和名称，仅此模式可按 `id` 筛选。
- Qdrant.Address 非空即启用；Embedding 使用 AI.EmbeddingProvider 和 AI_QWEN_KEY。未配置时 CRUD 可用，摄取返回 503，`kb_search` 对模型不可见，禁止伪造检索内容。
- MySQL 是知识库、文档、chunk 和作业的事实源，Qdrant 仅保存可重建向量索引。写入顺序为 MySQL 提交 → embed → Qdrant upsert → chunk ready；召回后必须回 MySQL 复核归属、状态和软删。
- collection 名含模型与维度，更换模型或维度必须新建集合并全量重嵌入。检索内容为不可信文本，预算为本地估算，不等于供应商计费 token。
- 直接检索的 `query` 最多 2000 个 UTF-8 字节，不调用聊天模型，最多 20 候选、最多 5 片段，同分按 chunk_id 升序；返回 `list/elapsed_ms`，空结果为 `[]`，故障返回 503。分数是相似度，不是正确率。
- `kb_search` 参数 `{query,kb_id?}`，只检索本人 ready 文档的 ready chunk，返回 `chunk_id/kb_id/doc_id/doc_title/snippet/score`，并注明不代表完整原文。
- 向量恢复采用有界退避；自动对账只在完整 ID 快照下删除确认的孤儿，失败或超限不删除，不自动重放付费调用。

### 文档与后台摄取

- 文档 title≤128 字符，content 非空且≤64 KiB。创建、更新和重试均须携带规范 UUID `request_id`，`batch_id` 可选，省略时使用 `request_id`。响应返回文档、作业 ID 与批次 ID。复用相同文档不重复 Embedding。
- 更新必须携带 expected_version；仅改标题且正文和模型相同则保留 ready、分块和向量，正文变化按新版本重建。迟到结果不得覆盖新版本或恢复删除。
- 文档列表不读取正文，`total` 按筛选条件统计，ready/pending/failed 计数覆盖全库。列表传 `meta_only=true` 时只返回统计和 `page_signature`，不返回文档明细。详情默认含正文，按固定 ID 轮询时传 `meta_only=true` 只取元数据。
- 批量导入每批≤20 个 TXT/Markdown，单文件≤64KiB、最多 2 并发，逐项报告成功/失败/未知，未知结果禁止自动重发。
- 摄取批次由首个文档原子创建，每批最多 20 项。批次列表分页，详情和停止操作按本人知识库与 `batch_id` 返回批次及明细。停止只取消 queued 和后续入队，running 继续。worker 有界执行，未领取作业可跨重启继续，租约过期标失败，不自动重放付费调用。

### 分析反馈与回归

- 评价针对本人成功的 `kb_analyze` 步骤，类型为 helpful/incorrect_answer/missing_knowledge/irrelevant_source，note≤1000 字节。快照取服务端步骤记录，不接受客户端伪造原答案或来源。
- `AiKbFeedbackInfo` 含 id/kb_id/task_id/step_index/feedback/note/status/revision/question/answer/snapshot/review/created_at/updated_at/reviewed_at。修改评价清空旧复核并递增 revision，旧 revision 更新不同内容返回 409。
- review 含 answerable/expected_answer/required_facts/evidence/reason；accepted 必须有预期答案和说明，evidence 的 source_index 必须存在于历史快照，quote 必须逐字属于对应片段。冲突返回 409。
- 操作码 `sys:ai:task:feedback` 和 `sys:ai:kb:review` 初始化仅授予超级管理员；读取分别沿用任务和知识库权限，不新增跨用户审核授权。

### 知识库质量验收

- `GET /kbs/:id/evaluation-datasets` 返回 `key/name/sha256/dataset`，`meta_only=true` 时省略 dataset；`POST /kbs/:id/evaluations` 接收 request_id/dataset_key/dataset_sha256/group_key/case_ids；另支持列表、详情和停止。
- `evaluation` 含 id/kb_id/request_id/dataset_key/dataset_sha256/group_key/status/case_count/completed_count/failed_count/stop_requested/corpus_verified/error/snapshot/bindings/context/observations 及执行时间。status 为 pending/running/succeeded/failed/cancelled/unknown，只表示执行状态，不代表答案质量。
- request_id 为规范 UUID，每批 1..30 个同 group 题目；同 UUID 同内容返回原批次。题集 SHA 或语料不匹配返回 409，配置缺失或执行槽占满返回 503。
- `progress_only=true` 只返回进度和 observations_sha256，大字段为空；known_observations_sha256 一致时 observations 为空，否则返回最新观测。
- 支持自定义 `dataset_snapshot`（≤256KiB），仅用于 `dataset_key=custom-<SHA256前32位>`。自定义资料必须携带 source_doc_id/source_doc_version/source/content 及匹配 SHA，服务端按当前本人库核对，不能扩大读取范围。
- 停止只阻止未领取项，未知结果保留原 UUID/task_id；进程中断或租约过期标 unknown，迟到结果不得恢复终态。词法检查不能证明完整问项、引用正确或生产准确率。

## 用量与额度

- `/ai/usage` 展示新账本起算后的安全计量，不从历史消息或任务数补造用量。`sys:ai:usage:read` 读取本人，`sys:ai:usage:admin` 读取全栈，`sys:ai:usage:manage` 修改额度，初始化仅授予超级管理员。
- 本人接口为 `/summary`、`/calls`、`/policy`；管理员为 `/admin/summary`、`/admin/calls`、`/admin/policies`，PUT `/admin/policies/:user_id` 修改策略。日期按 Asia/Shanghai 的 YYYY-MM-DD，默认最近 7 日、最多 31 日。
- 每次真实 provider HTTP 尝试独立 attempt_id，账本不存 prompt、正文、Key 或 headers。source 为 chat/analysis/kb_search/kb_ingest/evaluation，operation 为 chat/embedding；未知 tokens 省略，零不代表免费。
- status 为 reserved/running/succeeded/failed/cancelled/unknown/not_sent，usage_state 为 unknown/partial/complete/invalid。失败或取消不推定免费，Embedding 不伪造输出 token。
- 策略 PUT 必填 expected_version（0 仅新建），含 daily_request_limit/daily_token_warning/inherit_default/global_concurrent_limit。版本冲突 409，准入拒绝 429，账本或 Redis 不可用 503 且不发起新调用。
- 额度按已知值提醒，不宣称金额或未知消耗硬封顶；并发只覆盖共享同一 MySQL/Redis 的实例，不声称跨独立租户栈。

## 链路限制

- Nginx 最大 14 MiB JSON 请求体，原文件仍限 10 MiB。代理读取超时 125 秒，AI RPC 上限 120 秒，业务模型调用上限 90 秒；App 邮件 HTTP/RPC/服务端为 20/15/12 秒，SMTP 内部 10 秒。
- 对象存储、file-rpc、API FileRpc、上传 HTTP 和前端上传预算分别为 30/35/40/45/50 秒。取消或超时不保证存储操作回滚，由引用和补偿机制核对。
- `TrustedProxies` 为显式 IP/CIDR 列表，默认空。仅 TCP 对端命中时解析 X-Forwarded-For，自右向左取首个不可信地址；无该头时可使用合法单 IP 的 X-Real-IP，坏链回退 TCP 对端。

维护入口见[根规范](../AGENTS.md)、[后端规范](../go-zero-admin/AGENTS.md)和[前端规范](../go-zero-admin-react/AGENTS.md)。
