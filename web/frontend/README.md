# OpenAuth 前端

OpenAuth 前端使用 React、TypeScript 和 Material UI 9.5.0。在本目录运行 `npm ci` 和 `npm run build`，生成 `dist/`。Go 网关同源提供页面、静态资源、OIDC 与业务 API，登录和凭据流程通过网关验证。 [本地开发与实操](../../deploy/development.md)

| 目录 | 职责 |
| --- | --- |
| [src](src) | `main.tsx` 加载自托管思源宋体（Noto Serif SC），`App.tsx` 安装 Custom 主题、Emotion CSP nonce 与模板通知和对话框 Provider |
| [src/router](src/router) | BrowserRouter 路由、网关注入的登录与退出交互、控制台会话及职责检查 |
| [src/layouts](src/layouts) | CRUD Dashboard 顶栏、可折叠侧栏和手机抽屉，Sign In / Sign Up 认证卡片 |
| [src/theme](src/theme) | 官方 Shared Theme Custom 预设与 CRUD Dashboard 组件覆盖 |
| [src/i18n](src/i18n) | 语言注册、浏览器偏好、命名空间和类型化语义键，初始支持简体中文 |
| [src/api](src/api) | 同源请求、CSRF、幂等请求头与接口类型 |
| [src/components](src/components) · [src/hooks](src/hooks) | 模板页面容器、Data Grid、外置标签表单、数据加载、通知与确认 |
| [src/views](src/views) | 公开概览与接入文档、注册与凭据、个人中心、组织工作台和系统管理 |

官方模板源码和 MIT 许可证位于 [`.templates`](.templates/README.md)。原型沿用 Custom 预设及 CRUD Dashboard、Sign In 和 Sign Up 的组件与样式，页面以 MUI 组件组合现有 OpenAuth 流程。

控制台浏览器回归使用隔离数据库、真实 Go 入口和生产构建，由 Playwright 驱动 Chromium。 [可重复验收步骤](../../deploy/testing.md#控制台自动化浏览器验收)

- [F-01 页面、模板复用与部署配置](.docs/F-01-注册与管理终端设计.md)
- [F-01 §8 国际化规范、文案分区和语义键](.docs/F-01-注册与管理终端设计.md#8-前端国际化)
- [FA-01 路由与接口映射](.docs/api/FA-01-终端接口消费域.md)
- [系统架构](../../.docs/S-03-初版架构设计.md) · [配置、部署与运维](../../.docs/S-08-工程布局与部署单元.md)

## 字体子集

普通构建直接使用 [src/theme/fonts](src/theme/fonts) 中的 WOFF2 和 CSS。全页方案已确定采用同源 Noto Serif SC 和 `font-display: swap`。增改界面文案、手册或接入协议后，应从最新正文重新生成子集，并核对冷缓存首屏的 4 个 WOFF2、384 KiB 上限。界面常用字来自简体中文文案，手册额外字形来自 [任务正文](src/i18n/zh-CN/manual.md) 与后端嵌入的指南和协议。手册 CSS 随页面加载。两份 CSS 都排在 Fontsource 之后，以精确的 `unicode-range` 覆盖原始分片。未收录的汉字仍会按需请求原分片。

仅在更新字库或需要合并新文案的常用字时重新生成。在本目录完成 `npm ci` 后，使用独立 Python 环境执行以下命令。普通构建与运行无需 Python。

```sh
python -m pip install fonttools==4.69.1 brotli==1.2.1
python scripts/subset-ui-font.py
npm run build
```

脚本从锁文件指定的 Fontsource 包提取等宽的简单汉字及标点，保留字重轴与授权信息。四个生成文件一起更新，发布时保留 [OFL 许可证](public/assets/noto-serif-sc.OFL.txt)。[验证冷缓存预算](../../deploy/testing.md#p-09-验收)。
