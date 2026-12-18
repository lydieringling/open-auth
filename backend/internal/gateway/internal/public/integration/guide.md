# OpenAuth 业务应用接入指南 v2

接入方可使用 v2 接口在隔离环境联调。先与管理员确认登记的业务会话策略。平台管控登记按以下步骤接入，应用自主会话按下一节接入。

1. 向系统管理员提供应用名称、业务归属、完整 HTTPS 回调地址和所需人员映射模式。所有业务人员必须对应经核验的平台人员时，选择完整映射 `complete`。允许应用自有人员时，选择部分映射 `partial`。可准备 JPEG 或 PNG Logo，大小不超过 256 KiB，宽高各不超过 1024 像素。
2. 区分 OIDC 客户端秘密和平台应用凭证。两种凭据都保存在业务后端，独立轮换，排查问题时使用脱敏日志。
3. 从部署方获取固定 issuer，并读取其 OIDC 发现文档获取端点和 JWKS。实现授权码与 PKCE S256，校验 state、nonce、签名、aud、issuer 和有效期。
4. 登录后由业务后端调用 `POST /v2/application/admissions`。为每次准入生成 `Idempotency-Key`，同一次请求重试沿用原键。用 issuer 与 sub 找到或创建本地用户，应用自行管理本地角色和权限。续期通过 `POST /v2/application/admissions/renew` 的 JSON `admission_ref` 提交原引用。
5. 启动时先发认证心跳，然后按服务端返回的间隔续报。轮询默认每 2 秒，积压时可立即读取下一批。多实例使用同一个持久 Inbox 和撤销界限，以同一逻辑消费者推进进度。每个受保护入口都按原准入水位读取共享界限。持久应用连续批次后再确认。
6. 重连和日常运行时定期核对进度，最长每 24 小时。超出重放窗口时取得完整快照，持久应用后确认快照，再从下一序号继续。暂时失联时原会话运行至已有截止，新增准入和续期等待在线确认。收到 `401 APP_CREDENTIAL_INVALID` 时，持该值的实例立即停止受保护访问。
7. 更新 Logo 时先读取本登记的展示资料及 ETag，再提交图片和 If-Match。未提供或清除 Logo 时使用默认图标。

首次联调覆盖准入、正常和即时撤销、凭证轮换、重复交付、超窗补偿及原会话截止。以两个独立监听实例的受保护 API 响应确认共享界限生效。

## 只接入统一登录与身份绑定

1. 请系统管理员新建登记，选择「业务会话策略 → 应用自主」「部分映射」和目录权限「无」。登记交付时核对创建所用的 `session_policy=autonomous` 和 `GET /v2/application/status` 返回的策略。记录登记 ID、固定 issuer、精确回调地址和可选快登地址。单独保存 OIDC 客户端秘密和限时应用凭证，凭证到期前由管理员重发。
2. 为绑定、普通登录和快登分别建立短时且一次性的应用事务。完成授权码与 PKCE S256 校验和换码后，用本次访问令牌及应用凭证调用 Admit，显式传 `session_policy=autonomous`。同一事务重试使用原幂等键。核对主体、签发者、登记、策略和 120 秒截止，再按本地规则处理。
3. 按 `iss + sub` 查找本地关联，提交前复查本地授权。未绑定时由应用决定如何处理，无须预先绑定或向平台报备。可自动注册并绑定激活、仅提交注册申请、直接拒绝，或采用其他本地流程。自动开户时防止并发重复创建，不能凭同名或同邮箱认领已有账号。申请待审时不签发会话，后续新登录重新准入。采用显式绑定时，可要求成员先登录本地账号并确认绑定。可用 Admit 响应的 `X-Request-ID` 关联两端记录。
4. 业务会话的续期、退出、停用和解绑由应用处理。应用自主登记无需接入心跳、Renew、撤销事件或对账。测试平台撤权或断连后，新统一登录失败，原会话和本地密码仍按应用规则工作。业务账号停用时，两个入口和已有业务访问均受本地限制。
5. 停止接入时先关闭应用侧入口并暂停登记，等待在途准入结束，按业务政策处置旧会话。要启用平台管控，请使用新的登记及凭证，完成前节的续期和撤销验证，再开放新入口。

## 从我的应用快速登录

1. 向系统管理员提供应用后端的独立 HTTPS 启动地址。该地址按登记配置，回调地址仍按原 OIDC 客户端配置。启动地址可包含应用自己的固定查询字段，`open_auth_launch` 由平台追加。
2. 应用启动入口取唯一的 `open_auth_launch` 引用，并为浏览器保存一个短时、一次性的 OIDC 事务，其中包含独立的随机 state、PKCE verifier 及完整 nonce。生成至少 16 字节的随机 nonce 材料，按下方公式绑定启动引用。生产应用的事务 Cookie 使用 HttpOnly、Secure、SameSite=Lax 和限定期限。

   `nonce = "oa_launch." + base64url_no_pad(SHA256(UTF8(open_auth_launch))) + "." + base64url_no_pad(random_bytes)`

