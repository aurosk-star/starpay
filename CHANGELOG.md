# Changelog

本项目的所有重要变更都会记录在此文件中。

格式基于 [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)，版本遵循 [Semantic Versioning](https://semver.org/spec/v2.0.0.html)。

## [Unreleased]

## [0.5.1] - 2026-12-11

### Changed

- 管理后台采用 shadcn/ui 的 Rhea 风格和 Mist 配色。
- 更新 Starpay 品牌标识与 README。

### Removed

- 移除旧版后台 `web/` 及其开发入口；管理后台与收银台统一由 `web-admin/` 提供。

### Security

- 将 Go 工具链升级到 1.26.12，`golang.org/x/net` 升级到 0.64.0，修复发布前安全扫描发现的问题。

## [0.5.0] - 2026-12-10

### Added

- 支付补偿新增关单后核查和支付差异工作台，记录渠道扣款证据、人工处置与结案过程。
- 支持导入微信支付官方交易账单 CSV，核对账单覆盖日期、订单金额和申请退款金额。
- Webhook 新增历史缺失通知核查、失败投递重试记录和已成功投递的授权重放。
- 管理后台新增报表和通知页签，并完善支付补偿导航、通道选择和账单日期选择。

### Changed

- 支付和退款的终态与对应 Webhook 事件在同一数据库事务中写入。投递使用数据库租约防止并发领取。
- Webhook 重试和重放保留原事件 ID 与投递编号。商户验签后应以事件 ID 幂等处理。
- 升级前暂停旧版 Webhook 消费者，避免新旧消费者同时处理同一批记录。上线步骤见 [支付异常恢复实施计划](./docs/superpowers/plans/2026-12-09-payment-recovery.md#上线与回退)。

## [0.4.1] - 2026-12-09

### Changed

- 精简 CI：文档站构建并入 `CI`（`docs` / `deploy-docs`），`Publish container image` 移除 PR 触发，Security 镜像 job 更名为 `image-scan`。
- 升级 github-actions 组：`setup-node` 7.2.0、`configure-pages` 6.0.0、`upload-pages-artifact` 5.0.0、`deploy-pages` 5.0.1。
- 升级 Go 依赖：`go-sql-driver/mysql` 1.11.0、`golang-jwt/jwt/v5` 5.4.0、`redis/go-redis/v9` 9.24.1、`golang.org/x/crypto` 0.60.0、`golang.org/x/net` 0.63.0。

### Security

- 运行镜像构建时执行 `apk upgrade --no-cache`，修复 Trivy 报告的 busybox `CVE-2026-140044`（HIGH），并保持 Alpine 3.24 补丁级更新（openssl、busybox 等）。

## [0.4.0] - 2026-12-02

### Added

- 新增 VitePress 中英双语文档站（接入、契约、部署），采用 shadcn 风格主题，通过 GitHub Pages 自动发布：<https://aurosk-star.github.io/starpay/>。
- README 增加在线文档入口、Docs 徽章和本地预览命令。
- 新增 `docs` CI job：PR 构建校验，main 推送自动部署。

### Changed

- 管理端错误码集中到 `httpx/admin_codes.go`，小写命名仅作为内部契约。
- 开放 API 限流增加 `X-RateLimit-Limit`、`X-RateLimit-Remaining`、`X-RateLimit-Reset` 与 `Retry-After` 响应头。
- Webhook 重试延迟表与最大投递次数（3 次）对齐。
- SDK 最低 Go 版本对齐主仓（`go 1.26.0` / `toolchain go1.26.11`）。
- 契约文档补齐 `/v1/open/ping` 字段与 SDK 发布策略。

### Security

- `/v1/test/webhook/*` 仅在非 `production` 环境注册。
- 收银台支付响应不再返回渠道原始数据（`PaymentResult.Raw`）。

## [0.3.1] - 2026-11-29

### Added

- 添加 tag 触发的自动发布 workflow，按 `CHANGELOG.md` 生成 GitHub Release。
- 添加公共 API 与 SDK 契约文档（`docs/PUBLIC_CONTRACT.md`）。

### Changed

- 将 Bun（Docker 构建镜像与 CI）统一升级到 1.4.5。
- 升级 `github.com/redis/go-redis/v9` 到 9.24.0（支持 Redis 8.12，新增实验性 MultiDB 客户端）。
- 升级 CodeQL Action 到 4.39.5（CodeQL bundle 2.27.6）与 `anchore/sbom-action` 到 0.24.4。

## [0.3.0] - 2026-11-24

### Added

- 新增基于 shadcn-admin 的独立管理后台 `web-admin/`，生产镜像与默认 `make web-*` 目标均切换至该前端。
- 新增 `web-admin` CI job：锁定依赖安装、TypeScript 类型检查、构建与依赖审计。

### Changed

- 旧版前端 `web/` 保留为收银台和迁移期回退版本，新增 `make web-legacy-*` 命令。
- 升级 Go 工具链至 1.26.11，并同步升级 `golang.org/x/net`、`golang.org/x/crypto` 等依赖。
- 容器基础镜像更新为 `golang:1.26.11-alpine3.23` 与 `alpine:3.24.4`。
- 前端升级 axios、postcss、zod、`@tanstack/router-plugin`，并通过 `overrides` 收敛传递依赖。
- `frontend` CI 单元测试改用 `bun test test/*.test.mts`，与本地 `make web-test` 保持一致。
- 更新 README、CONTRIBUTING 与生产部署文档，说明默认前端入口和本次变更。

### Security

- 修复 `govulncheck`、`bun audit` 与镜像 Trivy 扫描报告的高危问题，当前扫描无未修复告警。
- 合并 Dependabot 的 go-modules 与 github-actions 更新，关闭已被取代的前端依赖与镜像基础镜像 PR。

## [0.2.0] - 2026-08-15

### Added

- 添加 Apache License 2.0、NOTICE 和第三方软件声明。
- 添加 GitHub Actions CI、CodeQL、依赖审查、gitleaks、Trivy 和 SPDX SBOM 门禁。
- 添加 Dependabot、贡献指南、安全政策、行为准则以及结构化 PR/Issue 模板。

### Changed

- 升级到 Go 1.26.6，并升级已知漏洞相关 Go 依赖。
- 移除前端 `shadcn` CLI 依赖，固定安全的 Tailwind/PostCSS 版本并将所需 MIT 样式纳入源码。
- 固定容器构建镜像版本，使用精简的 Alpine Go builder，并统一公开仓库与 GHCR 地址。
- 清理本地 agent skills、私有仓库说明和个人镜像命名空间。

### Security

- 生产环境拒绝开发默认密钥和未替换的占位值。
- 后端 `govulncheck`、前端 `bun audit`、完整历史密钥扫描和镜像高危漏洞扫描成为发布门禁。

[Unreleased]: https://github.com/aurosk-star/starpay/commits/main
[0.5.1]: https://github.com/aurosk-star/starpay/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/aurosk-star/starpay/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/aurosk-star/starpay/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/aurosk-star/starpay/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/aurosk-star/starpay/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/aurosk-star/starpay/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/aurosk-star/starpay/releases/tag/v0.2.0
