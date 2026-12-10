<p align="center">
  <img src="docs/assets/starpay-logo.svg" alt="Starpay 标志" width="96" height="96">
</p>

<h1 align="center">Starpay</h1>

<p align="center"><strong>一个网关，接入多种支付</strong></p>

<p align="center">
  <a href="https://aurosk-star.github.io/starpay/">在线文档</a> ·
  <a href="docs/PAYMENT_GATEWAY_INTEGRATION.md">接入指南</a> ·
  <a href="docs/PRODUCTION_DEPLOYMENT.md">生产部署</a> ·
  <a href="https://github.com/aurosk-star/starpay/releases">版本发布</a>
</p>

<p align="center">
  <a href="https://github.com/aurosk-star/starpay/actions/workflows/ci.yml"><img src="https://github.com/aurosk-star/starpay/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/aurosk-star/starpay/actions/workflows/security.yml"><img src="https://github.com/aurosk-star/starpay/actions/workflows/security.yml/badge.svg" alt="Security"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue.svg" alt="Apache 2.0"></a>
</p>

Starpay 是一个可自托管的开源支付网关。业务系统通过统一 API 创建订单、查询支付状态和发起退款，把用户引导到统一收银台，并通过 Webhook 接收支付和退款事件。

> [!WARNING]
> 项目处于 pre-1.0 阶段，接口和部署方式可能发生不兼容调整。生产上线前应结合自身业务、监管要求和威胁模型完成独立安全评审。

## 核心能力

| 能力 | 说明 |
| --- | --- |
| 应用接入 | 为不同业务应用分配独立的 App ID 和密钥，支持签名鉴权、请求去重、限流和 IP 白名单 |
| 订单与退款 | 支持幂等下单、按网关或业务单号查询、关单，以及退款创建和查询 |
| 收银台与路由 | 提供统一收银台，可按应用、支付方式、币种、金额、终端等条件匹配通道账号 |
| 业务通知 | 支持签名 Webhook、失败重试、历史缺失通知核查和已成功投递的授权重放 |
| 管理后台 | 管理应用、订单、通道、路由和投递记录，支持 RBAC、支付差异处理和微信支付官方交易账单导入 |

### 支付通道

| 通道 | 支持的支付模式 |
| --- | --- |
| 支付宝 | 电脑网站 `page`、手机网站 `wap`、扫码 `qr` |
| 微信支付 | 扫码 `native`、移动端 `h5` |
| PayPal | `checkout`，支持授权跳转和扣款确认 |

币种限制、金额单位和接口稳定性见[公共 API 与 SDK 契约](docs/PUBLIC_CONTRACT.md)。

## 快速启动

本地体验需要 Docker 和 Docker Compose v2。在仓库根目录运行以下命令，启动网关、内嵌后台、PostgreSQL 和 Redis。

```bash
test -f .env || cp .env.example .env
make compose-up
```

网关启动后，可用 `curl -fsS http://localhost:8080/healthz` 检查服务，再打开 <http://localhost:8080/> 初始化首个超级管理员。修改了 `HTTP_PORT` 时，请使用对应端口。

自行部署时，按生产部署文档设置密钥、HTTPS、备份和升级流程。已有实例升级前，先查看对应版本的变更记录。[生产部署](docs/PRODUCTION_DEPLOYMENT.md) · [变更记录](CHANGELOG.md)

访问公司官网 [aurosk.com](https://aurosk.com)。

## 接入业务系统

1. 在后台配置支付通道和接入应用，保存 App ID 和创建时展示的应用密钥。
2. 从业务服务端调用签名开放 API 创建订单，把 `pay_url` 交给用户完成支付。
3. 接收并验证业务 Webhook，以事件 ID 幂等处理。可通过开放 API 主动查询订单状态。

开放 API 位于 `/v1/open/*`。业务 Webhook 由网关投递到应用配置的通知地址。支付平台的异步回调统一进入 `POST /v1/channel/notify`。

签名规则、完整接口、金额单位和错误码见[接入指南](docs/PAYMENT_GATEWAY_INTEGRATION.md)和[公共契约](docs/PUBLIC_CONTRACT.md)。Go 项目也可以使用 [Go SDK](sdk/go/README.md)。

## 本地开发

仓库使用 Go 1.26.11、Gin、Ent、PostgreSQL 和 Redis。前端使用 Bun 1.4.5、React、Rsbuild、TanStack Router 和 shadcn/ui。

使用 Docker Compose 启动数据库和缓存，再用 Go 运行 API。

```bash
test -f .env || cp .env.example .env
make db-up
make dev
```

在另一终端于仓库根目录安装管理后台依赖并启动 dev server。打开 Rsbuild 输出的本地地址。

```bash
(cd web-admin && bun install --frozen-lockfile)
make web-dev
```

| 路径 | 内容 |
| --- | --- |
| `cmd/server/` | 后端入口 |
| `internal/domain/` | 支付、应用、订单、退款、通道、路由、Webhook 等业务模块 |
| `internal/platform/` | 配置、数据库、缓存、HTTP、认证和 RBAC 等共享基础设施 |
| `ent/schema/` | Ent schema，生成代码位于 `ent/` |
| `web-admin/` | 管理后台与收银台，生产镜像内嵌此版本 |
| `web/` | 旧版管理后台与收银台，可用 `make web-legacy-dev` 调试 |
| `sdk/go/` | Go SDK |
| `docs/` | 中英双语文档站与项目文档 |

常用验证命令包括 `make test`（后端和 Go SDK）、`make web-typecheck`（管理后台类型检查）和 `make web-build`（管理后台构建）。提交前可运行 `make verify`。

## 开源协作

- 有关提交和测试流程，请参阅[贡献指南](CONTRIBUTING.md)和[行为准则](CODE_OF_CONDUCT.md)。
- 请通过安全政策所列的私密渠道报告漏洞。[安全政策](SECURITY.md)
- 主仓库使用 [Apache License 2.0](LICENSE)，Go SDK 使用 [MIT License](sdk/go/LICENSE)。管理后台的第三方许可见[第三方声明](web-admin/THIRD_PARTY_NOTICES.md)。
