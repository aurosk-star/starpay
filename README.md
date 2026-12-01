# Starpay

[![CI](https://github.com/aurosk-star/starpay/actions/workflows/ci.yml/badge.svg)](https://github.com/aurosk-star/starpay/actions/workflows/ci.yml)
[![Security](https://github.com/aurosk-star/starpay/actions/workflows/security.yml/badge.svg)](https://github.com/aurosk-star/starpay/actions/workflows/security.yml)
[![Docs](https://img.shields.io/badge/docs-online-brightgreen)](https://aurosk-star.github.io/starpay/)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

统一支付网关，提供接入应用管理、支付订单、收银台、支付通道适配、通道路由、平台异步通知入口、业务 Webhook 投递和后台管理控制台。

在线中转服务：[aurosk.com](https://aurosk.com)

> [!WARNING]
> 项目处于 pre-1.0 阶段，接口和部署方式可能发生不兼容调整。支付系统上线前必须结合自身业务、监管要求和威胁模型完成独立安全评审；请勿把本项目的扫描结果视为生产安全保证。

## 功能概览

- 接入应用：自动生成 App ID，应用密钥只展示一次，支持业务通知地址、默认支付返回地址、IP 白名单、启停和密钥重置。
- 支付订单：支持后台创建/维护订单，也支持开放 API 由业务系统创建、查询和关闭订单。
- 收银台：提供订单详情、可用支付方式列表、发起支付、PayPal 返回处理和支付结果页。
- 支付通道：支持支付宝、微信支付、PayPal 通道账号配置，敏感配置脱敏展示。
- 支付模式：支付宝支持 `page`、`wap`、`qr`；微信支持 `native`、`h5`；PayPal 使用 `checkout`。
- 通道路由：按应用范围、币种、金额、终端、支付方式、支付模式和目标通道账号配置命中规则。
- 回调入口：支付平台异步通知路径由网关固定提供，默认 `/v1/channel/notify`。
- Webhook：支付成功、订单过期等事件会投递到应用配置的业务通知地址，支持查看详情和手动重试。
- 管理后台：React 控制台包含总览、应用、订单、Webhook、支付通道、通道路由、网关配置和用户管理。
- 认证权限：管理员登录、首个超级管理员初始化、JWT + Refresh Cookie、Casbin RBAC。

## 技术栈

- Go 1.26.11 + Gin：HTTP API
- Ent：数据库模型和查询
- PostgreSQL：主数据存储
- Redis：缓存、队列和异步协调
- Casbin：后台 RBAC
- Bun 1.4.5 + React + Rsbuild + TanStack Router：管理后台和收银台前端
- shadcn/ui + Tailwind CSS：前端组件和样式
- 基于 [shadcn-admin](https://github.com/satnaing/shadcn-admin) 的独立管理后台（MIT，归属与许可文本见 [`web-admin/THIRD_PARTY_NOTICES.md`](web-admin/THIRD_PARTY_NOTICES.md)）
- Docker Compose：本地依赖和容器化运行

## 项目结构

- `cmd/server/`：后端入口
- `internal/domain/`：业务域模块
  - `apps/`：接入应用和应用密钥
  - `channels/`：支付通道账号
  - `configs/`：网关配置和公开站点配置
  - `monitoring/`：运行概览
  - `orders/`：订单、开放 API、收银台
  - `payments/`：支付服务、通知处理、通道 provider
  - `routing/`：通道路由规则
  - `users/`：管理员、角色、登录认证
  - `webhooks/`：业务 Webhook 投递和重试
- `internal/platform/`：配置、数据库、Redis、HTTP、认证、RBAC 等基础设施
- `ent/schema/`：Ent schema
- `ent/`：Ent 生成代码
- `web-admin/`：基于 shadcn-admin 的新 React 管理后台（生产镜像默认使用）
- `web/`：旧版 React 管理后台和收银台，作为迁移期间的回退版本
- `docs/`：VitePress 中英双语文档站源码（接入、契约、部署），构建后发布到 GitHub Pages

每个业务域按 `handler/`、`router/`、`service/`、`repository/`、`test/` 分层组织。

## 五分钟启动

需要 Go 1.26.11、Bun 1.4.5、Docker 和 Docker Compose v2。

准备环境文件：

```bash
cp .env.example .env
```

启动 PostgreSQL 和 Redis：

```bash
make db-up
```

启动后端：

```bash
make dev
```

健康检查：

```bash
curl http://localhost:8080/healthz
```

启动前端：

```bash
cd web
bun install --frozen-lockfile
bun run dev
```

也可以通过 Makefile：

```bash
make web-dev
```

提交变更前运行完整本地门禁：

```bash
make verify
```

## 常用命令

```bash
make test          # go test ./...
make ent-up        # 重新生成 Ent 代码
make tidy          # go mod tidy
make db-up         # 启动 PostgreSQL 和 Redis
make db-down       # 停止 Docker Compose 服务
make compose-up    # 构建并启动完整容器服务
make compose-logs  # 查看 api 日志
make web-build     # 构建管理后台（web-admin）
make web-typecheck # 管理后台 TypeScript 类型检查
make web-legacy-build    # 构建旧版前端（web）
make web-legacy-typecheck # 旧版前端 TypeScript 类型检查
```

后端代码变更后，应构建最新二进制并重启正在运行的后端，避免旧进程继续提供服务。

## API 入口

所有 API 响应使用统一结构：

```json
{
  "code": "ok",
  "message": "ok",
  "data": {},
  "error": null
}
```

失败响应同样保留该信封，`data` 为 `null`，`error.details` 为结构化对象：

```json
{
  "code": "INVALID_AMOUNT",
  "message": "amount must be a positive integer in minor units",
  "data": null,
  "error": {
    "code": "INVALID_AMOUNT",
    "message": "amount must be a positive integer in minor units",
    "details": {
      "field": "amount"
    }
  }
}
```

开放 API 和收银台支付入口使用稳定大写错误码，例如 `INVALID_SIGNATURE`、`TIMESTAMP_EXPIRED`、`APP_DISABLED`、`INVALID_AMOUNT`、`CURRENCY_NOT_SUPPORTED`、`ORDER_NOT_FOUND`、`ORDER_STATUS_NOT_ALLOWED`、`IDEMPOTENCY_CONFLICT`、`CHANNEL_UNAVAILABLE`、`CHANNEL_RESPONSE_ERROR`。业务系统应优先按 `error.code` 做判断，不依赖 `message`。

开放 API 已启用应用级安全控制：签名鉴权、5 分钟时间窗口、`request_id`/`nonce` Redis 去重、IP 白名单、按 `app_id + method + route` 的限流。业务 Webhook 使用 `X-Pay-Gateway-Timestamp` 和 `X-Pay-Gateway-Signature` 签名，业务方应使用 `app_secret` 验签。

应用密钥由网关生成，只在创建和重置时展示一次。V1 重置密钥会立即使旧密钥失效，业务方应在维护窗口内完成配置更新和 `/v1/open/ping` 验证。

主要入口：

- `GET /healthz`：健康检查
- `GET /v1/ping`：基础连通性检查
- `POST /v1/admin/setup`：初始化超级管理员
- `POST /v1/admin/auth/login`：管理员登录
- `POST /v1/admin/auth/refresh`：刷新访问令牌
- `GET /v1/admin/auth/me`：当前管理员
- `GET /v1/admin/monitoring/overview`：运行概览
- `GET|POST|PUT /v1/admin/apps`：接入应用管理
- `GET|POST|PUT /v1/admin/channels`：支付通道账号管理
- `GET|POST|PUT /v1/admin/routing-rules`：通道路由规则管理
- `GET|PUT /v1/admin/config/gateway`：网关配置
- `GET /v1/public/site-config`：前端公开站点配置
- `GET|POST|PUT /v1/admin/orders`：后台订单管理
- `GET /v1/admin/webhook-deliveries`：Webhook 投递记录
- `POST /v1/open/orders`：业务系统创建订单
- `GET /v1/open/orders/:gateway_order_no`：业务系统查询订单
- `POST /v1/open/orders/:gateway_order_no/close`：业务系统关闭订单
- `GET /v1/checkout/orders/:gateway_order_no`：收银台订单详情
- `GET /v1/checkout/orders/:gateway_order_no/methods`：收银台可用支付方式
- `POST /v1/checkout/orders/:gateway_order_no/pay`：收银台发起支付
- `GET /v1/checkout/paypal/return`：PayPal 返回处理
- `POST /v1/channel/notify`：支付平台统一异步通知入口

开放 API 使用应用签名认证；后台 API 使用管理员访问令牌和 RBAC。

## 支付通道

### 支付宝

- `page`：电脑网站支付，默认 `product_code=FAST_INSTANT_TRADE_PAY`
- `wap`：手机网站支付，默认 `product_code=QUICK_WAP_WAY`
- `qr`：扫码预创建，不传 `product_code`
- 支持配置 `enable_page_pay`、`enable_wap_pay`、`enable_qr_pay`
- 支持沙箱和正式环境

### 微信支付

- `native`：桌面/扫码模式
- `h5`：移动端 H5 模式
- 支持配置 `enable_native_pay`、`enable_h5_pay`

### PayPal

- `checkout`：创建 PayPal Order 并返回 approval URL
- 支持返回 URL 拼接网关支付结果页
- 支持 capture 后更新订单状态

## 通道路由

路由规则用于决定收银台展示和发起支付时应命中的通道账号。匹配条件包括：

- 应用范围：全部应用或指定 App ID
- 支付方式：支付宝、微信支付、PayPal
- 支付模式：如 `page`、`wap`、`qr`、`native`、`h5`、`checkout`
- 币种：为空表示不限
- 金额区间：金额使用最小货币单位
- 终端：任意、桌面端、移动端、微信浏览器
- 目标通道账号：支持优先级、权重和启停

规则按优先级从高到低匹配；未配置规则时，收银台会回退到可用通道账号。

## 网关配置

网关配置包含：

- 站点名称
- 网关公网地址
- 默认币种
- 默认语言
- Request ID 开关
- 维护模式
- 扩展 JSON

支付平台异步通知路径固定为 `/v1/channel/notify`，前端只展示可复制的完整通知 URL，保存配置时不会修改该路径。

## 前端

管理后台位于 `web-admin/`，收银台和旧版回退前端位于 `web/`，包含：

- 管理后台：应用、订单、Webhook、通道、路由、配置、用户
- 收银台：订单展示、支付方式选择、支付发起、结果页
- i18n：管理后台翻译文件位于 `web-admin/src/i18n/locales/`，收银台翻译文件位于 `web/src/i18n/locales/`

新文本应同时写入对应的 `zh-CN.json` 和 `en.json`。

默认命令（`make web-dev`、`make web-build`、`make web-typecheck`）作用于 `web-admin/`；需要调试旧版前端时使用 `make web-legacy-dev`、`make web-legacy-build`、`make web-legacy-typecheck`。

## 配置

关键环境变量见 `.env.example`：

- `HTTP_ADDR`
- `DB_DRIVER`
- `DB_HOST` / `DB_PORT` / `DB_NAME` / `DB_USER` / `DB_PASSWORD`
- `DATABASE_URL`
- `REDIS_ADDR`
- `JWT_SECRET`
- `ACCESS_TOKEN_TTL`
- `REFRESH_TOKEN_TTL`
- `APP_SECRET_ENCRYPTION_KEY`
- `ORDER_DEFAULT_TTL`
- `ORDER_EXPIRE_SCAN_INTERVAL`
- `ORDER_EXPIRE_SCAN_LIMIT`
- `ORDER_EXPIRE_WORKER_CONCURRENCY`

生产环境必须替换 `JWT_SECRET` 和 `APP_SECRET_ENCRYPTION_KEY`，并妥善保管支付通道密钥、证书和应用密钥。

## 安全

不要在公开 Issue 或 PR 中提交未修复漏洞、真实凭据或支付数据。请按照 [SECURITY.md](SECURITY.md) 使用 GitHub Private Vulnerability Reporting 私密报告。

生产部署前请至少完成：

- 独立代码、架构和配置安全评审；
- `make verify`、容器构建和镜像漏洞扫描；
- 密钥管理、备份恢复、网络隔离和最小权限检查；
- 支付通道沙箱与故障恢复演练。

## 测试

后端：

```bash
make test
```

前端类型检查与构建（默认作用于 `web-admin/`）：

```bash
make web-typecheck
make web-build
```

旧版前端与 `web` 单元测试：

```bash
make web-legacy-typecheck
make web-legacy-build
make web-test
```

重点覆盖范围包括：应用密钥、订单幂等、签名认证、支付通道回调、Webhook 重试、通道路由、货币限制和收银台支付模式选择。

界面变更还应运行 `make web-dev`，人工检查管理后台、收银台以及按 `d` 键进行的深浅色切换。

## 近期变更

### 管理后台迁移到 `web-admin/`

- 新增独立的 shadcn-admin 风格管理后台；生产镜像和默认的 `make web-dev`、`make web-build`、`make web-typecheck` 均以 `web-admin/` 为目标
- 旧版前端保留在 `web/`（收银台 + 迁移期回退版本），通过 `make web-legacy-dev`、`make web-legacy-build`、`make web-legacy-typecheck` 使用
- `Dockerfile` 改为构建 `web-admin/dist` 并内嵌进 Go 二进制；`.dockerignore`、`.gitignore` 与镜像发布触发路径同步更新
- 新增 `web-admin` CI job：`bun install --frozen-lockfile`、`bun run typecheck`、`bun run build`、`bun audit`

### 依赖与安全基线

- Go 工具链升级到 `1.26.11`，`golang.org/x/net`、`golang.org/x/crypto` 等依赖同步升级
- 容器基础镜像更新为 `golang:1.26.11-alpine3.23` 与 `alpine:3.24.4`
- 前端升级 axios、postcss、zod、`@tanstack/router-plugin`，并通过 `overrides` 收敛 seroval、browserslist、source-map-js 等传递依赖
- `govulncheck`、`bun audit` 与镜像 Trivy HIGH/CRITICAL 扫描均无未修复告警
- `frontend` CI 的单元测试改为 `bun test test/*.test.mts`，与本地 `make web-test` 保持一致

### 公共契约收口（v0.4.0）

- `/v1/test/webhook/*` 仅在非 `production` 环境注册；收银台支付响应不再返回渠道原始数据
- 管理端错误码集中到 `httpx/admin_codes.go`；开放 API 限流增加 `X-RateLimit-*` 与 `Retry-After`
- Webhook 重试延迟表与 3 次投递上限对齐；SDK 最低 Go 版本对齐主仓
- `/v1/open/ping` 字段与 SDK 发布策略写入契约文档

### 中英双语文档站

- 基于 VitePress + shadcn 风格主题，提供接入、契约、部署三份文档的中英文版本
- 推送 main 自动构建并部署到 <https://aurosk-star.github.io/starpay/>；PR 只做构建与死链校验
- 本地预览：`cd docs && bun install && bun run dev`

### CI 精简

- 文档站构建并入 `CI`（`docs` + `deploy-docs`），PR 上只构建、main 上部署
- `Publish container image` 移除 PR 触发，避免每个 PR 重复多平台构建
- Security 的镜像 job 更名为 `image-scan`，与发布流水线区分

### 测试现状

- `web-admin` 的自动化测试暂未纳入 CI，CI 门禁为 typecheck、build 和依赖审计
- `web-admin/src/**/*.test.tsx` 为 shadcn-admin 模板自带的 vitest 浏览器测试，相关依赖尚未引入，默认不执行
- `web-admin/test/` 使用 `bun:test`：`auth-store.test.mts` 可直接运行，`api.test.mts` 需要浏览器 `window` 环境，待补齐测试环境后再纳入 CI

## 发布

- 推送 `v*.*.*` tag 会触发 `Release` workflow，按 `CHANGELOG.md` 中对应版本段落生成 GitHub Release（缺少该段落时回退为自动生成的说明），同时触发多平台镜像发布
- 可手动运行 `Release` workflow 并保持 `dry_run=true` 预演发布说明，不会创建 Release
- 推送 main 时 CI 的 `docs` job 会构建文档站并由 `deploy-docs` 部署到 GitHub Pages；PR 只做构建校验
- `Publish container image` 只在 main 与 `v*.*.*` tag 上运行，PR 的镜像构建与扫描由 Security 的 `image-scan` 负责

## 文档

在线文档（中英双语）：<https://aurosk-star.github.io/starpay/>

- [支付网关接入文档](docs/PAYMENT_GATEWAY_INTEGRATION.md)：接入流程、接口示例、Webhook 与验收清单
- [公共 API 与 SDK 契约](docs/PUBLIC_CONTRACT.md)：对外契约清单、稳定性分级与版本策略
- [生产部署](docs/PRODUCTION_DEPLOYMENT.md)：部署脚本、备份恢复与运维检查

## 开源协作

- 许可证：[Apache License 2.0](LICENSE)
- 贡献：[CONTRIBUTING.md](CONTRIBUTING.md)
- 行为准则：[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- 安全政策：[SECURITY.md](SECURITY.md)
- 变更记录：[CHANGELOG.md](CHANGELOG.md)
- Go SDK：独立使用 [MIT License](sdk/go/LICENSE)
