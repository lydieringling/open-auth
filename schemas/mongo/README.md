# MongoDB 头像存储

当前集合 avatar_blob 只保存头像对象。每张图以一个文档存储，图片和元信息同时写入。UUID 采用 BSON UUID 子类型 4，图片采用普通 BSON 二进制。头像上限 1 MiB，单文档可承载。通用附件存储留待后续设计。

## 初始化

本地 Compose 首次创建数据卷时执行 [001_avatar.js](001_avatar.js)，默认开发库名为 `open_auth`。本地 `setup.ps1` 在指定的 MongoDB 库补齐头像集合及配对设置。生产先升级配对 MySQL 库，再由迁移身份准备同一环境的 MongoDB 库。

1. 在目标 MongoDB 库首次执行 [001_avatar.js](001_avatar.js)。升级时确认已有 `avatar_blob` 集合和校验规则。
2. 从正确的 MySQL 得到 `SELECT BIN_TO_UUID(dataset_id) FROM avatar_storage_owner WHERE singleton=1` 的值。在同一个 `mongosh` 脚本中声明 `const avatarDatasetId = '该 UUID'` 后执行 [002_avatar_storage_owner.js](002_avatar_storage_owner.js)。核对两端归属值一致。脚本可重跑，既有配对冲突会拒绝更新。
3. 配对后在目标库执行 [003_avatar_thumbnail.js](003_avatar_thumbnail.js)，为 `avatar_blob` 允许可选的 `thumbnail_jpeg`，上限 3072 字节。脚本可重复执行。已有 002 的库可直接执行 003。本地 `init-local.ps1` 已串接这一步。缩略图与应用主体查询共用。MySQL 基线 13 单独管理应用的头像授权。
4. MySQL 运行账号对 `avatar_storage_owner` 只读。MongoDB 运行账号可读 `avatar_storage_owner` 并读取、插入和清理 `avatar_blob`。跨环境复制或恢复时先核对配对和引用，再开放头像写入及清理。

## 名单头像升级

新上传在同一次解码中居中裁剪为正方形，透明部分铺白底，最长边 56px，JPEG 副本与原图一起写入。旧校验器拒绝新字段时重试仅写原图。查名单先完成 MySQL 授权和审计，再按本页当前引用一次批读 MongoDB，只投影对象 ID、账号 ID 和缩略图。省略无图、超限、归属不符或不可读取的项，前端显示首字。列表请求不读取原图。

存量库可在 003 执行后，用有权读取 MySQL 引用并更新 MongoDB 头像集合的迁移身份运行 `open-auth backfill-avatar-thumbnails -config config.toml`。命令先核对两库配对，仅为当前仍有引用且带本数据集标记的对象补齐副本，跳过已有副本和未标记的历史对象。运行中断后可重跑。原图、MySQL 引用与资料版本保持不变。回退旧网关时可保留 003 和副本，旧版忽略新增字段。

## 可见性与恢复

1. 身份模块先完成本人的访问校验和图片重编码，再以新 blob_id 持久写入 MongoDB。对象采用不可变写入并等待持久确认。
2. MySQL 事务锁定当前账号及头像版本，复核会话、权限和冲突。有效时更新 blob_id，并一并写审计和操作回执。MongoDB 写失败时不改变当前头像，MySQL 回滚后新对象不对外可见。
3. 读取使用账号当前引用并核对 Mongo 对象的归属账号。缺少对象或 MongoDB 故障时使用默认图，服务记录降级。清除只需提交空引用和新版本。
4. 上传和清理前核对 MySQL 数据集与 MongoDB 标记。清理只处理本数据集写入且超过 24 小时的对象，并在删除前查验 MySQL 当前引用。配对不匹配、标记缺失或存储不可用时暂停清理。升级前无归属标记的对象保留，按当前账号引用继续读取。头像恢复失败时认证及准入继续可用。

MySQL 结构和迁移约定见[数据库基线](../README.md)。
