# OpenAuth 数据库基线

MySQL 基线版本 18。使用 MySQL 8.4 / InnoDB，空库按清单运行，最后一步写入基线标记。已有数据库执行对应的追加迁移。MySQL DDL 可隐式提交，中断后先核对已应用结构。 [基线清单](mysql/baseline.txt) · [归档约定](archive/README.md)

| 文件 | 设计归属 | 表 |
| --- | --- | --- |
| [001](mysql/001_organization.sql) | A 组织 | `organization` |
| [002](mysql/002_account.sql) | A 账号及唯一管理员，E 认证主体 | `account`, `system_admin`, `engine_subject` |
| [003](mysql/003_relationship.sql) | A 成员、职责及代管 | `membership`, `admin_duty`, `organization_custody` |
| [004](mysql/004_approval.sql) | A 审批 | `approval_request`, `approval_step` |
| [005](mysql/005_email.sql) | A 共享地址占用、验证及匿名注册 | `email_claim`, `email_challenge`, `registration_verification_session` |
| [006](mysql/006_registration.sql) | A 应用登记、连接凭证、Logo 及实例 | `app_registration`, `app_logo`, `app_instance` |
| [007](mysql/007_grant.sql) | A 授权来源链 | `grant_source`, `grant_edge` |
| [008](mysql/008_authentication.sql) | E 密码、协议与签发 | `password_credential`, `oidc_client`, `signing_key`, `sso_session`, `oidc_authorization_request`, `authorization_code`, `refresh_family`, `refresh_token`, `token_issuance` |
| [009](mysql/009_credentials.sql) | E 凭据行动、再认证及限流 | `credential_action`, `reauth_proof`, `rate_limit_bucket` |
| [010](mysql/010_platform_access.sql) | A 应用主体、绑定、准入及平台会话 | `app_subject`, `issued_binding`, `admission`, `platform_login_transaction`, `management_session` |
| [011](mysql/011_delivery.sql) | A 流、水位、事件及对账 | `delivery_progress`, `outbox_event`, `app_event`, `reconcile_batch` |
| [012](mysql/012_mail_profile_audit.sql) | A 邮件、头像引用及审计 | `mail_delivery`, `avatar`, `audit_entry` |
| [013](mysql/013_receipts_recovery.sql) | A/E 操作回执、恢复及部署版本 | `operation_receipt`, `recovery_state`, `schema_baseline` |
| [014](mysql/014_application_delivery.sql) | A M3 登记版本、准入幂等、对账状态和审计检索 | 扩展 `app_registration`、`reconcile_batch`、`admission`，增加索引 |
| [015](mysql/015_acceptance_recovery.sql) | A 头像归属、事件恢复和计划注销回执 | `avatar_storage_owner`、`outbox_event`、`delivery_progress`、`operation_receipt`、`admission` |
| [016](mysql/016_cross_base_accounts.sql) | A 账号类型与归属约束 | `account.kind`，跨基地账号的 `home_base_id` 为空 |
| [017](mysql/017_platform_messages.sql) | A 站内审批通知 | `platform_notification_event`、`platform_message` |
| [018](mysql/018_application_launch.sql) | A 启动地址、E 快登绑定与核销 | `app_registration.launch_uri`、`oidc_launch_context` |
| [019](mysql/019_login_identifiers.sql) | A 登录名和别名共享命名空间 | `login_identifier`、登录名维护触发器 |
| [020](mysql/020_application_directory.sql) | A 登记目录授权、事务日志与进度 | `app_directory`、`directory_clock`、`directory_outbox`、`app_directory_snapshot`、`app_directory_page` |
| [021](mysql/021_organization_source.sql) | A 名册、职能、可见性、映射模式和时区 | `membership_revision`、`position_entry`、`position_assignment` 及账号、组织、登记、快登和目录扩展 |
| [022](mysql/022_member_information.sql) | A 入职日期与成员知情 | `member_activity`，以及 `account`、`app_directory`、`platform_message`、`platform_notification_event`、`credential_action` 扩展 |
| [023](mysql/023_subject_avatar.sql) | A 主体头像授权 | `app_registration.sync_avatar`，默认关闭 |
| [024](mysql/024_autonomous_sessions.sql) | A 登记会话策略 | `app_registration.session_policy` 和 `app_directory.local_accounts` |
| [025](mysql/025_employee_and_login.sql) | A 员工编号和 SSO 登录时间 | 全局可空唯一编号、登记授权、账号最近登录与会话上次登录快照 |
| [026](mysql/026_member_sharing.sql) | A 成员订阅 | member_feed、member_feed_event、member_feed_barrier，合并显示名变更 |
| [027](mysql/027_personnel.sql) | P-11 档案、审批、文件引用和三流 | personnel_*、stream_*，退役旧账号人事列、职位赋值和共享进度 |
| [028](mysql/028_personnel_review.sql) | P-11 G1 修复 | 新增授权版本变更记录与共享核对稿。旧精确组织策略继续按原 ID 匹配 |
| [MongoDB 004](mongo/004_personnel.js) | P-11 不可变原件 | `personnel_blob` |
| [MongoDB 001](mongo/001_avatar.js) | A 头像对象 | `avatar_blob` |
| [MongoDB 002](mongo/002_avatar_storage_owner.js) | A 双库配对与清理范围 | `avatar_storage_owner`、`avatar_blob.dataset_id` |
| [MongoDB 003](mongo/003_avatar_thumbnail.js) | P-09 授权名单头像 | `avatar_blob.thumbnail_jpeg`，可选 |

