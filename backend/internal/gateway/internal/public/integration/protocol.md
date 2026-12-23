# OpenAuth 业务应用接入协议 v2 / v3

会话与准入位于 `/v2/application`，主体、目录与资料流位于 `/v3/application`，公开文档位于 `/v2/public/integration`。OIDC 端点通过部署的 issuer 发现。旧应用 API、旧公开文档及使用路径参数的续期请求返回 404。

## 客户端和身份

首期面向有服务端的内部 Web 应用。每个有效登记绑定一个 OIDC 客户端和一个访问受众。业务后端应分别保管 OIDC 客户端秘密和平台应用凭证。客户端秘密用于 OAuth token 端点的 client_secret_basic。应用凭证仅代表本登记，通过 HTTPS Authorization Bearer 请求平台业务接口。

浏览器使用授权码流程和 PKCE S256。登记的回调地址精确匹配，业务后端生成并校验 state、nonce 和 PKCE。ID token 结合客户端受众用来验证登录，访问令牌用于目标应用 API 和首次 Admit。应用不能仅凭应用凭证或 ID token 建立用户业务会话。

## 可选快速登录

启用快登的应用在自身启动入口接收 `open_auth_launch`，在 `/oidc/authorize` 同时提交 `prompt=none` 和与引用绑定的 nonce。回调查码后，业务后端调用 v2 `Admit`。 [接入指南](/v2/public/integration/guide.md#从我的应用快速登录)

## 准入与会话

登记创建时保存 `session_policy`。未指定和既有登记使用 `managed`（平台管控会话）。`autonomous`（应用自主会话）须显式登记，只允许 `mapping_mode=partial`、目录权限 `none` 的组合。人员映射和目录授权本身不会启用自主会话。

| 路径 | 业务后端提交 | 结果 |
| --- | --- | --- |
| POST /v2/application/heartbeat | 当前应用凭证，JSON `instance_name` | 本登记与代次、凭证版本和截止、服务端时间和心跳间隔 |
| POST /v2/application/admissions | 当前应用凭证，必填 `Idempotency-Key`，JSON `access_token`、可选 `session_policy`（默认 `managed`）和 `ttl_seconds` | issuer、sub、account_kind、registration_id、session_policy、stream_epoch、admitted_seq、admission_ref、confirmed_at、expires_at |
| POST /v2/application/admissions/renew | 当前应用凭证，JSON `admission_ref` 传未过期原引用 | 当前资格允许时的新判定、引用及截止 |
| GET /v2/application/status | 当前应用凭证 | 登记状态、`session_policy` 和凭证期限。平台管控登记同时报告连接、实例与交付进度 |
| GET /v3/application/subjects/{sub} | 当前应用凭证与已准入主体 | 当前资格、即时撤销界限、符合条件时的账号类型及获准的显示名、头像缩略图和账户时区 |
| GET /v2/application/branding | 当前应用凭证 | 本登记展示名称、是否有 Logo 及 branding_version |
| PUT /v2/application/branding/logo | 当前应用凭证、If-Match、Idempotency-Key、图片 | 替换本登记的 Logo，返回新版本 |
| DELETE /v2/application/branding/logo | 当前应用凭证、If-Match、Idempotency-Key | 清除本登记的 Logo |

业务用户通过 issuer 与 sub 的组合建立稳定映射。平台管控会话需保留原准入水位和绝对期限，并处理连续撤销事件与对账。即时撤销作用于早于撤销水位的会话。断开平台时暂停新登录和续期，既有会话使用原截止且继续执行已知撤销。明确拒绝应用凭证时拒绝该凭证下受平台管控的访问。

首次准入要求一个 `Idempotency-Key`，由 8 至 128 个 ASCII 字母、数字、点、下划线或短横线组成。缺少或无效时返回 `400 INVALID_REQUEST`。平台管控登记重试仍验证凭证、用户证明和当前资格，同登记同键同输入复用原准入引用及截止。当前资格允许时，同键更改输入返回 `409 IDEMPOTENCY_CONFLICT`。显示名按当前字段授权返回。

### 应用自主会话

业务后端对每次绑定确认、普通登录和快登调用在线 Admit，提交本次授权码直接签发的访问令牌。自治登记尝试 OIDC 刷新会收到 `invalid_grant`。新登录需发起新的授权码事务。

```json
{"access_token":"<本次授权的访问令牌>","session_policy":"autonomous"}
```

显式传入策略后，服务端仍按凭证对应的登记核验。策略不匹配（包括旧客户端漏传自治策略）返回 `403 SESSION_POLICY_MISMATCH`。自治准入固定 120 秒，`ttl_seconds` 可填 `120`，省略或填 `0` 均使用此默认值。每枚访问令牌只用于一次自治准入，更换幂等键返回 `409 IDEMPOTENCY_CONFLICT`。同一事务重试须使用原键、原令牌和有效应用凭证，并处于同一登记及恢复代次。平台返回原判定及截止。收到成功结果后，核对返回的 `session_policy`、`registration_id`、`issuer`、`sub` 和 `expires_at`，在期限内由应用一次性消费。

平台按本次在线判定时的主体状态和资格决定是否准入。判定之后发生的平台撤权不追溯已获准且仍有效的本次事务。过期、取消或消费后的准入须重新认证。

**未绑定主体。** 普通登录和平台快登均适用。在线 Admit 成功只表示平台允许本次访问尝试。平台不要求主体事先绑定本地账号，不规定应用的本地准入、注册、审核、激活或绑定流程，也无需应用登记所选方式或回传处理结果。应用可自行选择自动注册并绑定激活、仅提交注册申请、直接拒绝登录或其他本地处理。平台拒绝或无法核验时，不得据此建立统一登录会话。

应用在提交操作前复查本地权限和事务上下文。关联主体使用 `iss + sub`，不得凭同名或同邮箱自动认领存量账号。提交申请本身不授予访问权，后续新登录须重新认证并准入。采用显式一对一绑定的应用可以拒绝未绑定的普通统一登录和快登，不创建账号或申请。

自治策略由应用管理业务会话期限、续期、停用和退出。平台暂停、撤权、断连或凭证拒绝都会阻断受影响的新统一登录，应用已建立的会话按本地规则处理。自治登记调用续期、心跳、安全事件拉取与确认或对账返回 `403 SESSION_POLICY_UNSUPPORTED`。平台跳过该登记的会话撤销交付。应用凭证从签发或重发计时，上限 30 天，由系统管理员重发。

收紧策略时先暂停原登记并关闭应用入口，排空在途事务，由应用处置自治会话及本地入口。重新建立采用平台管控策略的登记后，使用新凭证和新授权重新认证。旧登记准入、授权来源和会话不能转为受管会话。

Logo 是可选展示资源。PUT 上传 JPEG 或 PNG 二进制，限制 256 KiB、宽高各 1024 像素，平台验证并重编码。GET 返回与 branding_version 对应的强 ETag。更新和删除使用该值作为 If-Match。并发版本冲突返回 412，缺少前置条件返回 428。平台按当前应用凭证解析目标登记，应用无需提交登记标识或图片 URL。

## 主体类型

两种策略下成功 Admit（普通登录、快登或绑定）均含 `account_kind`，有效幂等重试保持原类型。平台管控续期成功也返回该字段，应用自主仍禁止续期。单人查询限本登记曾准入的主体，未准入返回 404；仅当登记、客户端启用且主体仍有资格时返回类型，不需要目录权限或展示授权。类型取自不可变的账号类型，取值为 `standard` 或 `cross_base`，不代表来源基地、职责或应用角色。平台管理员是一项独立权限。沿用 `iss + sub` 识别主体。旧客户端可忽略新增字段，依赖类型的客户端遇到未知或缺省值须拒绝或转人工核验。目录无记录不能用来推断类型。令牌、UserInfo、目录、事件及对账不增加该字段。

## 可选业务展示数据

平台资料按需用于应用中的用户信息展示。业务后端使用当前登记的应用凭证查询 `GET /v3/application/subjects/{sub}`。本登记从未准入过该主体时返回 404。已准入主体的成功响应包含 `sub`、`eligibility` 和十进制字符串 `instant_cutoff`。登记处于启用状态、OIDC 客户端启用且主体当前仍有资格时，才按下表逐项返回可选字段。两种会话策略均可使用这三项独立授权，默认关闭，均无需申请组织目录权限。

| 响应字段 | 登记授权 | 取值与缺省处理 |
| --- | --- | --- |
| `display_name` | `sync_display_name` | 当前显示名，最多 160 个字符，可变且允许重名。缺省时使用应用内名称。 |
| `avatar_thumbnail` | `sync_avatar` | JPEG 缩略图的标准 Base64 字符串，无 data URL 前缀。最长边 56 像素，最多 4096 个编码字符，解码后不超过 3 KiB。未上传、已清除、缺少缩略图或图片存储不可用时省略，应用可使用默认头像。 |
| `time_zone` | `sync_time_zone` | 账户保存的 IANA 时区，初始值为 `Etc/GMT-8`。缺省时使用应用默认时区。时间点仍以 UTC 的 RFC 3339 格式交换。 |

未获授权或不再满足返回条件时省略对应键。以最新成功响应替换本次展示数据，缺省时清除旧值。只用 `iss + sub` 关联登录主体，展示字段不能作为身份、资格或权限依据。主体查询不能代替准入和续期。

显示名沿用准入、续期与对账的字段授权。平台资料流支持按读取字段的子集订阅，收到失效事件后重读。流中的字段授权键分别为 `display_name`、`avatar`、`time_zone`，其中 `avatar` 读取结果为 `avatar_thumbnail`。主体查询和平台资料流负责提供图片与时区，目录镜像的可选显示名授权见[应用组织目录](#应用组织目录)。

## 事件与对账

本节事件适用于平台管控登记。全部请求使用当前登记凭证。所有水位、版本和序号用十进制字符串。安全事件载荷版本为 1，独立于 HTTP 接入版本。事件包含 `event_id`、`registration_id`、`stream_epoch`、`seq`、`type`、`committed_at` 和 `scope`。作用范围为 `subject` 或 `registration`。即时撤销携带 `instant_cutoff`，业务入口拒绝使用早于相应界限的准入。普通资格变化由平台在新准入和续期时判定。消费者遇到未知事件类型或安全版本时停止确认。

| 路径 | JSON 输入 | 结果 |
| --- | --- | --- |
| POST /v2/application/events/pull | `stream_epoch`、`acked_seq`，可选 `limit`（最多 100） | 普通交付与对账水位、已物化的连续事件 |
| POST /v2/application/events/ack | `stream_epoch`、`seq` | 确认已持久处理的连续末序号 |
| POST /v2/application/events/reconcile | 首次传 `reason`（initialize、reconnect、scheduled 或 gap），续页传 `snapshot_ref`、`offset` | 15 分钟同水位快照，含登记和主体级界限及当前资格；`next_offset` 缺省表示末页 |
| POST /v2/application/events/reconcile/ack | `snapshot_ref` | 确认完整持久应用的快照，从 `watermark+1` 继续领取 |

普通事件重放窗口为 7 天。收到 `409 RECONCILE_REQUIRED` 重新同步基线。超窗后，完整快照的确认可越过仍失败的物化任务，平台保留原任务及失败记录。`reconciled_seq` 表示确认的快照水位，`event_acked_seq` 表示普通确认水位。以 `acked_seq` 读取有效续传位置，升级前已记录的位置也计入该值。收到 `409 STALE_EPOCH` 时先重新认证心跳，再按新代次取得基线。重复拉取或确认可以安全重试。

HTTP 401 中只有 `APP_CREDENTIAL_INVALID` 要求对应凭证的实例立即停止受平台管控的访问，自治实例也须停止使用该凭证获取新准入。首次准入的用户证明无效返回 `401 USER_PROOF_INVALID`。当前资格不允许、跨登记或准入引用失效返回 `403 ACCESS_DENIED`。依赖故障返回 `503 DEPENDENCY_UNAVAILABLE`，服务端请求超时返回 `504 DEADLINE_EXCEEDED`。

## 应用组织目录

登记显式配置 `mapping_mode` 为 `complete` 或 `partial`。平台管控登记的目录读取按登记单独授权，默认 `none`。自治登记的目录权限始终为 `none`。使用当前应用凭证读取 `GET /v3/application/directory/status`，核对 `mapping_mode`、`permission`、`local_accounts`、`scope_version` 和目录代次。配置发生变化时，使用新版本判断写入和重建。

| 能力 | 请求与结果 |
| --- | --- |
| 精确核验 | 获 `lookup` 权限后，`POST /v3/application/directory/lookup` 提交已知 `iss` 与 `sub`。返回稳定 `person_id`、主体、状态与冻结标记。范围外或无记录返回 404。 |
| 镜像快照 | 获 `mirror` 权限后，`POST /v3/application/directory/snapshots` 提交当前 `epoch`。使用返回的代次及零基页号调用 `/snapshots/page`。全部页通过校验并持久安装后调用 `/snapshots/ack`。 |
| 镜像增量 | `POST /v3/application/directory/events/pull` 提交已确认快照的 `epoch`，返回可见的连续变更组。持久应用后把批次 `receipt` 和 `epoch` 提交给 `/events/ack`。 |
| 映射清点确认 | `POST /v3/application/directory/mapping-review` 提交当前 `scope_version` 和 `prepared: true`，表示受影响的写入已暂停、在途事务已完成、所有在用业务人员的映射已复核并持久化结果。取消切换时须提交 `prepared: false` 后才能恢复部分模式写入。 |

快照中组织包含可见父节点，授权边界的父 ID 为 null。人员使用稳定 `person_id` 关联业务人员，使用 `iss + sub` 关联登录。镜像包含有效直属关系和获准的职责，关系附业务生效时刻 `valid_from`。变更组按组织 ID 更新，人员及其获准关系整组替换。`person: null` 清除该身份的活动镜像。历史业务记录保留所用人员键、关系和版本。快照有效期 30 分钟，每页最多 100 条。来源日志保留 7 天，增量每次最多 25 组，非空批次回执有效期 15 分钟。

镜像显示名须获 `include_display_name` 授权。字段省略时以人员键预配并清理旧展示值。目录不承载工号、入职日期和任职，应用按独立档案授权查询。

有效凭证可读取暂停状态。暂停期间数据读取及确认返回 `403 ACCESS_DENIED`。收到 `401 APP_CREDENTIAL_INVALID` 的实例停止凭该值访问，持当前凭证的实例可继续使用共享进度。以有效凭证确认授权已撤销后清理活动投影和快照暂存页。

快照页逐页暂存，收到 `429 RATE_LIMITED` 或断线、重启时，从同一有效代次的首个未持久化页恢复。遇到 `STALE_EPOCH` 或 `RECONCILE_REQUIRED` 时停用旧投影并核对当前权限，取得新的完整快照。目录和安全事件各自确认，映射人员的 OIDC、Admit、续期和即时撤销按上文执行。

## 公开文档

- [公开接入文档目录](/v2/public/integration)
- [v2 / v3 接入指南原文](/v2/public/integration/guide.md)

## 成员共享与订阅

先用 `GET /v2/application/status` 核对能力版本。使用登记 Bearer 凭证访问 `/v3/application/streams/{stream}`。目录、主体读取也使用 v3。旧 v2 目录、主体和 members 路由退役。登录、准入、安全事件和对账保持各自版本。下面每个流的授权、代次和确认进度均独立。

| stream | 授权与对象 | 分页与重读 |
| --- | --- | --- |
| `platform_profile` | 曾准入且仍有资格的主体，允许 `display_name`、`avatar`、`time_zone`。应用自主登记也可申请 | `subjects`，传 `sub` 读 `profile` |
| `membership_history` | 平台管控登记的 `membership`，按 `history_org_ids` 精确组织或 `history_org_root_ids` 动态分支与历史窗口求交 | `memberships`，传 `membership_id` 重读，空列表清除 |
| `personnel` | 平台管控、完整映射、就绪镜像，指定用途、有效期及档案确认。按同一直属关系求交目录根与已授权的当前组织或历史组织，允许精确列表或动态分支 | `people`，传 `person_id` 读 `personnel`，可限定 `membership_id`、过去的 `as_of` 或已结束的 `window`，时点与窗口互斥 |

档案当前范围使用 `org_ids` 或 `org_root_ids`，历史范围使用 `history_org_ids` 或 `history_org_root_ids`。动态分支覆盖今后新增下级，范围变化可更新流授权版本并作废旧代次。消费端以状态和投影为准，按新的授权版本重建。

1. `GET /status` 核对 `protocol=v3`、`registration_id`、`stream`、`ready`、`policy`、`authorization_version`、`epoch` 和 `recovery_generation`。档案还要核对 `directory_version`、`time_zone` 和 `gap`。按次 `POST /read` 只给对象键及可选范围，使用 `read` 字段集，不能用它填充订阅副本。
2. 启用 `subscribe` 后才可同步，订阅字段须为读取字段的子集。首次或重建时 `POST /start` 传状态中的授权版本和原代次，附 `Idempotency-Key`。丢失响应重试同键同参数。返回新代次。后续 POST 均带 `epoch` 和 `authorization_version`，同步 `read` 仅返回订阅字段。
3. `/page` 返回上表所列数据，用 `next` 作为下页 `after`，缺省时结束。`limit` 默认 50，最大 100。档案页 `coverage` 按人员键列出获准历史区间。档案 `/read` 的 `history` 同样用 `limit` 与 `after` 分页，按时点查询不分页。续页要保持原参数，15 分钟内读完。投影变更返回 409，丢弃旧页重新读。逐键重读，确认各页 `version` 相同后整体替换。仅指定部分范围时只替换所查范围。历史按带偏移的 RFC 3339 时间 `from`（含）和 `until`（不含）裁剪，按上海业务日处理档案纯日期。
4. `/pull` 从 `acked_seq` 后连续交付 `events`。按 `seq` 去重并检查连续性，凭对象键重读或执行移除。`ranges` 提示需复核的历史区间，包含更正前后各自可见部分并保留空档。读齐人员键、投影版本、授权字段及完整分页后，先事务提交副本和本地水位，再 `/ack` 提交十进制字符串 `ack_seq`，不得超过 `delivered_seq`。残缺响应保留待处理状态。空批次也核对 `committed_seq`。基线追平且授权仍有效时才开放读取。
5. 401 停用该凭证。按次读或同步时确认流已失权，均应清除副本及暂存。代次、授权或恢复代数变化、断号、达到一万条积压、超过七天窗口、`RECONCILE_REQUIRED` 均停用并重建。到期任务未追平时 `gap=true`，等待后重试。429、503 或断线退避重试，保留已有头像和失败批次的原确认水位。独立处理其他流和安全撤销。

所有流的成功同步响应均须显式提供已确认、已投递和已提交三个水位及 `ready`、`gap`、代次与版本。缺项或 null 时停止读取、确认及刷新。登记关闭后，运维使用独立管理会话核对登记 ID 与终态 `closed`，按登记和流清理副本并记录结果。应用凭证轮换或网络中断期间停止使用副本，等待核对。

档案可授权 `staff_number`、`personnel_type`、`employment_start`、`employment_until`、`employment_status`、`position`、`contract_period`、`probation_period`。工号按字符串保存。历史状态同时要求阶段起止权限。`fields` 和 `history[].fields` 只出现已授权字段。`state=verified` 时取 `value`，`unknown` 为未知，`unverified` 为待核验，`open` 为开放阶段。`none` 依字段表示已核验无职位或明确无试用期，无固定期限用 `kind=indefinite`。`version` 仅用于比较可见投影。登录和业务资格各按独立规则判断。应用只获准读取投影字段。
