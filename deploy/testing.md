# 隔离测试与一次性实操

日常开发使用持久化的 `.env.development` 和开发库。以下验证流程使用独立数据库，适合复测当前主线。 [日常本地开发](development.md)

## 自动化集成

在仓库根目录运行。若还没有本地环境文件，先用 `./scripts/dev/setup.ps1 -PrepareOnly` 生成。

```powershell
./scripts/dev/test-integration.ps1
./scripts/dev/test-integration.ps1 -Race
```

脚本读取 `.env.development` 并启动 MySQL 与 MongoDB。可指定 `OPEN_AUTH_INTEGRATION_MYSQL_DSN`，留空时使用本地开发连接。测试连接账号需有创建和删除隔离库的权限。Go 套件为每个场景建立随机命名的 `open_auth_it_*` 数据库，测试结束后清理。共享 Inbox 验收另用一个隔离业务数据库，头像测试复用本地 Compose 的集合校验规则。开发库不作为回归数据源，测试无需运行独立前端进程。

测试启用与正式进程相同的路由和业务用例，由正常的管理员初始化、BFF 登录、创建账号、激活、组织审批和应用登记建立用例数据。可用 `go -C backend test ./...` 运行轻量测试。独立 MySQL 集成由环境文件驱动的脚本启用。

M3 验收用例位于 [应用交付与生命周期](../backend/internal/gateway/acceptance/delivery_test.go)和[资料、Logo 及审计](../backend/internal/gateway/acceptance/profile_test.go)。故障通过隔离数据库触发器、可控时间数据及回环 MongoDB 断连端口复测。业务受保护 API 由两个独立监听实例验证。

[跨基地与同组织名单用例](../backend/internal/gateway/acceptance/cross_base_test.go)覆盖基线 5 到 6 升级、两个基地上的准入与冻结、当面重置、现行受限平台会话，以及直属成员名单的字段、分页和退出。

## 控制台自动化浏览器验收

从仓库根目录运行。测试用新的 MySQL 隔离库和真实 Go 网关提供生产 `dist`，由浏览器走同源 OIDC、Cookie 和 CSRF。第一种方式使用 Playwright 自带的 Chromium。

```powershell
npm --prefix web/frontend ci
npm --prefix web/frontend run build
npm --prefix web/frontend exec -- playwright install chromium
./scripts/dev/test-integration.ps1 -ConsoleBrowser
```

也可传 `-ChromiumExecutable` 使用已安装的 Chrome。需要查看布局时传 `-EvidenceDirectory` 指向绝对目录，输出分别覆盖桌面、390px 窄屏和 320px 深色场景。测试凭据经夹具进程标准输入传给浏览器，失败截图遮盖密码和一次性结果控件。