领域含义与表内版本见 [S-11](../.docs/S-11-领域数据与一致性设计.md)、[A-02](../backend/internal/authenticator/.docs/A-02-存储与事务设计.md)和 [E-01](../backend/internal/engine/.docs/E-01-认证引擎接入设计.md)。

登录名由平台分配，规范值采用 1–64 个 ASCII 小写字母、数字、点、下划线和连字符，以字母或数字开头。账号可没有邮箱占用行。已绑定地址和待切换地址可同时占用，地址本身全局唯一。事务持账号和地址锁后先释放旧绑定，再提升预留并更新绑定代次。邮箱验证会话可限定在有效期内提交一次申请并查询对应申请，重新验证时由用例重新授权查询已有申请。

指纹使用版本和摘要查找，按用途独立派生。密钥通过部署引用注入，签名表只存公钥。邮件行动使用限期加密信封，当面交付只持久化指纹。临时 SMTP 故障保留 pending 并重试。行动失效时销毁信封，需重新发送时由有权操作者发起新行动。普通回执、待发事件和审计 JSON 使用明确定义的脱敏字段。

服务端在共享事务中实现 [S-11](../.docs/S-11-领域数据与一致性设计.md) 的锁顺序、账号与会话代次核验、当前履职范围、授权来源树、条件核销及按序推进。活跃槽由核销或显式取消释放，回收过期槽时也按目标锁更新。续期时对原引用做当前范围和版本校验，唯一 previous_id 防止分叉。旧引用按幂等窗口及应用会话期限清理。认证链和发行记录按外键依赖及会话期限清理。恢复对照外部台账废弃旧凭据并切换流代次。

MongoDB 保存头像二进制。MySQL 的 avatar 表记录当前 blob_id 和版本，清除时保留空引用及版本。应用 Logo 受独立的 branding_version 和登记约束，归 MySQL。头像集合结构和提交顺序见 [MongoDB 头像存储](mongo/README.md)。

## 从已有基线升级

