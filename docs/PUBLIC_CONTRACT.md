# 公共 API 与 SDK 契约（v1.0 冻结清单）

本文梳理对外承诺的契约面、当前实现细节，以及升到 `v1.0.0` 前需要收口的差异。
使用方式与示例见 [PAYMENT_GATEWAY_INTEGRATION.md](PAYMENT_GATEWAY_INTEGRATION.md)，本文只描述"什么是契约、是否稳定"。

## 1. 契约面与稳定性分级

| 契约面 | 入口 | 使用方 | 1.0 目标 |
| --- | --- | --- | --- |
| 开放 API | `/v1/open/*` | 商户服务端 | **Stable** |
| 业务 Webhook | 商户回调地址（出站） | 商户服务端 | **Stable** |
| Go SDK | `github.com/zmoyi/starpay-go` | 商户服务端 | **Stable** |
| 部署配置 | 环境变量 / 镜像 / Compose | 部署方 | **Stable**（见第 8 节列出的变量） |
| 收银台 API | `/v1/checkout/*`、`/v1/public/site-config` | 同仓收银台前端 | Internal |
| 管理后台 API | `/v1/admin/*` | 同仓 `web-admin` | Internal |
| 通道回调 | `/v1/channel/notify` | 支付宝/微信/PayPal | Internal（按渠道适配） |
| 测试接收端 | `/v1/test/webhook/*` | 仅开发/联调 | 非契约（`APP_ENV=production` 不注册） |

约定：

- **Stable** 指 1.0 起遵循语义化版本，破坏性变更必须走主版本号并提供弃用期。
- **Internal** 指同仓前端使用的接口，可随前端同步调整，但修改时仍需同步文档与前端。
- 单号、错误信息文案、`details` 的具体键、日志格式都不属于稳定契约。

## 2. 通用约定

### 2.1 响应封套

所有 JSON 接口统一返回：

```json
{ "code": "ok", "message": "ok", "data": {}, "error": null }
```

失败时：

```json
{
  "code": "ORDER_NOT_FOUND",
  "message": "payment order not found",
  "data": null,
  "error": {
    "code": "ORDER_NOT_FOUND",
    "message": "payment order not found",
    "details": { "gateway_order_no": "pay_20260101_xxx" }
  }
}
```

- 成功码在线上是 `"ok"`（小写）；SDK 常量是 `CodeOK = "OK"`，比较时忽略大小写。
- `error` 为 `null` 表示成功；失败时 `error.code` 与顶层 `code` 相同。
- `error.details` 始终是对象，可能为空对象。

### 2.2 金额、币种、时间

- 金额：**整数**，最小货币单位（CNY 分、USD 分、JPY 元）。
- 币种：ISO 4217 大写代码。渠道约束（`internal/domain/payments/service`）：

| 渠道 | 支持币种 |
| --- | --- |
| `alipay`、`wechat` | `CNY` |
| `paypal` | `USD`、`EUR`、`HKD`、`JPY`、`GBP` |

- 时间：JSON 中为 RFC3339 字符串（可直接映射到 `*time.Time`）。
- 单号：网关生成 `pay_YYYYMMDD_<base32>` / `rf_YYYYMMDD_<base32>`，**格式不承诺**，调用方只能当作不透明字符串透传。

### 2.3 分页（仅管理端）

查询参数 `page`（默认 1）、`page_size`（默认 20）；响应 `data` 为
`{ "items": [], "total": 0, "page": 1, "page_size": 20 }`。

## 3. 开放 API（Stable）

### 3.1 鉴权签名

所有请求必须在 query 中携带：`app_id`、`request_id`、`nonce`、`timestamp`、`sign`。

1. 取全部 query 参数（`application/x-www-form-urlencoded` / `multipart` 表单字段也参与），排除 `sign`。
2. key 字典序升序，同名多值内部升序，拼成 `k1=v1&k2=v2` 作为待签串。
3. `sign = hex(HMAC-SHA256(app_secret, 待签串))`，小写十六进制。

约束：

