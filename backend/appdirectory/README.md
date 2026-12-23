# 应用组织目录消费者

目录消费者通过 `/v3/application/directory` 访问。获准镜像的登记维护独立的组织、人员、关系、目录 Inbox 和快照暂存页。同一登记的实例共用业务库，驱动以 UTC 解析时间。 [目录 DDL](schema.sql) · [安全事件 Inbox](../appinbox/schema.sql) · [业务库升级](../../schemas/README.md#业务库中的目录消费者基线)

切换基线 17 前，旧业务库停写备份后执行 [upgrade-p11.sql](upgrade-p11.sql)，清理暂存、目录收件箱及活动镜像，再启动新版重新同步。脚本中断时保持停写，重新执行整份脚本。目标结构已完成的库可以重跑并保留现有投影。显示名可缺省，以人员键预配。目录关系不再包含职位，人员不再包含入职日期。档案另用 [appstreams](../appstreams/README.md)。

镜像任务调用 `Consumer.Sync`，安全撤销独立推进。限流、断线或重启后从首个未持久化页恢复。原子安装快照并确认后，按事件 ID 和序号应用增量。业务查询匹配当前授权代次和活动投影，用 `fresh_at` 核对水位。超出业务时效时暂停依赖关系的写入或在线核验。

收到 `401 APP_CREDENTIAL_INVALID` 后，当前消费者通过 `CredentialRejected` 标记该凭证拒绝，业务实例应随即停用受影响的受保护操作，并用新凭证创建消费者。持当前凭证的实例可继续同一投影及快照进度。有效凭证确认撤权后清理镜像和暂存页，应用另行维护主体与历史业务记录的关联。

两种映射模式均可获准精确核验。使用 `Consumer.Lookup` 按签发者及主体读取平台人员键及获准字段。应用用 `person_id` 校验人员映射，用 `iss + sub` 关联登录。平台用户会话使用 OIDC 和 v2 Admit。部分映射允许在独立授权下启用应用自有人员的本地登录。 [目录 API](../internal/authenticator/.docs/api/AA-08-应用组织目录.md) · [会话规则](../appinbox/README.md)

P-08 消费者以 `OptionalDate.Present` 区分键省略与获准空值。镜像的 `open_auth_directory_person.hire_date` 为可空 `DATE`，由每次整组人员投影更新。现有 P-07 业务库须执行 [P-08 目录升级](upgrade-p08.sql)，再按活动代次读取日期。业务计算可保存稳定人员键、所用日期及规则版本。

## 隔离临时应用

以 `go -C backend run ./cmd/directory-pilot -listen 127.0.0.1:8091` 运行临时应用。两个进程使用不同回环地址及业务库。可为完整映射配置 `mirror`，为部分映射配置 `lookup` 及 `unmapped`，再交换读取策略验证授权独立。注册回调使用 `PILOT_ORIGIN` 加 `/callback`，快登地址使用 `/login`。 [安全事件 DDL](../appinbox/schema.sql) · [目录 DDL](schema.sql) · [试点 DDL](../internal/directorypilot/schema.sql)

每个进程提供 `PILOT_MYSQL_DSN`、`PILOT_ORIGIN`、`PILOT_ISSUER`、`PILOT_INSTANCE`、`PILOT_REGISTRATION_ID`、`PILOT_CLIENT_ID`、`PILOT_CLIENT_SECRET`、`PILOT_APPLICATION_CREDENTIAL`、`PILOT_MAINTAINER` 及 `PILOT_MAINTAINER_PASSWORD`。旧试点可保留 `PILOT_PRESET` 以兼容原会话 Cookie 名称。模式由当前登记提供。POST 使用试点自己的 Origin。

业务库的共享配置行使模式相关写入和暂停串行。写入提交前复核当前授权版本。依赖镜像的写入还复核本地投影和平台状态中的目录代次、恢复代次及就绪状态。镜像变更或未就绪时回滚，投影就绪后按当前关系重试。应用自有组织的业务写入使用应用本地关系。

通过 `pause` 排空，先持久化 `confirm` 清点结果再向平台提交。启用的未核验人员须先显式绑定或停用。切换后，启用了本地运维的试点可执行 `resume`。若新登记停用本地登录，试点在确认新版本及镜像就绪后随首次合规写入恢复。迁移保留原业务人员键和记录。

| API | 验收用途 |
| --- | --- |
| `GET /login`、`GET /callback`、`GET /protected`、`POST /session/renew` | 验证真实 OIDC、一次性快登引用、v2 Admit、一对一映射及持久会话续期 |
| `POST /local/login`、`GET /ops/projection` | 登录独立维护账号，检查考勤镜像和预配人员 |
| `POST /organizations`、`POST /personnel`、`POST /personnel/import`、`POST /relations` | 维护应用自有组织和人员，核验模式、映射及提交版本 |
| `POST /personnel/{id}/{map,disable,enable}` | 显式核对绑定、停用或启用，启用时复核当前映射要求 |
| `POST /ops/mapping-transition` | 在业务库暂停、确认或恢复写入。JSON 中的 `action` 选择操作 |
| `POST /activities`、`GET /activities` | 持久记录使用的目录关系及标签版本，按获准时区显示同一 UTC 时刻 |

验收在独立业务库使用真实回调。试点进程以回环地址运行，生产应用的认证策略、角色和数据保留由应用确定。 [隔离验收](../../deploy/testing.md)