1. 备份并停止后端。检查 `schema_baseline.baseline_version` 及目标库身份。版本 2 先执行 [003 候选人确认迁移](mysql/migrations/003_candidate_confirmation.sql)，核对版本变为 3。
2. 对版本 3 执行 [014 应用交付迁移](mysql/014_application_delivery.sql)。旧登记的管理版本从 `1` 开始，既有凭证、头像引用、审计、待发事件、准入引用及水位保留。
3. 对版本 4 执行 [015 验收恢复迁移](mysql/015_acceptance_recovery.sql)，核对版本为 5。旧确认水位作为续传依据保留，仍可证明的快照确认和普通交付各自迁入，普通确认从升级后开始单独记录。迁移为已注销登记补齐有成功终态审计的计划注销回执。旧待发事件的主体可见性由同登记同代次、早于事件序号的准入证明判定。若已发现升级前物化的错误空水位，用受影响登记的对账结果同步权威撤销界限。
4. 对版本 5 执行 [016 跨基地账号迁移](mysql/016_cross_base_accounts.sql)，核对版本为 6。既有账号通过数据库默认值标记为 `standard`，包括唯一系统管理员。登录名、主体、密码和组织关系沿用既有记录。
5. 对版本 6 执行 [017 站内消息迁移](mysql/017_platform_messages.sql)，核对版本为 7。现有申请仍可查询待办。通知从升级后的业务变化开始生成。
6. 对版本 7 执行 [018 应用启动迁移](mysql/018_application_launch.sql)，核对版本为 8。既有登记的启动地址初始为空，原回调地址及登记版本保留。
7. 版本 8 执行 [019](mysql/019_login_identifiers.sql)，核对版本 9 及稳定登录名全部登记，初始别名为空。迁移身份需要创建触发器权限。
8. 版本 9 执行 [020](mysql/020_application_directory.sql)，核对版本 10 及既有登记默认预设 `legacy`。逐项核对原主体、应用绑定和 v1 交付水位。
9. 对版本 10 完成登记预检，执行 [021](mysql/021_organization_source.sql)，核对版本 11 和原配对数据。空库及已有账户的时区默认为 `Etc/GMT-8`，原直属关系以迁移录入时刻和原业务有效期登记首版。首次开放名单和职位字段须显式授权。
10. 对版本 11 执行 [022](mysql/022_member_information.sql)，核对版本 12、入职日期和历史本人审计。新字段授权默认关闭。
11. 对版本 12 执行 [023](mysql/023_subject_avatar.sql)，核对版本 13 和各登记的展示字段授权。
12. 对版本 13 执行 [024](mysql/024_autonomous_sessions.sql)，核对版本 14。旧登记的策略为 `managed`，其目录策略和交付水位沿用原值。
13. 对版本 14 执行 [025](mysql/025_employee_and_login.sql)，检查版本 15、唯一索引及默认关闭的字段授权。升级前的登录时间不回填。回退须停写，保留新数据副本后恢复升级前备份及对应构建，核对配对标识。只修改版本号无法回退。
14. 对版本 15 停网关及工作器并备份，执行 [026](mysql/026_member_sharing.sql)，核对版本 16。无默认订阅，原显示名变更在发件箱和收件箱中原序号转换为无值水位。依赖该通知的应用开启资料订阅并重建。回退需停写恢复升级前备份与旧构建，保留升级后数据副本。
15. 版本 16 先执行下面的配套切换。已运行 027 后不得用旧网关连接。

## P-11 配套切换与恢复