3. 以顶层浏览器导航发起授权码流程。传入 `prompt=none`、`open_auth_launch`、该应用登记的 client_id 和精确 redirect_uri、`scope=openid`、state、完整 nonce 和 S256 challenge。授权入口在同一平台及中央会话仍有效且一致时才核销引用。引用有效期为两分钟。 [OIDC Core 授权码流程](https://openid.net/specs/openid-connect-core-1_0.html#CodeFlowAuth) · [PKCE S256](https://www.rfc-editor.org/rfc/rfc7636.html#section-4.2)
4. 回调先校验并消费本地 state，随后精确换码。验证 ID token 的签名、issuer、aud、到期时间与完整 nonce。按登记策略调用 `POST /v2/application/admissions`，核对 issuer、sub、登记 ID 和策略。应用自主登记按上文步骤 3 处理，快登不额外要求已有绑定。若浏览器已有另一账号的业务会话，建议切换前要求用户确认，取消或失败后保留原会话。
5. 收到 `login_required` 或遇到换码、身份验证、准入失败时，结束本次事务并显示失败。可链接回平台 `/platform/login?return=%2Faccount%2Fapplications`，用户登录后重新发起。禁用带查询参数的访问日志与外部 Referer，启动引用、授权码、令牌及应用秘密都按各自的协议边界保管。未启用快登的登记继续使用业务应用的常规登录。

联调通过应用的受保护接口与已提交准入核对主体。覆盖已有其他业务会话、换号、过期、重放、换登记和发起后撤权。跨基地账号可从「我的应用」按基地选择已配置的快登入口。完整映射应用还须核验该账号对应的业务人员。

接口细节见 [v2 业务应用接入协议](/v2/public/integration/protocol.md)。

## 特殊账号与身份核验

按实际用途区分纯运维与业务管理员。只做恢复的账号可按登记使用维护入口，兼任审批则须按业务人员核验。平台管控 L4–L6 只允许 `disabled` 或 `maintenance`，L1–L3 还可选 `unmapped`，已映射成员仍用统一认证。应用自主仅 L1，固定 `all`。初始化和应急账号应明确启用条件、责任人、范围、审计及善后，不能绕过登记限制。机器账号不走人员绑定。详见系统手册「特殊账号与本地登录」。

核对[主体类型](/v2/public/integration/protocol.md#主体类型)。跨基地账号不进入标准人员目录。完整映射下缺少权威对应时拒绝业务准入。应用角色由业务应用决定，不能根据管理员名称、类型或目录缺失推断。按类型限制的客户端须拒绝或人工复核未知类型。

## 按需接入组织目录

1. 与系统管理员确认获准的组织根和所需字段。目录读取默认关闭，两种映射模式均可申请镜像或精确核验。职位标签与镜像职责须分别授权。
2. 按目录的 `person_id` 核验和预配业务人员，按 `iss + sub` 关联登录主体。数据库同时约束同一平台人员和同一主体的重复绑定。完整映射的新增、导入和启用都须验证人员对应。部分映射可持有应用自有人员，启用其本地登录时由应用认证、停用和审计。
3. 镜像应用在独立业务库逐页暂存同水位快照，校验后原子安装，顺序幂等应用变更组。人员离开授权范围时移除活动镜像，保留原业务人员键及记录采用的关系版本。应用自行维护业务组织、角色、审批和分类规则。
4. 为目录和安全事件运行独立的同步任务。目录等待重建或超出时效时暂停依赖现行关系的写入，或逐次在线核验。以持久投影、已确认水位和真实业务响应验证恢复。 [应用组织目录协议](/v2/public/integration/protocol.md#应用组织目录)
5. 从部分切到完整时，在共享业务库中暂停受影响的写入并等待在途事务结束。处置所有未核验的在用人员，持久化清点结果后按当前 `scope_version` 提交确认。平台更新配置后，读取新版本、更新投影，再恢复业务写入。

## 按需读取用户展示数据

1. 请系统管理员在「应用登记」打开目标应用的「接入配置」，按需勾选显示名、头像缩略图、员工编号和账户时区，保存配置。仅需要头像时可以单独开启头像。
2. 从成功准入的结果取 `sub`，由业务后端携带该登记的 `Authorization: Bearer <应用凭证>` 调用 `GET /v2/application/subjects/{sub}`。不要把应用凭证交给浏览器。
3. 获准后将 `employee_number` 作为自填字符串展示，保留前导零，不作为绑定或权限依据。使用 `display_name` 作为纯文本。将 `avatar_thumbnail` 作为 JPEG 解码，或在允许内嵌图片的页面给它加上 `data:image/jpeg;base64,` 前缀用于图片显示。字段缺省或解码失败时显示默认头像。
4. 联调时分别关闭各项授权，验证下次查询省略对应字段，应用不再沿用旧值。再清除头像，确认显示名、时区和资格判定不受影响。详见[可选业务展示数据](/v2/public/integration/protocol.md#可选业务展示数据)。

## 按需读取账户时区

从同一主体查询的 `time_zone` 读取账户偏好。每次需要新值时重新查询，缺省时使用应用默认值。业务时间仍以 UTC 交换，考勤等业务日界线使用业务约定的时区。

## 成员增量消费示例

先按接入协议完成成员基线。每轮读取本地已持久化的 saved。下例的存储方法在同一事务核验代次、按主体或关系替换数据并记录序号，空关系删除，水位只记序号。请求失败时不确认。

```js
// post(path, body) calls /v2/application/members/ and rejects non-2xx.
const cursor = { stream_epoch: saved.epoch }
const page = await post("pull", cursor)
let seq = BigInt(page.acked_seq)
for (const e of page.events ?? []) {
  if (BigInt(e.seq) !== seq + 1n) throw Error("gap")
  if (BigInt(e.seq) > BigInt(saved.seq)) {
    let value
    switch (e.type) {
      case "profile_changed":
      case "profile_refresh":
        value = await readSubject(e.sub, { "X-Member-Epoch": saved.epoch })
        break
      case "membership_changed":
        value = (await post("history", { ...cursor, membership_id: e.membership_id })).memberships?.[0] ?? null
        break
      case "watermark": break
      default: throw Error("unknown event")
    }
    await store.replaceAndCheckpoint(saved.epoch, e, value)
  }
  seq++
}
if (seq > BigInt(page.acked_seq)) await post("ack", { ...cursor, ack_seq: String(seq) })
```