夹具建立两个基地、兼任管理员、多关系成员、超过一页的直属名单和超过 250 个节点的目录分支。P-05 在同一工装覆盖同名组织、320/390/768/1440 像素导航、页内操作、归档树定位、消息、邀请及独立试点业务入口。 [Go 夹具与接口断言](../backend/internal/gateway/acceptance/console_test.go) · [浏览器步骤](../web/frontend/scripts/p04-console.mjs) · [P-05 验收矩阵](../.docs/archive/2026-12-03/P-05-控制台优化与平台能力实施计划.md#5-验收门槛)

P-05 的隔离接口验收使用 `TestP05ConsoleQueries`、`TestP05Messages`、`TestP05QuickLogin` 和 `TestP05UpgradeBaseline6`。账号队列在真实 MySQL 中核对邮件排队、发送和设密事实。消息使用审批回滚及物化中断验证重试。快登使用独立 OIDC 客户端、真实回调和受保护 API 核对准入主体。回退演练按数据库基线说明从备份恢复原版成套构建。 [配套发布和回退](../schemas/README.md#p-05-配套发布与回退)

## P-06 验收

本节保留基线 10 的发布复演方式。涉及旧构建的发布用例从 P-06 对应源码运行，使用同阶段的迁移清单、构建和配置。基线 11 的常规回归及回退使用下节的 P-07 套件。

自动化使用 `TestP06AccountsAndCandidates`、`TestP06DirectoryPilots`、`TestP06DirectoryCapacity` 和 `TestP06UpgradeFromBaseline8`。两个试点各用一个业务 MySQL 库，执行真实 OIDC 回调、v2 准入、快登、JSON 续期和业务 API。对照快照页、持久 Inbox、目录与安全事件水位及旧会话的实际阻断。浏览器套件覆盖 v2 接入文档、显式预设、公开注册重名、390px 键盘切页、本人别名、审批查询、名单列及 P-04/P-05 回归。

二次审查复验使用 `TestP06DirectoryLivePreset`、`TestP06DirectoryCredentialRotation`、`TestP06DirectoryPauseResume` 及扩充后的 `TestP06DirectoryCapacity`。容量夹具包含 125 页，在第 12 页由服务端实际限流，第 24 页断线后启动新消费者。核对业务库的暂存页、投影状态和连续增量确认。 [关闭记录](../.docs/archive/2026-12-03/P-06-账号体验与应用组织目录实施计划.md#7-二次审查问题)

`TestP06ApplicationV2Contracts` 检查旧路由直接返回 404、显式预设及同键重试重新鉴权。`TestP06CutoverPreflight` 使用基线 10 的原版建立启用、暂停和已注销的 v1 登记。验证处置前的阻断、处置后的真实启动、既有无键准入引用和安全水位。`TestP06Baseline10Rollback` 恢复平台及业务库备份，运行原版网关、静态产物和试点，核对恢复代次、冻结、注销、凭证重发和业务会话。基线 8 回退子测试继续验证升级前的原构建。两个回退演练使用 Compose MySQL 的 `mysqldump`、配对的隔离头像库和原 issuer。

为完整验收提供三个配套目录。`P06_BASELINE8_RELEASE` 包含基线 8 网关与 `dist`。`P06_BASELINE10_RELEASE` 包含 v1 的基线 10 网关、试点及 `dist`。`P06_V2_RELEASE` 包含候选网关、试点及 `dist`。Windows 二进制使用 `.exe` 后缀。带构建目录的用例会直接启动对应二进制，目录缺失时该发布演练会跳过。

```powershell
npm --prefix web/frontend run build
$env:P06_BASELINE8_RELEASE = 'D:/acceptance/open-auth-baseline8'
$env:P06_BASELINE10_RELEASE = 'D:/acceptance/open-auth-baseline10-v1'
$env:P06_V2_RELEASE = 'D:/acceptance/open-auth-v2'
New-Item -ItemType Directory -Path $env:P06_V2_RELEASE -Force | Out-Null
go -C backend build -o (Join-Path $env:P06_V2_RELEASE 'open-auth.exe') ./cmd/open-auth
go -C backend build -o (Join-Path $env:P06_V2_RELEASE 'directory-pilot.exe') ./cmd/directory-pilot
Copy-Item -LiteralPath web/frontend/dist -Destination $env:P06_V2_RELEASE -Recurse
./scripts/dev/test-integration.ps1 -Race -ConsoleBrowser
```

OpenAPI 3.1 验收使用 `openapi-spec-validator backend/internal/gateway/.docs/api/openapi.yaml`。用例和结果见 [P-06 v2 切换验收](../.docs/archive/2026-12-03/P-06-账号体验与应用组织目录实施计划.md#95-切换验收记录)。

`TestP06CutoverPreflight` 和 `TestP06Baseline10Rollback` 依赖 P-06 的基线 10 测试夹具。从 P-06 结项源码 `6a09319` 单独运行这两个发布用例。执行当前基线的回归时，留空 `P06_BASELINE10_RELEASE`，并用下文的 `P07_BASELINE10_RELEASE` 复验基线 10 至当前基线的配套升级。

## P-11 统一复验

[P-11 第 7 节](../.docs/archive/2026-12-28/P-11-成员档案与基础人事信息管理实施计划.md#7-统一验证矩阵)列出验收场景。G1 已通过本地平台验收，复跑方法、环境和保留项见[第四轮记录](../.docs/archive/2026-12-28/P-11-G1-第四轮修复与验收.md)。G2 的真实名册、假勤双实例和入职日尚待验证。

在 Linux 或 WSL 从仓库根目录运行 [`scripts/dev/verify-p11.sh`](../scripts/dev/verify-p11.sh)。需要包含 6cab24e 的 Git 历史、Docker Compose、Go 1.27.4、Node 24、npm、Playwright Chromium 和安装了 openapi-spec-validator 的 Python 3。入口复制工作区，重建基线 16 和候选，启动专用回环服务，运行契约、构建、浏览器、迁移断点、全仓与竞态检查，核对实际覆盖和跳过项，退出时移除专用容器和卷。日志与构建保存在脚本打印的目录。历史版本专用测试及 Worklane 联动单列跳过。

快速定位可在配好隔离服务与配套构建后运行 `go -C backend test -count=1 -timeout=40m -v ./internal/gateway/acceptance -run 'TestP11|TestP08Browser'`。迁移断点由统一入口通过 `-tags=p11_migrations` 启用。禁止将还原或停 SMTP 测试指向共享实例。下文 P-07 至 P-09 命令用于复现原版本。

## P-07 验收

生成的组织、人员、登记和业务记录使用隔离库。回退演练额外使用 P-06 v2 的基线 10 原构建。将该版本的 `open-auth.exe`、`directory-pilot.exe`、完整 `dist/` 及同版本业务库的三个初始化脚本放到同一构建目录。将 `backend/appinbox/schema.sql`、`backend/appdirectory/schema.sql`、`backend/internal/directorypilot/schema.sql` 分别保存为其中的 `schema/appinbox.sql`、`schema/appdirectory.sql` 和 `schema/pilot.sql`。

```powershell
npm --prefix web/frontend run build
$env:P07_BASELINE10_RELEASE = 'D:/acceptance/open-auth-p06-v2'
./scripts/dev/test-integration.ps1 -Race -ConsoleBrowser
openapi-spec-validator backend/internal/gateway/.docs/api/openapi.yaml
```

- `TestP07OrganizationSource`、`TestP07OpenRoster` 和 `TestP07MappingTransition` 覆盖名册对账、归属和标签历史、名单权限、目录投影与业务库清点切换。 [隔离接口用例](../backend/internal/gateway/acceptance/p07_platform_test.go)
- `TestP07CrossBaseTimeZone` 覆盖两个基地、实际 OIDC 快登、完整映射拦截、本人资料及获准应用重读时区。 `TestP07Browser` 验证职位管理、名单关闭后清除、公开书签、窄屏导航、时区转换和计划持久化。 [浏览器步骤](../web/frontend/scripts/p07-console.mjs)
- `TestP07DirectoryActivityCommit` 验证目录重建或恢复代次变化时回滚写入，并在新镜像就绪后重试。`TestP07LocalAndMirrorActivities` 验证开启镜像后两类组织仍由各自的关系授权。`TestP07BusinessDateBoundaries` 核对跳过或重复午夜、固定 UTC+08:00 和整日跳过。`TestP07Browser` 同时核对日期查询下历史职位的摘要和详情。 [二次审查接口用例](../backend/internal/gateway/acceptance/p07_review_test.go) · [浏览器步骤](../web/frontend/scripts/p07-console.mjs)
- `TestP07UnclassifiedMigration` 核对进入基线 11 前的登记阻断。设置 `P07_BASELINE10_RELEASE` 后，`TestP07Baseline10UpgradeRollback` 以原版网关创建旧登记和业务绑定，备份后升级。回退以原 issuer 和原构建恢复，并补齐安全操作、确认水位及实际凭证和会话拒绝。 [发布用例](../backend/internal/gateway/acceptance/p07_release_test.go) · [回退步骤](../schemas/README.md#p-07-配套发布与回退)
- 终审补充 `TestP07Browser` 的单独资料保存、旧书签跳转及名单旧游标恢复。发布演练补完整镜像业务库从原构建带入既有活动，重建后用原人员键登录并持久化新活动。 [终审登记](../.docs/archive/2026-12-21/P-07-组织源与职能目录实施计划.md#9-终审修复)

## P-08 验收

使用基线 13 候选与基线 11 原配套构建，依次执行 022 和 023。原构建目录包含网关、完整 `dist`、临时应用和 `schema/appinbox.sql`、`schema/appdirectory.sql`、`schema/pilot.sql`。原目录消费用例直接启动基线 11 临时应用。应用登记、邮箱及名册使用生成数据，所有平台和业务 MySQL 数据均由验收套件单独建立。

```powershell
npm --prefix web/frontend run build
$env:P08_BASELINE11_RELEASE = 'D:/acceptance/open-auth-baseline11'
$env:P08_CANDIDATE_RELEASE = 'D:/acceptance/open-auth-baseline13'
$env:P08_MAILPIT_URL = 'http://127.0.0.1:18025'
New-Item -ItemType Directory -Force -Path $env:P08_CANDIDATE_RELEASE | Out-Null
go -C backend build -o (Join-Path $env:P08_CANDIDATE_RELEASE 'open-auth.exe') ./cmd/open-auth
go -C backend build -o (Join-Path $env:P08_CANDIDATE_RELEASE 'directory-pilot.exe') ./cmd/directory-pilot
Copy-Item -LiteralPath web/frontend/dist -Destination $env:P08_CANDIDATE_RELEASE -Recurse
./scripts/dev/test-integration.ps1 -Race -ConsoleBrowser
openapi-spec-validator backend/internal/gateway/.docs/api/openapi.yaml
```

`P08_MAILPIT_URL` 使用本地 Compose 的 Mailpit HTTP 端口，SMTP 端点读取同一开发配置。将 `P07_BASELINE10_RELEASE` 同时指向基线 10 原成套构建，可复演 A13 升级回退。可传 `-ChromiumExecutable` 复用本机 Chrome。

- `TestP08HireDateAndPersonalAudit`、`TestP08AffectedMembers` 和 `TestP08ReliableMemberInbox` 验证日期授权、权限来源变更、冻结和审批例外、本人审计隔离、提交及物化回滚、进程重启和并发去重。 [平台接口用例](../backend/internal/gateway/acceptance/p08_member_test.go)
- `TestP08HireDateProjection` 是历史目录日期用例。基线 17 改由 [TestP11PersonnelStream](../backend/internal/gateway/acceptance/p11_personnel_test.go) 核对投影、权限子集、历史分段与撤权。
- `TestP08Browser` 以桌面和 320 像素窗口核对编辑、预览刷新及关闭焦点、单条已读、审计跳转、跨基地受限路由，以及同名应用登记 ID 和跨基地账号重新启用的消息与审计详情。 [浏览器脚本](../web/frontend/scripts/p08-console.mjs)
- `TestP08FormalMail` 使用真实网关和 Mailpit，覆盖 SMTP 中断期间冻结及批准生效、恢复后实投、地址变更、无邮箱和终态筛选、组合激活及恢复已发送状态。`TestP08Baseline11UpgradeRollback` 使用旧网关、静态产物及目录消费者，核对基线回填与重跑、历史主体和数据库备份回退。缺少配套构建或 Mailpit 参数时相应测试显式跳过。备份恢复步骤通过 `open-auth-dev` Compose 的 MySQL 服务操作工装创建的随机库，连接地址应与之对应。若本机 SMTP 握手因反向解析超时，可在独立的回环 Mailpit 容器启用 `--smtp-disable-rdns` 再复验。 [邮件用例](../backend/internal/gateway/acceptance/p08_mail_test.go) · [升级回退用例](../backend/internal/gateway/acceptance/p08_release_test.go)
- `TestP08Review*` 复验当面激活发出后修订日期、冻结期间物化终审结果，以及同名应用独立授权和实际准入。`TestP08FormalMail` 同时复验 Mailpit 已发送的激活码在修订日期后可使用一次。 [追加审查用例](../backend/internal/gateway/acceptance/p08_review_test.go) · [邮件用例](../backend/internal/gateway/acceptance/p08_mail_test.go)
- `TestP08AccountRecoveryNotices` 核对解冻与重新启用的本人消息、冻结和停用免发、组合更新、无变化提交、同键重试、工作器重建及收件人隔离，并对照本人审计的前后状态。 [账号恢复用例](../backend/internal/gateway/acceptance/p08_member_test.go)
- `TestP08HireDateKeepsActiveCredentials` 和 `TestP08ControlledActionSupersession` 核对日期修改及重发。 `TestP08MailHandoff` 验证同账号收件交接顺序、已交付任务、旧绑定取消及失败退避。 `TestP08NaturalApprovalExpiration` 核对并行过期处理、结果消息与本人审计。 `TestP08Browser` 还核对重新登录后恢复日期编辑、本人审计和跨基地消息定位。 [终审登记](../.docs/archive/2026-12-21/P-08-入职日期与成员知情实施计划.md#9-终审修复)

A11 已并入 P-11 V18，改用入职日场景。 [P-08 验收条件](../.docs/archive/2026-12-21/P-08-入职日期与成员知情实施计划.md#6-验收与退出条件)

## 业务展示字段验收

在隔离 MySQL 和配对 MongoDB 上运行 `TestSubjectAvatarMigration` 与 `TestSubjectDisplayFields`。前者从基线 12 验证已有授权保留和重复迁移。后者验证 v3 单人查询的独立授权、跨登记 404、禁用客户端、暂停登记、清除图片、图片不可用和对账字段边界。`TestP04Console` 使用浏览器验证系统管理员单独勾选头像、保存后回读以及其他两项保持关闭。

## P-09 验收

使用基线 13 隔离库。浏览器工装生成普通成员、跨基地账号、单一与多组织履职账号和系统管理员。凭据仅通过标准输入传入浏览器进程。传入已安装的 Chrome 可额外启用真正的 200% 浏览器缩放，缩放保存在一次性测试 profile 中。

```powershell
npm --prefix web/frontend ci
npm --prefix web/frontend run build
./scripts/dev/test-integration.ps1 -ConsoleBrowser -P09Browser `
  -ChromiumExecutable 'C:/Program Files/Google/Chrome/Application/chrome.exe' `
  -EvidenceDirectory 'D:/acceptance/open-auth-p09'
go -C backend vet ./...
openapi-spec-validator backend/internal/gateway/.docs/api/openapi.yaml
```

名单缩略图使用 [MongoDB 003](../schemas/mongo/README.md#名单头像升级)，P-09 当时的 MySQL 基线为 13。设置本机 `OPEN_AUTH_MONGO_URI` 后，`TestP09Browser` 在一次性配对库上传合成 PNG，确认账号表格可解码 JPEG 副本。`TestP09DisplayNameAvatars` 验证开放名单、职责交接和审批使用显示名对应的头像，并核对开放名单不增加其他字段。`TestM3ProfileMongoAndDisplayNameFiltering` 验证同组织、账号和职责名单的归属、断连及移除，`TestP02AvatarCleanupRequiresPairedStorage` 验证补齐命令的配对和重复执行。P04 核对成员头像和文字居中。P09 检查无未读和 99+ 时的按钮尺寸，两处折叠面板的四边，账号卡片头像尺寸，以及滚动后吸顶分隔线、刷新和返回的可点击区域。

`TestP09Browser` 检查角色落地、显式返回、键盘跳转、会话预警、重新认证、首页卡片等高与单页手册目录。延迟 `/v1/management/me` 时断言侧栏与账号按钮的 DOM 节点持续存在，正文等待核验，换号和会话失效后旧入口消失。320px 和 1440px 下验证访问错误提示的图标对齐与键盘重试，以及未知页面直接访问和刷新时的 HTTP 404、提示和返回概览。证据目录记录 320/390/600/900/1440 的深浅色截图、200% 截图、请求数、gzip 字节和 axe 严重项。P04/P07/P08 浏览器用例继续覆盖手册原文及锚点、旧路径 404、审批冲突、组织定位、应用快登、消息标记已读及本人审计。应用 Logo 和消息过滤另有 `TestP09PersonalApplicationBranding` 与 `TestP09MessageFilters` 使用实际隔离数据库复验。

`p09-candidate.json` 中，独立冷缓存样本按 `fonts`、`fontBytes` 统计 WOFF2 请求和响应体字节。固定夹具上的登录页、四种工作台、首页与手册每页最多 4 个文件、384 KiB。检查原始字库可回退，避免对真实姓名或组织名限制字符。按页面汇总 `paintMs` 与 `lastFontMs` 可分别得到首次内容绘制、最后一个字体响应结束相对导航开始的时间。后者不含字体解码时间。JS 预算只对比有阶段 0 样本的登录页与四种工作台。子集更新见 [前端说明](../web/frontend/README.md#字体子集)。

`TestIdentityAndPlatformSessions` 在隔离 MySQL 中比对工作台与审批、激活队列计数，核对调动双方和申请人可见的预览字段、创建时间过滤及决定后的计数变化。`TestP04Console` 的 Chromium 子测试在 390 像素确认另一侧先批准时会提示版本冲突、保留理由并允许用键盘重试。

对照构建使用 `bd60650` 的 Go 和前端 `dist`。在归档副本中复制 `p09_browser_test.go` 作为夹具入口，并设置 `OPEN_AUTH_P09_BASELINE=1`、`OPEN_AUTH_P09_BROWSER=1`、`OPEN_AUTH_P09_RUNNER`（候选工作区的 `scripts/p09-console.mjs` 绝对路径），使用同一 Chrome、隔离数据库和脚本执行。调用候选工装时可将 `OPEN_AUTH_P09_BUDGET` 指向对照生成的 `p09-baseline.json`，检查每个同宽同配色样本的首屏 JS 预算。完整 profile/security 返回契约使用成套网关和 `dist`。历史对照采用 MySQL 基线 12，P-09 候选采用基线 13，名单缩略图需要 MongoDB 003。 [验收条件](../.docs/archive/2026-12-21/P-09-终端体验强化与信息架构实施计划.md#10-验收矩阵)

混搭回归使用同一工装与 `OPEN_AUTH_P09_DIST`（另一个构建的 `dist` 绝对路径）。在基线源码上运行时指定 `OPEN_AUTH_P09_MIXED=candidate-frontend`，在候选源码上运行时指定 `OPEN_AUTH_P09_MIXED=candidate-gateway`。用例覆盖基础登录返回、普通成员与跨基地会话、系统概览，以及旧后端缺少摘要和会话截止时的基础操作。新前端搭配旧网关时还验证隐藏头像授权、仅改登记名称并保存。完整个人申请分页、展示授权和登录深链接按当前成套构建验收。

### P-09 审查回归

正常 `TestP09Browser` 包含以下检查。只运行追加场景时，在相同隔离环境下设置 `OPEN_AUTH_P09_REVIEW=1` 和 `OPEN_AUTH_P09_BROWSER=1`，执行 `go -C backend test -count=1 -v ./internal/gateway/acceptance -run '^TestP09(Browser|PersonalRequests)$'`。完整矩阵运行前清除 `OPEN_AUTH_P09_REVIEW`。历史基线与混搭模式单独运行。

- P2-01 和 P2-02 在 [P09 脚本](../web/frontend/scripts/p09-console.mjs) 中检查公开页、密码与邮箱页、后台恢复和失效，注入资料读取 503 后重试，另用第二次真实写入触发版本变化和 409。有配对 MongoDB 时还通过表单上传、更新及移除头像。
- P2-03 用 [TestP09PersonalRequests](../backend/internal/gateway/acceptance/p09_requests_test.go) 核对空列表、同时间的 150 条撤回、早期待定、自然到期、151 条待定、游标隔离与摘要。浏览器验证失效恢复、第四页详情及进行中筛选。`TestIdentityAndPlatformSessions` 检查调动申请单侧通过和撤回后的个人待定分页。
- P2-04 在 390 × 700、禁用缓存的相同布局下，用固定 SVG 比较 20 和 80 个登记。日志依次记录请求数、不同登记数、响应体总字节。另查滚动、筛选、收藏、排序、品牌版本、默认图和撤权。真实授权和快登由 `TestP09PersonalApplicationBranding` 与 `TestP05QuickLogin` 验证。
- P1-01 用 `TestP05UpgradeBaseline6` 复验历史事实和升级后的登记查询，P1-02 用 `verifyMixedBuilds` 核对旧网关名称保存。版本、结果和限制见 [审查记录](../.docs/archive/2026-12-21/P-09-终端体验强化与信息架构实施计划.md#17-审查登记与修复复验)。

## 一次性浏览器实操

1. 在根目录运行 `./scripts/dev/setup.ps1 -EnvFile .env.acceptance.local -PrepareOnly`。该文件与开发配置分别生成自己的管理员材料和密钥。
2. 编辑 `.env.acceptance.local`，将 `OPEN_AUTH_DEV_DATABASE` 改为独立的空库名，例如 `open_auth_acceptance`。`OPEN_AUTH_MONGO_DATABASE` 留空时自动使用同名 MongoDB 库，也可显式设置另一独立库名。若开发服务正在运行，将 HTTP 监听、issuer、回调和邮件链接统一切到另一个端口。
3. 运行 `./scripts/dev/setup.ps1 -EnvFile .env.acceptance.local`。核对输出的 MySQL 和 MongoDB 库名均属于验收环境，再运行 `./scripts/dev/start.ps1 -EnvFile .env.acceptance.local`。用该文件里的管理员登录并实操。配对无法核实时，服务暂停头像清理并拒绝上传。
4. 实操完成后停止该进程。需要回收数据时，核对两端库名和验收结果，再按本次验收的数据保留要求清理。测试邮箱及 Compose 依赖可与开发环境共用。

M3 界面复测使用桌面和 390 像素窄屏。以键盘提交登录后，在个人中心分别修改显示名和电话并上传、移除 PNG 头像。在桌面登记应用，在页内结果区核对两类一次性凭证并验证离页清除。使用测试应用凭证发送心跳并上传 Logo，在登记详情查看连接和水位，再执行暂停及恢复。用新浏览器执行该应用的 OIDC 授权，核对登录页 Logo。最后在审计页按操作类型筛选并导出 CSV。通过另一会话先保存资料再在旧页面提交，可复现版本冲突；隔离环境中断头像存储可复现默认头像和上传失败。

P-03 界面复测时，在桌面账号目录选择跨基地类型代建，检查创建结果、类型列和展示名修改。以普通成员在 390 像素窄屏打开自己的直属名单，核对名单页、分页及返回组织树后的焦点。准备多个直属组织和超过 50 人的名单时，逐组织复核分页。

根目录的 `.env.*.local` 文件由 Git 忽略。历史验收记录见 [开发实施计划](../.docs/P-01-架构与选型验证计划.md)。