1. 停止网关、工作器与业务消费者写入，按同一停写窗口备份 MySQL、MongoDB、业务库、配置与密钥版本。记录登记、授权版本、冻结及撤销水位。确认可恢复后，在副本运行 [预检](mysql/migrations/p11_preflight.sql)，核对账号、职位、字典、历史载荷及快照数量。
2. 对基线 16 执行 [027](mysql/027_personnel.sql)，核对 `schema_baseline=17` 与 `personnel_candidate` 按来源、状态的数量。旧编号和开户日期只作线索。原任职保留赋值名称，缺少字典版本时标记冲突。重跑不覆盖核验结果。旧展示读取保留显示名、头像和时区，订阅全部重建，镜像显示名须重新授权。
3. 对基线 17 执行 [028](mysql/028_personnel_review.sql)，核对 `schema_baseline=18`。在配对 MongoDB 按 001–004 检查集合与所有者。已有 003 时执行 [004](mongo/004_personnel.js)，按 [MongoDB 说明](mongo/README.md)核对权限。若有缺少绑定快照的旧申请，先按[档案材料说明](mongo/README.md#p-11-人事文件)停写执行 `open-auth backfill-personnel-file-bindings -config <配置>` 并核实待查项。停写执行 `open-auth verify-personnel-files -config <配置>`，核对配对、申请与决定及修订的材料引用、文件元数据和正文完整性。无文件也检查配对，确认结果为零错误后再开放。
4. 备份旧业务目录库后执行 [目录升级](../backend/appdirectory/upgrade-p11.sql)，新库用 schema.sql。新流安装 [独立 DDL](../backend/appstreams/schema.sql)。停用旧 SDK 和旧前端。先启用同版网关与终端，确认匿名手册、版本、探针和登记。目录重新安装后再按新授权启动流，核对读权、订阅子集和 ACK。恢复时按现有恢复流程提升恢复代数并重做资格对账。
5. 回退时先停写，另存切换后变更和已撤权清单。恢复同一窗口的旧双库、业务库、密钥和旧构建到隔离环境。补录切换后冻结、凭据撤销、授权收窄和业务变更，清除可能残留的旧副本，重建并复核。无法保留撤销界限时保持停用。不可只回退可执行文件。

DDL 中断时按已落地的表、索引和版本前向补齐。 [MongoDB 初始化](mongo/README.md)

### 应用会话策略升级与回退

停止网关与写入任务，保留基线 13 的配套网关、前端、配置与数据库备份。在单个 MySQL 会话运行 [024](mysql/024_autonomous_sessions.sql)，首次错误即停止。脚本可重跑。基线 14 启动后先核对旧登记的准入、续期和交付，再创建自治试点登记。头像库、组织目录投影及严格模式的消费者沿用其配对配置。

回退前先暂停自治登记并关闭业务应用的统一登录入口，待在途事务完成或过期。按应用策略处置已建立的业务会话。隔离写入后，在独立库恢复基线 13 配对备份与原成套构建。核对恢复点后的冻结、授权撤销、凭证变化和原消费者水位，再恢复入口。自治登记和凭据须在重新启用试点时重新发放。

### 业务展示字段升级

停止网关及写入任务并备份。确认 MySQL 基线为 12 后，在单个会话执行 [023](mysql/023_subject_avatar.sql)。该脚本可重跑，原登记的显示名和时区授权不变，头像授权初始关闭。核对基线 13 后启动配套网关和前端。业务应用无需变更目录库或重建同步水位。系统管理员在「接入配置」写入 `sync_avatar`，省略字段保留原值。网关用 Go 的 `golang.org/x/image/draw` 生成 JPEG 副本，读取历史图片需要 [MongoDB 003 和缩略图补齐](mongo/README.md#名单头像升级)。

回退时隔离写入，恢复配对备份及原基线 12 构建，按恢复流程核对安全操作和水位。旧版不支持头像授权，回退前记录需在再次升级后复核的配置。

### P-08 配套发布与回退

1. 停止平台及业务库写入和投递。保留基线 11 网关、完整静态目录、临时应用及消费者、原 issuer 和配置引用。备份 MySQL、配对头像库和具备目录投影的业务库，并记录安全流、目录水位及邮件和消息投递状态。
2. 使用单个 MySQL 会话运行 022，首次 SQL 错误即退出。可从中断处重跑 022，DDL 守卫检查已落地结构，回填事务随基线标记一起提交。已有 P-07 业务目录先执行 [P-08 目录升级](../backend/appdirectory/upgrade-p08.sql)。启动基线 12 成套构建后核对会话、邮件续跑和目录授权，显式授予字段后按新代次重建投影。
3. 回退时隔离流量并停止新进程，从备份在独立库还原基线 11 平台、业务库和头像配对，推进恢复代次。按现有外部台账补放恢复点之后的安全操作，核对原 issuer、旧会话拒绝、稳定人员键和消费者水位后再开放。恢复点之后的 P-08 日期与审计事实可导出给有权方核对并在前向恢复后补齐。
4. 同版恢复使用所选恢复点记录的操作回执、个人事件完成标记、已读消息和邮件状态。备份内 `sent` 邮件不会重新入队。SMTP 受理与数据库标记之间若发生停机，或选择了早于受理的恢复点，须对照 SMTP 台账核实待发件再恢复邮件工作器。 [隔离验收](../deploy/testing.md#p-08-验收)

### P-07 配套发布与回退

1. 使用基线 10 原版 `check-application-cutover` 核对非终态登记，完成旧登记配置或注销。停写并停旧网关、试点与目录消费。保留旧二进制、完整静态目录、配置、平台及头像配对备份和业务库备份。登记平台与业务库的安全事件水位。
2. 用同一 MySQL 客户端会话执行 021，执行工具须在首次 SQL 错误时停止。021 在更改表前阻断非终态未分类登记，迁入 `administrative → complete`、`production → partial`。原组织根、凭证和稳定业务映射保留。现有镜像更换代次。依次执行独立业务库迁移并启动配套网关、前端及临时应用。确认新基线预检、平台会话、各模式及安全撤销。
3. 回退时隔离入口和业务任务并停止新构建，在独立库还原基线 10 平台、头像和业务库备份，使用原 issuer 启动旧成套构建。推进外部恢复代次，重放备份后的冻结、注销和凭证轮换。核对旧凭证及会话拒绝、稳定业务 ID 和恢复后确认水位后再开放访问。 [隔离验收](../deploy/testing.md#p-07-验收)

### P-06 配套发布与回退

1. P-06 的 v2 构建使用基线 10。复演时使用对应源码的基线 10 清单初始化空库。已有基线 8 先执行 019 和 020，按原升级流程确认主体、账号绑定、事件水位及头像配对，再使用基线 10 的 v1 构建处置既有登记。
2. 使用候选二进制运行 `open-auth check-application-cutover -config <path>`。命令只读取目标 MySQL，返回登记 ID、应用键、状态、预设、已记录实例数、最近心跳与 `blocks_cutover`。发现未分类的非终态登记时退出码为 1。核对历史心跳，并与部署方确认实际客户端及维护窗口。用 v1 控制台逐项配置留用登记的明确预设，按需批准目录及本地策略，或按原流程注销登记。已注销的 `legacy` 标记保留用于审计。
3. 发布窗口停止旧试点和入口，保留基线 10 的旧网关、前端、试点二进制与配置，以及平台、头像和业务库配对备份及部署密钥引用。用候选构建再次预检，确认退出码为 0。按新路径发布 v2 构建并启动网关。为留用试点重发应用凭证，以 v2 完成登录、快登、准入、续期及同步验证后开放流量。 [入口路径与代理](../.docs/S-08-工程布局与部署单元.md#5-发布观测与恢复)
4. 回退时隔离入口和任务，停止新试点并使在途快登失效。在独立库恢复原备份与头像配对，用原 issuer 和对应基线 10 的 v1 网关、前端、试点核对主体、待发记录和确认位置。已接流量时先推进外部恢复代次，按台账重放备份后的冻结、注销及凭证重发。核对旧凭证、旧会话及历史业务权限，安全消费者完成补偿后再开放入口。切回 v2 时按恢复代次及现行授权重新核对目录。 [全局恢复策略](../.docs/S-08-工程布局与部署单元.md#5-发布观测与恢复) · [隔离验收](../deploy/testing.md#p-06-验收)

### 业务库中的目录消费者基线

新业务库按 [目录 DDL](../backend/appdirectory/schema.sql) 及 [安全 Inbox DDL](../backend/appinbox/schema.sql) 安装。临时应用另执行 [试点 DDL](../backend/internal/directorypilot/schema.sql)。现有 P-06 业务库备份后执行 [P-07 目录升级](../backend/appdirectory/upgrade-p07.sql)，临时应用另执行 [P-07 试点升级](../backend/internal/directorypilot/upgrade-p07.sql)。已有 P-07 业务目录执行 [P-08 目录升级](../backend/appdirectory/upgrade-p08.sql)。

新版消费者读取当前授权并重新安装镜像。原人员与业务记录的稳定键保留，已通过现行来源核验的记录补齐人员键。安全事件可沿用原 Inbox 水位。 [消费者与试点](../backend/appdirectory/README.md)

### P-05 配套发布与回退

1. 停止旧进程并保留基线 6 的备份、头像配对、部署秘密、旧网关和完整静态目录。逻辑导出可使用 `mysqldump --single-transaction --hex-blob --no-tablespaces DB_NAME`，保留二进制 ID、摘要和公钥材料的原字节。核对备份可以导入隔离库。
2. 执行 017、018。确认基线 8 及已存在账号、组织、应用、审批和水位。部署配套构建并验证就绪、登录返回、新查询接口及浏览器操作。
3. 若需回退，关闭新进程与快登入口。在另一个隔离库导入基线 6 的备份，核对配对存储和部署秘密，启动原版配套构建。确认就绪、管理员主体、登录回跳和原书签。旧网关校验基线 6，单独切换二进制无法完成回退。
4. 已开放写入时按恢复规程核对备份后的账号代次、冻结、注销、凭证变更和交付状态。确认恢复代次和应用重连条件后再切流。 [发布与恢复](../.docs/S-08-工程布局与部署单元.md#5-发布观测与恢复)

版本 1 或缺少基线标记的库需要按实际结构审阅迁移。业务应用将 [共享 Inbox 的 DDL](../backend/appinbox/schema.sql) 安装在自身数据库。

开发环境按[仓库首页](../README.md)启动并导入。生产使用独立迁移身份，运行身份只持有用例所需的数据权限。M1–M5 验证真实事务、协议、故障、性能及恢复。