- 时间窗：`timestamp` 与服务器时间偏差超过 **5 分钟**拒绝（支持 Unix 秒或 RFC3339）。
- 重放：`request_id` 与 `nonce` 各在 Redis 中 `SETNX` 记录 5 分钟，重复即 `REPLAYED_REQUEST`。
- IP 白名单：应用配置了 `allowed_ips` 时按 CIDR/IP 校验。
- 应用被禁用 → `403 APP_DISABLED`；密钥需重置 → `401 INVALID_SIGNATURE`。

### 3.2 路由

| 方法 | 路径 | 成功状态 | 说明 |
| --- | --- | --- | --- |
| POST | `/v1/open/orders` | 201 | 创建订单，幂等 |
| GET | `/v1/open/orders/:gateway_order_no` | 200 | 按网关单号查询 |
| GET | `/v1/open/orders/by-merchant/:merchant_order_no` | 200 | 按商户单号查询（应用内唯一） |
| POST | `/v1/open/orders/:gateway_order_no/close` | 200 | 关闭未支付订单 |
| POST | `/v1/open/refunds` | 201 | 创建退款，幂等 |
| GET | `/v1/open/refunds/:refund_no` | 200 | 按退款单号查询 |
| GET | `/v1/open/refunds/by-merchant/:merchant_refund_no` | 200 | 按商户退款单号查询 |
| GET | `/v1/open/ping` | 200 | 连通性检查，返回 `message`、`app_id`、`request_id` |

### 3.2.1 限流响应头

每次开放 API 响应都会带 `X-RateLimit-Limit`、`X-RateLimit-Remaining`、`X-RateLimit-Reset`（Unix 秒，上界）；命中 429 时额外返回 `Retry-After`（秒）。由于计数窗口按请求滑动刷新，`Reset` 是上界而非精确值。

### 3.3 数据模型

