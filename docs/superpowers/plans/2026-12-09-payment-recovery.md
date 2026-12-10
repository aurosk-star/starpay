# 支付异常恢复实施计划

> 本计划供后续按任务实施。每项先补复现测试，再提交可独立验证的改动。

**目标**　渠道退款成功后能追踪商户通知，重复投递不会重复执行业务，本地关单后发生的渠道扣款能够主动发现、人工处置并复核。

**架构**　复用 PostgreSQL 中的 Webhook 事件与投递记录作为可靠投递来源，Redis Streams 负责调度。保留现有待支付查单流程，增设关单后核查与差异单。渠道账单按账户分批接入，用于发现本地查单无法覆盖的交易。

**技术栈**　Go、Gin、Ent、PostgreSQL、Redis Streams、Casbin、`web-admin` 和 Go SDK。

**实施状态（2026-12-10）**　`codex/payment-recovery` 已实现终态通知、Webhook 重试与重放、关单核查、已关单但扣款差异的处置，以及微信授权账单导入。微信支付 CSV 导入按[官方交易账单说明](https://pay.wechatpay.cn/doc/v3/merchant/4013071246)支持 `ALL`、`SUCCESS`、`REFUND` 格式，校验交易笔数与金额合计。退款按发起日期归属账期，以申请退款金额匹配本地退款；账单上尚未确认成功的退款进入人工复核，不作为退款成功凭证。支付宝和 PayPal 的账单自动拉取需取得账户权限和脱敏样本。其他差异类型当前可记录人工复核，独立结案和重新打开流程待补齐。

## 代码基线与优先级

| 优先级 | 当前行为 | 要修的缺口 |
| --- | --- | --- |
| P0 | `refunds/service/service.go` 的 `applyResult` 先更新退款，再记录事件。`ScanDue` 只扫描待处理退款 | 成功状态已提交但事件写入失败时，退款会脱离扫描范围。现有退款重试也能把终态重置为 `pending` |
| P0 | `webhooks/service/service.go` 的 `DeliverWebhook` 读取投递后直接发送，事件和投递各有数据库唯一约束 | 同一投递仍可被多个消费者同时发送。商户已处理但响应丢失时，也会收到合法重试 |
| P0 | `reconciliations/repository/repository.go` 只发现待支付订单。`reconciliations/service/service.go` 遇到本地终态会直接结案。已关单订单无法走正常 `MarkPaid` 路径 | 本地关单后发生扣款时，成功回调可能持续收到失败应答，缺失回调的交易也不会进入现有补偿 |
| P1 | 当前核查从本地订单出发 | 缺少可查询的本地标识、渠道账号失效、超出查单窗口的交易需要渠道账单或人工导入兜底 |

两个 P0 工作流可以分别验收。任务 1–2 解决通知持久化与投递，任务 3–4 解决关单差异的发现与处置。任务 5 用渠道账单扩展差异覆盖面。选择复用现有数据库事件和投递表，避免增加两套投递状态。仅扩大待支付扫描范围会混淆正常补偿与已关单交易的财务处置，因此关单核查单独调度，复用现有渠道查单能力。

## 全局约束

- 现有 `/v1` 商户接口、Webhook 事件类型和签名格式保持兼容。金额以整数最小货币单位存储和比对。
- 逻辑事件按现有 `(event_type, resource_type, resource_id)` 唯一约束写入。每个事件对应一条投递记录。自动重试和管理员重送复用同一 `event_id` 与 `delivery_no`，每次重新签名。
- Webhook 采用至少一次投递。商户验签后以 `event_id` 为去重键，将接收记录与业务变更原子提交，或先持久化接收记录与待处理任务，再返回 `2xx`。重复请求返回 `2xx`。接收记录保留期覆盖实际允许的重送窗口。
- 渠道调用放在数据库事务外。事务内只落本地状态、业务证据和事件。支付或退款结果不明确时优先查原操作，重试复用原渠道幂等标识。渠道查询和幂等保护能力不足时转人工。
- 应用未配置 `notify_url` 时仍保存事件，在后台标为未配置。历史补投若缺少可核验的原收件地址，由授权人员确认目标和补投范围。已投递成功记录继续保留成功凭证。

## 任务 1 · 终态与通知同事务，补齐历史缺失

涉及 `internal/domain/refunds/{service,repository}`、`internal/domain/orders/service/service.go`、`internal/domain/webhooks/{service,repository}`，以及三处对应的 `test/`。扫描接线在 `cmd/server/main.go`。

- [x] 在退款服务测试中注入事件或投递写入失败。断言渠道返回成功时，本地不会留下 `succeeded` 却缺少事件的记录。记录成功响应后模拟 Redis 不可用，断言退款、事件和待投递记录已提交，Redis 恢复后扫描可以补发。
- [x] 复用显式关单的做法，在 Ent 事务中用条件更新应用退款结果，再由 `WithTransactionalClient(tx.Client())` 写 `refund.succeeded` 或 `refund.failed`。生产接线校验 Webhook 服务已启用。提交后调用 `EnqueueEventDelivery`，入队错误走日志和待投递扫描。并发更新只接受合法迁移，保护 `succeeded`，保留原成功时间。按相同方式收拢 `orders.Service.MarkPaid` 首次转为 `paid` 与 `payment.succeeded` 的写入。覆盖 PostgreSQL 下的并发争抢和唯一冲突，按约束重新读取赢家记录或重试整个事务。
- [x] 将退款操作重试与通知重送分开。退款已成功时原退款重试入口返回冲突，后台引导到 Webhook。渠道调用超时或事务回滚后先按原退款号或已有渠道退款号查证。支付宝、微信支付沿用原外部退款标识。PayPal 只有在能确认原请求仍受渠道幂等保护时才允许复用原 `PayPal-Request-Id` 重试，超过有效期或无法查证时进入人工队列。回归测试覆盖并发退款处理、迟到失败结果和未知结果。
- [x] 增加按时间范围及主键分页的历史核查，分别列出「终态缺事件」「事件缺投递」「投递已失败」「应用无回调配置」。首批审计 `succeeded` 退款和 `paid` 订单，默认预演。实际补齐复用原资源身份和历史数据，保留原事件。已有成功投递跳过，失败投递走现有重送入口，缺失事件或投递经确认才进入发送队列。用重复执行、并发执行和跨页测试证明补齐可重入。

验收命令 `go test ./internal/domain/refunds/test ./internal/domain/orders/test ./internal/domain/webhooks/test -count=1`。

## 任务 2 · 投递抢占、商户去重与重送

涉及 `ent/schema/webhook_delivery.go`、`internal/domain/webhooks/{service,repository,handler}`、`internal/domain/webhooks/test/`、`web-admin/src/features/webhooks/`、`docs/PUBLIC_CONTRACT.md`、`docs/PAYMENT_GATEWAY_INTEGRATION.md` 和 `sdk/go/README.md`。

- [x] 用两个消费者与可阻塞的 `httptest` 接收端复现同一投递的并发发送。为 `pending` 且已到期记录增加数据库条件抢占，领取时生成有过期时间的令牌，HTTP 请求超时短于租约。记录结果必须匹配当前令牌。重复队列消息、已失败记录和旧令牌不能覆盖投递结果。扫描回收到期租约，恢复时保留投递身份。测试覆盖进程中断、迟到更新和重试时间限制。
- [x] 保留现行自动尝试上限，给失败记录提供原投递重送。重送记录操作人、原因及重送前的结果。已成功记录的再次发送仅作为明确授权的重放，保留原成功记录及事件标识。投递详情展示事件 ID、最后结果和操作记录。用测试模拟商户事务已提交、首次响应丢失、随后投递成功，断言收到同一事件 ID 且商户侧业务只执行一次。
- [x] 统一协议文档与 SDK 示例。`X-Pay-Gateway-Event-Id` 用于业务幂等，`X-Pay-Gateway-Delivery-No` 用于排障。写清验签、原子去重、确认后返回 `2xx`，以及通知可能乱序。商户对相互冲突的历史事件可按订单或退款查询接口确认当前状态。

验收命令 `go test ./internal/domain/webhooks/test -count=1`、`make sdk-test` 和 `make web-admin-test`。使用 PostgreSQL 验证并发领取，SQLite 测试覆盖普通流程。

## 任务 3 · 发现本地关单后的渠道扣款

涉及 `ent/schema/payment_order.go`、新增 `ent/schema/payment_close_check.go`、`ent/schema/payment_discrepancy.go`、`internal/domain/reconciliations/{service,repository,test}`、`internal/domain/orders/{service,repository,test}`、`internal/domain/payments/{handler,service,provider,test}` 和 `cmd/server/main.go`。

- [x] 建立独立关单核查任务，以 `payment_order_id` 唯一，保存下次核查时间、尝试次数和最后渠道结果。关单事务写待核查记录。覆盖管理员关单、商户关单、自动过期，以及渠道结果更新为关单的路径。对历史已关单订单按 `(closed_at,id)` 游标发现和续跑。按渠道、账号选择原交易标识，支付宝和微信可用网关单号查原交易，PayPal 依赖渠道订单号。缺失绑定或关键标识时登记覆盖缺口。
- [x] Redis 唤醒与 DB 定时扫描共同消费，按账户限速。灰度起始值为关单后 5 分钟、1 小时、24 小时各查询一次，近 30 天历史只读回扫。按渠道能力校准窗口。可核验的渠道关单结果允许结束核查，`pending`、查无交易、超时、限流和权限失效按原因重查或转人工。渠道停用时保持原账户归属，明确登记不可查原因。超过窗口仍无结论保留为待复核。
- [x] 已验签成功回调、主动查询及账单发现都复用差异登记。持久化 `closed_but_paid`，按 `(channel_account_id, channel_trade_no, kind)` 去重，缺少交易号时按核查任务保留待补证据。同一订单的多笔扣款分别记录。同一次观察保留来源、关单时间、渠道交易号、渠道支付时间（渠道有提供时）、订单状态、实收金额与币种、校验结果。按最新订单状态执行条件写入。如果正常支付更新输给关单，重新读取订单并登记差异。只有核验通过且证据已提交，才向对应渠道返回成功应答。标识、金额或币种不匹配时登记待人工，财务动作保持禁用。
- [x] 复现以下场景并断言差异记录和订单状态。`closed` 后收到成功回调，回调缺失但渠道已扣款，回调与扫描发现同一交易，正常支付先赢得状态更新，缺少 PayPal 标识，响应内容不匹配，以及渠道偶发超时。支付宝、微信、PayPal 分别用现有 adapter fixture 验证字段来源和映射，保留原始渠道状态以支持查询「已扣款后又退款」等历史情况。

验收命令 `go test ./internal/domain/reconciliations/test ./internal/domain/orders/test ./internal/domain/payments/... -count=1`。同一笔真实匹配扣款只形成一张差异单。正常待支付补偿继续通过原测试。

## 任务 4 · 差异处置、复核与操作记录

涉及 `ent/schema/payment_discrepancy.go`、新增 `ent/schema/payment_discrepancy_action.go`、`internal/domain/reconciliations/{service,repository,handler,router,test}`、`internal/platform/rbac/defaults.go` 和 `web-admin/src/features/reconciliations/`。

- [x] 在现有支付补偿中心增加差异列表和详情，展示本地订单、渠道证据、处理人、最后动作和 Webhook 状态。差异单支持 `open → processing → resolved`，证据不足可回到 `open`。使用独立处置权限、确认交互、带版本条件的写入和幂等操作 ID。追加操作记录，包含操作者、理由、时间、引用凭证和前后状态。只读角色不能处置。
- [x] 默认处置为人工复核。确认商户无需履约后，授权人员先在差异单认领退款处置并查询是否已有退款，再通过渠道退回。此路径保留本地关单状态。现有 Starpay 常规退款只接受已支付订单，由后台在差异单中登记并核验这笔渠道退款。若结果未知，核查原操作并补齐凭证后才能继续。若确认应履约，由授权人员以专用纠正操作校验最新证据、商户确认和无退款冲突，事务内以渠道确认的支付时间纠正订单并创建原身份的 `payment.succeeded` 事件，保留原关单记录。两条处置路径互斥。渠道操作结果未知期间锁定处置分支，同一差异单无法再次发起处置。
- [x] 退款处置以渠道确认已退款、凭证关联和商户通知确认作为结案条件。渠道外执行的退款需要后台记录商户确认，现有 `refund.succeeded` 只用于网关有对应退款资源的情形。确认履约路径以订单纠正、事件持久化及投递成功或商户人工确认作为结案条件。已在渠道退回、误报和证据不完整分别保留可核验原因。待处理、失败通知和长期未关闭的差异进入现有监控，按渠道账户汇总。
- [x] 覆盖缺少权限、重复操作、两人并发处置、退款与补记支付互斥、渠道复核超时、Webhook 未确认、证据不足拒绝结案。后台列表复用 Data Table，补齐中英文文案。

验收命令 `go test ./internal/domain/reconciliations/test ./internal/domain/orders/test ./internal/domain/refunds/test -count=1` 和 `make web-admin-test`。

## 任务 5 · 渠道账单兜底

涉及 `internal/domain/payments/provider/{alipay,wechat,paypal}`、`internal/domain/reconciliations/{service,repository,test}`，以及新增 `ent/schema/reconciliation_bill_import.go`。先接一个已确认账户、权限和样本齐全的渠道，其他渠道逐个验收。

- [x] 逐渠道核对账单或交易报表的获取权限、出账时区、金额口径、退款表示和缺账单告警。先实现经授权的只读导入，再根据账号权限接自动拉取。以渠道账号、账单日期和文件摘要追踪导入版本。用同一日重复导入、修订账单、部分失败续跑、大文件和跨日样本验证。
- [x] 从渠道侧按交易标识、账户和币种匹配本地订单及退款，识别本地已关单、找不到本地单、金额或币种不一致及账单缺期。匹配使用原始身份与整数金额，避免仅凭金额或时间匹配。同一扣款走任务 3 的差异去重。缺少账单或导入不完整在后台标明覆盖日期和账号。
- [x] 对已启用账户用真实格式脱敏样本验收。对账通过条件包括可追溯原账单、差异可重跑、未匹配行进入人工复核，以及出账后约定窗口内由账单确认。任务 3 的 30 天回扫范围以实际渠道查询能力为准，范围外历史由账单覆盖或登记缺口。

验收命令 `go test ./internal/domain/reconciliations/test ./internal/domain/payments/... -count=1`。

## 上线与回退

1. 先做增量 Ent 迁移与监控，再灰度终态写入和抢占。以新旧消费者无法同时发送同一批记录为上线条件，升级时先排空或暂停旧消费者。灰度期间观察终态缺事件数、待投递最久时长、最终失败数和租约恢复数。
2. 灰度阶段保留 `RECOVERY_CLOSED_ORDER_CHECKS=true`，设置 `RECOVERY_WEBHOOK_HISTORY_REPAIR=false`、`RECOVERY_BILL_IMPORT=false`、`RECOVERY_DISCREPANCY_ACTIONS=false` 后重启服务。按渠道账户观察查单成功率、覆盖缺口、429 和差异数量。先核查近 30 天，再由财务按事故范围扩展，补投与资金处置各自按批准范围启用。各开关未配置时默认开启。
3. 发现异常时暂停历史补投、关单扫描或账单导入的对应开关，保留任务、游标、证据与审核记录。投递状态在回退前先排空或暂停新消费者，避免旧消费者忽略租约。恢复后用同一 `event_id`、差异身份和游标继续处理。
4. 实施验收依次运行 `make ent-up`、`make test`、`make sdk-test`、`make web-admin-test` 和 `go build -o /tmp/starpay-recovery-server ./cmd/server`，再按仓库要求用已验证的新二进制重启本地后端。灰度验收必须演练退款落库失败、Redis 中断、商户响应丢失和关单后扣款四种故障，从发现到结案都有记录可核对。
