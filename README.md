# OpenAuth

OpenAuth 是面向内部业务系统的统一认证接入平台，为员工和内部 Web 应用提供统一账号、单点登录、应用准入与组织管理。业务系统通过 OpenID Connect 接入，并管理自身的角色和操作权限。员工可使用独立登录名，邮箱选填。

当前实现提供账号与组织审批、应用授权、可选邮箱和凭据恢复。业务应用通过 OIDC 和 `/v2/application` 在线准入。默认由平台管控会话，支持续期、心跳、撤销与对账。仅做选择性绑定且无目录权限的应用可在新建登记时选择自主会话。两种策略均可按授权订阅平台资料，其他资料流按登记类型及范围授权。 [应用接入指南](backend/internal/gateway/internal/public/integration/guide.md)

账号可维护本人资料、登录别名与账户时区。普通标准账号可浏览归属基地组织树和开放名单，并从个人概览及资料页查阅本人核验档案。有权办理的人员从组织工作台的成员档案开展查询、提报和复核。基地管理员直接任免档案负责人，组织管理员按直属关系提报任职。系统管理员和跨基地账号不进入档案流程。应用按授权读取 v3 目录和主体，同步平台资料、归属历史或档案。[G1 平台验收](.docs/archive/2026-12-28/P-11-G1-第四轮修复与验收.md) · [成员流示例](backend/appstreams/README.md)。临时应用使用独立业务库验证同步和撤销。 [组织目录与试点](backend/appdirectory/README.md)

控制台包括个人中心、组织工作台与系统管理。跨基地账号进入受限的「我的应用」，可按基地筛选、快登及维护本人资料。公开系统手册位于 `/manual`。 [F-01 页面设计](web/frontend/.docs/F-01-注册与管理终端设计.md)

## 本地开发

在仓库根目录用 PowerShell 7 执行。

```powershell
./scripts/dev/setup.ps1
./scripts/dev/start.ps1
```

setup 创建 Git 忽略的 `.env.development` 并初始化持久开发库。start 用同一文件构建并启动应用。当前网关要求 MySQL 基线 18。停写并备份配对数据后，基线 11 从 022 起、12 从 023 起、13 从 024 起顺序升级到 026，再依次执行 027、028，核对 MongoDB 004、存储配对和就绪探针。 [日常启动说明](deploy/development.md) · [数据库基线和切换](schemas/README.md#从已有基线升级) · [配置示例](.env.example)

在配置的浏览器地址下打开 `/login` 可重新输入账号和密码。 [本地登录与排查](deploy/development.md#本地登录与排查)

一次性实操和自动化回归使用各自的隔离数据库。 [隔离测试说明](deploy/testing.md)

从文档导航开始。部署边界、前端承载和可选邮箱的决策见 S-13。 [文档导航与阅读顺序](.docs/README.md) · [S-13 设计决策与现状衔接](.docs/S-13-设计决策与现状衔接.md)

## 全局文档

- [S-01 需求说明](.docs/S-01-初版需求计划.md)
- [S-02 全局设计与实施约定](.docs/S-02-全局设计与实施约定.md)
- [S-03 系统总体架构](.docs/S-03-初版架构设计.md)
- [S-08 配置、部署与运维](.docs/S-08-工程布局与部署单元.md)
- [S-09 系统功能设计](.docs/S-09-系统功能设计.md)
- [S-10 接口与事件公共规范](.docs/S-10-接口与事件公共规范.md)
- [S-11 领域数据与一致性](.docs/S-11-领域数据与一致性设计.md)
- [S-12 认证安全与威胁边界](.docs/S-12-认证安全与威胁边界.md)
- [S-14 需求追踪与验收矩阵](.docs/S-14-需求追踪与验收矩阵.md)
- [P-01 开发实施与验证计划](.docs/P-01-架构与选型验证计划.md)
- [P-11 成员档案 G1 归档](.docs/archive/2026-12-28/README.md) · [平台复验](deploy/testing.md#p-11-统一复验) · [待开展的 G2 验证](.docs/archive/2026-12-28/P-11-成员档案与基础人事信息管理实施计划.md#7-统一验证矩阵)
- [P-05 控制台优化与平台能力归档](.docs/archive/2026-12-03/P-05-控制台优化与平台能力实施计划.md)
- [P-06 账号体验、组织目录与 v2 接入归档](.docs/archive/2026-12-03/P-06-账号体验与应用组织目录实施计划.md)
- [MySQL 基线及表清单](schemas/README.md)
- [M0 依赖与发布清单](deploy/m0-release.md)
- [文档归档与结项计划](.docs/archive/README.md)

## 模块入口

- [authenticator · 身份与准入模块](backend/internal/authenticator/README.md)
- [engine · 自研认证引擎模块](backend/internal/engine/README.md)
- [gateway · HTTP 入口](backend/internal/gateway/README.md)
- [frontend · 注册与管理终端](web/frontend/README.md)