订单字段（[sdk/go/types.go](https://github.com/aurosk-star/starpay/blob/main/sdk/go/types.go) 同步维护）：
`gateway_order_no`、`merchant_order_no`、`business_type`、`subject`、`description`、`amount`、`currency`、
`settlement_amount`、`settlement_currency`、`channel`、`pay_method`、`provider_order_no`、`channel_trade_no`、
`return_url`、`status`、`expires_at`、`paid_at`、`failed_at`、`failure_reason`、`closed_at`、`metadata`、`created_at`、`updated_at`。

订单状态：`pending` → `paid` / `failed` / `closed`（终态不再变更）。

退款字段：`refund_no`、`gateway_order_no`、`merchant_order_no`、`merchant_refund_no`、`channel`、
`channel_trade_no`、`channel_refund_no`、`amount`、`currency`、`reason`、`status`、`failure_reason`、
`metadata`、`succeeded_at`、`failed_at`、`created_at`、`updated_at`。

退款状态：`pending` → `succeeded` / `failed`。

### 3.4 幂等

- 创建订单：`app + merchant_order_no` 唯一。重复请求返回 `created=false` 与原订单，不重复下单。
- 创建退款：`app + merchant_refund_no` 唯一，重复请求返回 `created=false` 与原退款。
- 同键但关键字段（金额、币种、商品等）不一致 → `IDEMPOTENCY_CONFLICT`。
- 创建订单响应的 `payment.pay_url` 携带收银台 token，可直接跳转。

### 3.5 错误码（对外承诺）

定义于 [internal/platform/httpx/errors.go](https://github.com/aurosk-star/starpay/blob/main/internal/platform/httpx/errors.go)，SDK 在 [sdk/go/errors.go](https://github.com/aurosk-star/starpay/blob/main/sdk/go/errors.go) 复刻：

| 错误码 | 典型 HTTP | 含义 |
| --- | --- | --- |
| `INVALID_REQUEST` | 400 | 请求体/参数不合法 |
| `MISSING_REQUIRED_FIELD` | 400 | 缺少必填字段 |
| `INVALID_AMOUNT` / `INVALID_CURRENCY` / `CURRENCY_NOT_SUPPORTED` | 400 | 金额或币种不合法/渠道不支持 |
| `INVALID_RETURN_URL` / `INVALID_METADATA` | 400 | 回跳地址或 metadata 不合法 |
| `INVALID_SIGNATURE` | 401 | 签名缺失或不匹配 |
| `TIMESTAMP_EXPIRED` | 401 | 时间戳超出窗口 |
| `REPLAYED_REQUEST` | 401 | `request_id` / `nonce` 重复 |
| `APP_NOT_FOUND` | 401 | 应用不存在 |
| `APP_DISABLED` / `IP_NOT_ALLOWED` | 403 | 应用停用或来源 IP 不在白名单 |
| `ORDER_NOT_FOUND` / `REFUND_NOT_FOUND` | 404 | 资源不存在或不属于该应用 |
| `ORDER_ALREADY_PAID` / `ORDER_EXPIRED` / `ORDER_STATUS_NOT_ALLOWED` | 409 | 订单状态不允许该操作 |
| `IDEMPOTENCY_CONFLICT` | 409 | 幂等键复用但参数不一致 |
| `REFUND_AMOUNT_EXCEEDS_PAID` / `REFUND_STATUS_NOT_ALLOWED` | 400/409 | 退款金额或状态不合法 |
| `CHANNEL_UNAVAILABLE` / `CHANNEL_TIMEOUT` | 503 | 渠道不可用或超时 |
| `CHANNEL_CONFIG_INVALID` / `CHANNEL_RESPONSE_ERROR` | 400/502 | 渠道配置或返回异常 |
| `RATE_LIMITED` | 429 | 触发开放 API 限流 |
| `INTERNAL_ERROR` / `SERVICE_UNAVAILABLE` | 500/503 | 网关内部错误 |

## 4. 业务 Webhook（Stable，出站）

请求头：

| 头 | 说明 |
| --- | --- |
| `X-Pay-Gateway-Event-Id` | 事件唯一 ID，去重键 |
| `X-Pay-Gateway-Event-Type` | 事件类型 |
| `X-Pay-Gateway-Delivery-No` | 投递编号，重试时保持不变 |
| `X-Pay-Gateway-Timestamp` | Unix 秒 |
| `X-Pay-Gateway-Signature` | `hex(HMAC-SHA256(app_secret, timestamp + "." + body))` |

校验要求：

- 建议时间窗 5 分钟（SDK 默认 `DefaultWebhookTolerance`）。
- 必须先验签，再以 `X-Pay-Gateway-Event-Id` 作为业务幂等键。将该事件的接收记录与业务变更放在同一个本地数据库事务中，提交后返回 2xx。重复收到已提交的事件时直接返回 2xx，不重复执行业务。
- `X-Pay-Gateway-Delivery-No` 用于排查一次逻辑事件的投递尝试，不能替代事件幂等键。网关重试可能发生在业务事务提交后、响应抵达网关前。
- 非 2xx 或网络错误触发重试，**最多 3 次自动投递**，间隔 10s、30s，之后标记 `failed` 并可在后台重送。重送沿用原事件 ID，商户仍需幂等处理。
- 后台人工重试仅适用于失败投递，必须记录操作人、原因和重试前响应。管理员显式重放已成功投递时使用 `POST /v1/admin/webhook-deliveries/:id/replay`，请求需提供 `operation_id` 和 `reason`，只开放给超级管理员。重放复用原 `event_id`、`delivery_no`、目标地址和事件内容，新增一条独立的重放结果记录，保留原成功凭证。相同 `operation_id` 的重试请求幂等，参数不同返回 409。再次发起重放时，超过一分钟且未记录结果的尝试会标记为 `unknown`。相同操作 ID 只返回历史结果，新操作 ID 才会重新发送。接收方仍应对同一 `event_id` 做幂等。

事件类型：

| 事件 | 触发 |
| --- | --- |
| `payment.succeeded` | 支付成功 |
| `payment.failed` | 支付失败 |
| `order.expired` | 订单超时关闭 |
| `order.closed` | 主动关闭（含 `close_source`） |
| `refund.succeeded` | 退款成功 |
| `refund.failed` | 退款失败 |

## 5. 收银台 API（Internal）

鉴权：`X-Checkout-Token` 请求头或 `?token=` 查询参数，token 由创建订单/后台预览生成。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/v1/checkout/orders/:gateway_order_no` | 收银台订单详情 `{title, order}` |
| GET | `/v1/checkout/orders/:gateway_order_no/methods` | 可用支付方式 `{locked, selected_method, methods[]}` |
| POST | `/v1/checkout/orders/:gateway_order_no/pay` | 发起支付 `{payment:{status, channel, pay_method, pay_url, qr_code, form_html}}` |
| GET | `/v1/checkout/paypal/return` | PayPal 回跳捕获并 302 到结果页 |
| GET | `/v1/public/site-config` | 公开站点配置（无鉴权） |

`methods[]` 元素：`pay_method`、`channel`、`channel_account_id`、`label`、`enabled`、`pay_mode`，命中路由时附 `rule_id`、`target_id`。

渠道原始返回（`PaymentResult.Raw`）仅用于内部对账快照，不对外序列化。

## 6. 管理后台 API（Internal）

- 认证：`Authorization: Bearer <access_token>`；令牌通过 `POST /v1/admin/auth/login` 获取，刷新走 HttpOnly Cookie（`REFRESH_COOKIE_NAME`）。
- 首次初始化：`POST /v1/admin/setup`，成功后再次调用返回 `setup_completed`。
- 资源：`apps`、`channels`、`routing-rules`、`config/gateway`、`orders`、`refunds`、`payment-reconciliations`、`webhook-deliveries`、`users`、`roles`、`monitoring/overview`。
- 错误码集中定义在 [internal/platform/httpx/admin_codes.go](https://github.com/aurosk-star/starpay/blob/main/internal/platform/httpx/admin_codes.go)，沿用现有小写命名（`invalid_request`、`order_not_found` 等），仅服务同仓 `web-admin`，不对外承诺。

## 7. Go SDK（Stable）

模块：`github.com/zmoyi/starpay-go`（`sdk/go`）。

```go
client, err := paygateway.NewClient(paygateway.Config{
    BaseURL:   "https://pay.example.com",
    AppID:     "app_xxx",
    AppSecret: "secret",
    Timeout:   10 * time.Second,
})
```

导出的稳定 API：

- 客户端：`NewClient`、`Config`、`Client`
- 订单：`CreateOrder`、`GetOrder`、`GetOrderByMerchant`、`CloseOrder`
- 退款：`CreateRefund`、`GetRefund`、`GetRefundByMerchant`
- 类型：`Response[T]`、`APIError`、`Order`、`Refund`、`CreateOrderRequest/Result`、`CreateRefundRequest/Result`
- 签名：`Sign`、`CanonicalSignString`
- Webhook：`ParseWebhookRequest`、`ParseWebhookRequestWithOptions`、`VerifyWebhookSignature`、`VerifyWebhookSignatureWithOptions`、`ParseWebhookEvent`、`WebhookEvent`、`WebhookVerificationOptions`、`DefaultWebhookTolerance`
- 错误码常量：`Code*`

SDK 行为承诺：非 2xx、`error != nil` 或 `code` 非 `ok` 时返回 `*APIError`；响应无法解析为封套时返回 `INVALID_RESPONSE` 并保留 `ResponseBody`（截断 4KB）。

版本与发布：

- 最低 Go 版本与主仓一致（`go 1.26.0`，toolchain `go1.26.12`）。
- SDK 以独立仓库 `github.com/zmoyi/starpay-go` 发布，使用 `vX.Y.Z` tag；主仓 tag 与 SDK tag 相互独立。
- 主仓 `sdk/go` 是 SDK 源码的唯一来源，发布时需要同步到该仓库。

## 8. 配置契约（Stable）

必需（生产必须显式设置）：`JWT_SECRET`、`APP_SECRET_ENCRYPTION_KEY`、数据库连接（`DATABASE_URL` 或 `DB_*`）、`REDIS_ADDR`。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `APP_NAME` | `payment-gateway` | 应用名 |
| `APP_ENV` | `local` | `production` 时启用密钥校验 |
| `HTTP_ADDR` | `:8080` | 监听地址 |
| `DB_DRIVER` | `postgres` | `postgres` / `mysql`（MySQL 迁移兼容性待验证） |
| `DATABASE_URL` | 空 | 优先于拆分的 `DB_*` |
| `DB_HOST` / `DB_PORT` / `DB_NAME` / `DB_USER` / `DB_PASSWORD` / `DB_SSLMODE` | `localhost` / `5432` / `payment_gateway` / `payment` / `payment` / `disable` | 拆分连接配置 |
| `REDIS_ADDR` | `localhost:6379` | Redis 地址 |
| `REDIS_PASSWORD` | 空 | Redis 密码 |
| `JWT_SECRET` | 开发默认值 | 生产禁用默认值 |
| `ACCESS_TOKEN_TTL` | `12h` | 管理端访问令牌 |
| `REFRESH_TOKEN_TTL` | `168h` | 刷新令牌 |
| `REFRESH_COOKIE_NAME` | `pg_refresh_token` | 刷新 Cookie 名 |
| `REFRESH_COOKIE_SECURE` | `false` | 生产应为 `true` |
| `REFRESH_COOKIE_SAME_SITE` | `lax` | Cookie SameSite |
| `APP_SECRET_ENCRYPTION_KEY` | 开发默认值 | 16/24/32 字节，生产必换 |
| `ORDER_DEFAULT_TTL` | `15m` | 订单默认有效期（首次写入网关配置后以配置为准） |
| `ORDER_EXPIRE_SCAN_INTERVAL` | `30s` | 过期扫描间隔 |
| `ORDER_EXPIRE_SCAN_LIMIT` | `100` | 单次扫描上限 |
| `ORDER_EXPIRE_WORKER_CONCURRENCY` | `2` | 过期队列消费者数（重启生效） |
| `OPEN_API_RATE_LIMIT_ENABLED` | `true` | 开放 API 限流开关（首次写入网关配置） |
| `OPEN_API_RATE_LIMIT` | `120` | 窗口内配额 |
| `OPEN_API_RATE_LIMIT_WINDOW` | `1m` | 限流窗口 |

生产校验（`APP_ENV=production`）：拒绝开发默认的 `JWT_SECRET`、`APP_SECRET_ENCRYPTION_KEY`，以及任何包含 `CHANGE_ME` 的值。

部署契约：容器监听 `8080`，健康检查 `GET /healthz`；前端静态资源内嵌在二进制中。

## 9. v1.0 收口状态

本轮已完成的收口项：

1. **测试接收端**：`/v1/test/webhook/*` 只在非 `production` 环境注册（`testRoutesEnabled`），并有单元测试覆盖。
2. **收银台原始数据**：`PaymentResult.Raw` 改为 `json:"-"`，内部对账快照保留，浏览器不再收到渠道原始返回。
3. **管理端错误码**：集中到 [internal/platform/httpx/admin_codes.go](https://github.com/aurosk-star/starpay/blob/main/internal/platform/httpx/admin_codes.go)，95 处调用点统一改用常量；文档声明仅开放 API/Webhook 错误码对外稳定。
4. **限流响应头**：新增 `X-RateLimit-Limit`、`X-RateLimit-Remaining`、`X-RateLimit-Reset` 与 429 的 `Retry-After`。
5. **Webhook 重试表**：与 `maxDeliveryAttempts = 3` 对齐，只保留 10s、30s 两档延迟。
6. **SDK Go 版本**：`sdk/go/go.mod` 提升到 `go 1.26.0` + `toolchain go1.26.11`，与主仓一致。
7. **`/v1/open/ping` 字段**：`message`、`app_id`、`request_id` 已写入接入文档与本文。

仍需人工推进：

- **SDK 发布同步**：SDK 以 `github.com/zmoyi/starpay-go` 独立仓库发布，主仓 tag 时需同步 `sdk/go`（当前为手动流程，若要自动化需配置对应的仓库凭据）。
- **OpenAPI 描述文件**（可选）：生成 `openapi.yaml` 并在 CI 校验，可进一步固化契约。

## 10. 契约测试与变更流程建议

- **契约测试**：在 `sdk/go` 增加"路由与模型对照"测试（用 `httptest` 或共享 JSON 样例），确保 SDK 序列化字段与后端 `serializeOrder` / `serializeRefund` 一致；对错误码常量做对照，防止两侧漂移。
- **OpenAPI 描述文件**：如要 1.0 承诺稳定，建议生成 `openapi.yaml` 并以 CI 校验路由与文档一致。
- **弃用流程**：破坏性变更先在小版本加弃用告警，至少保留 1 个 minor 周期，再于下个主版本移除。
- **发布**：`v1.0.0` 前完成第 9 节"仍需人工推进"项。
