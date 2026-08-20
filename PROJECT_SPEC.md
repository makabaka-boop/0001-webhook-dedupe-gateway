Webhook 网关：签名校验与幂等去重 项目文档

一、业务目标与真实使用者
本服务为纯后端 API + 轻量管理页的 Webhook 网关，接收外部业务系统投递的 HTTP 回调，完成协议解析、签名校验与幂等去重，并把异构载荷规范化为统一事件结构安全落库。真实使用者为对接支付平台、代码托管（GitHub/GitLab）与监控告警（Prometheus Alertmanager 等）的集成工程师，以及负责查看失败事件、手动重放、核对投递日志的值班运维人员；下游业务系统通过查询 API 读取规范化事件。

二、核心业务闭环
外部系统 → POST /webhooks/{source}（头含 X-Signature、X-Timestamp，体为原始 JSON）→ 按来源配置校验 HMAC-SHA256 签名、时间戳容差与必填字段 → 规范化载荷 → 以 (source, event_id) 幂等去重 → 首次事件落库并返回首次结果，重复投递直接返回首次结果不重复落库 → 校验或解析失败事件进入失败队列按指数退避自动重放，支持页面手动重放 → 全程记录投递日志与重放历史。

三、实体、字段与关系
Source：id、name(唯一)、secret、signature_algorithm(默认 HMAC-SHA256)、timestamp_tolerance_seconds(默认 300)、required_fields(JSON 数组)、enabled、created_at、updated_at。
Event：id、source_id、source_name、event_id、raw_payload(TEXT)、normalized_payload(TEXT)、status(received/validated/failed)、received_at、first_delivery_id、dedup_key(唯一索引 source_name+event_id)、signature_valid、error_code、error_message。
Delivery：id、event_id、attempt_no、status(pending/success/failed)、request_headers(脱敏)、response_status、error_message、latency_ms、created_at。
ReplayHistory：id、event_id、trigger_type(auto/manual)、result、error_message、created_at。
FailureQueueItem：id、event_id、next_retry_at、retry_count、max_retries、status(pending/retrying/succeeded/dead)。
关系：Source 1—N Event；Event 1—N Delivery；Event 1—N ReplayHistory；Event 0/1—1 FailureQueueItem。

四、状态流转与约束
Event：received → validated（校验+规范化成功）或 failed（签名/解析失败）。
FailureQueueItem：pending → retrying → succeeded 或回退 pending（retry_count+1，按指数退避）；超过 max_retries → dead；手动重放可将 failed/dead 再次入队，成功后 Event 转 validated 并记录 ReplayHistory。
约束：签名必须匹配；服务器时间与 X-Timestamp 差 ≤ tolerance；required_fields 必须存在；同 (source, event_id) 仅一条 Event；重复投递幂等返回首次结果且不新增 Event/Delivery。

五、API 输入输出与错误语义
POST /webhooks/{source}：输入 Header X-Signature、X-Timestamp，Body 原始 JSON；成功 200 返回 event_id、dedup_key、status；重复投递 200 返回 status=duplicate 与 replay_of=首次事件 id。错误：400 缺必填或 JSON 非法；401 签名错误；403 时间戳超容差；404 source 不存在；429 限流；500 内部错误。
GET /api/events/{id}：200 返回事件全量 + deliveries 列表 + replay_history 列表；404 不存在。
POST /api/events/{id}/replay：200 返回 replay_id、status；404 不存在；409 事件非失败态不可重放；500 入队失败。
GET /healthz：200 返回 status=ok。
扩写阶段前端 API：GET /api/events（source/status/from/to/page/size 筛选分页）；GET/POST /api/sources、PUT /api/sources/{id}；GET /api/stats（今日总量、成功、失败、待重试、死信）。

六、持久化与变更留存
SQLite 单文件，WAL 模式 + busy_timeout。表：sources、events、deliveries、replay_history、failure_queue。events 的 raw_payload 与 normalized_payload 只追加不覆盖；状态变更通过 UPDATE 保留 updated_at 并在 replay_history 留痕；配置变更写审计日志。启动时执行内嵌迁移 SQL，幂等建表与索引。

七、模块边界
cmd/server 入口、装配依赖、优雅退出；internal/config 环境变量加载；internal/model 实体与状态常量；internal/store SQLite 仓储（事务边界在 service）；internal/verify 签名与时间戳校验；internal/normalize 载荷规范化；internal/service ingest/replay/source/stats；internal/queue 失败队列与退避 worker；internal/httpserver 路由与中间件；internal/handler HTTP 处理与参数校验；web 静态管理页（不计入 Go 规模）。

八、前端页面与交互（前端配额）
事件列表页：筛选来源/状态/时间范围、分页浏览、点击进入详情。
事件详情页：展示规范化事件、投递日志、重放历史，失败事件提供手动重放按钮。
来源管理页：新增/修改/停用来源、配置密钥与容差、查看启用状态。
统计看板：今日接收量、成功率、失败数、待重试数、死信数。
以上页面均真实调用 Go API：GET /api/events、GET /api/events/{id}、POST /api/events/{id}/replay、GET/POST /api/sources、GET /api/stats、GET /healthz。

九、关键测试
verify 正确/错误签名与边界时间戳；ingest 缺必填、JSON 非法、并发相同 event_id 幂等只落一条；replay 自动成功/退避失败/手动重放；store 事务回滚与唯一约束冲突；handler 用 httptest 覆盖 400/401/403/404/409 各错误码。

十、启动冒烟与验收场景
scripts/smoke_test.sh：编译 → 后台启动服务监听 8080 → curl /healthz 断言 200 → 投递一条合法签名 webhook → 再次投递验证去重 → trap 清理进程与临时 SQLite 文件。
验收：合法事件落库可查；重复投递返回首次结果；非法签名进入失败队列并指数退避重试；页面手动重放成功并留痕；healthz 正常。

十一、两阶段计划（行数为非测试生产 .go 有效代码，空行与纯注释不计）
初始核心版本：约 1800–2100 行、24 个生产 .go 文件，完整可运行。文件清单：cmd/server/main.go；internal/config/config.go；internal/model 的 source.go、event.go、delivery.go、replay.go、failure_queue.go；internal/store 的 db.go、source_repo.go、event_repo.go、delivery_repo.go、replay_repo.go、queue_repo.go；internal/verify/verify.go；internal/normalize/normalizer.go；internal/service 的 ingest.go、dedup.go、replay.go；internal/queue/worker.go；internal/httpserver 的 router.go、middleware.go；internal/handler 的 webhook.go、event.go、health.go。共 24 个，覆盖接收、校验、去重、落库、查询、重放、退避、健康检查与基础管理页。
第一次业务扩写：扩写后约 3000–3500 行、约 37 个生产 .go 文件，全部为新增真实业务能力：来源配置管理（API+页面增改/停用/密钥轮换）、事件检索与分页、统计看板、可配置退避策略、配置变更审计日志、SHA1/SHA512 算法扩展、限流中间件与 Prometheus 指标、优雅退出完善。新增文件：internal/handler 的 source.go、stats.go；internal/service 的 source.go、stats.go、audit.go；internal/model/audit.go；internal/store 的 audit_repo.go、metric_repo.go；internal/verify/algorithm_factory.go；internal/queue/backoff.go；internal/middleware/ratelimit.go；internal/httpserver/graceful.go；internal/metrics/metrics.go。前端管理页同步扩展来源管理、检索、统计与一键重放。扩写后规模满足非测试 Go 严格大于 2000 且小于 5000 行、非测试 .go 文件严格大于 20 且小于 50 个。

代码质量与规模约束：不得用重复代码、死代码、空实现、无调用模块或无意义包装凑行数；每个生产文件、类型和函数都必须服务于文档中的真实业务路径，并由 API、业务服务、后台任务或启动流程实际使用。

十二、实现状态（第一次业务扩写后）
- 状态：第一次业务扩写已完成并全部落地，可编译、可测试、可冒烟。
- 已实现能力：来源配置管理（新增/查询/修改/停用/启用/密钥轮换，密钥响应脱敏）；事件检索分页（source/status/from/to/page/size 筛选）；详细统计看板（今日总量/成功/失败、待重试、死信、投递数、来源数、平均耗时、重放计数）；可配置指数退避（BACKOFF_BASE_SECONDS/BACKOFF_MAX_SECONDS，因子 2，封顶）；配置变更审计日志（audit_logs 表，来源 create/update/enable/disable/rotate_key 全部留痕，GET /api/audit 分页，DELETE /api/audit 保留期清理）；SHA1/SHA256/SHA512 签名算法工厂（按来源 signature_algorithm 校验）；固定窗口限流中间件（RATE_LIMIT/RATE_LIMIT_WINDOW_SECONDS，429 语义）；Prometheus 指标（/metrics 文本格式：请求计数、错误计数、重放计数、延迟、运行时长）；优雅退出（httpserver.Shutdown 统一序列）。
- 生产 .go 文件：39 个非测试文件，分布于 cmd/server、internal/{config,model,store,verify,normalize,service,queue,httpserver,handler,middleware,metrics}。
- 关键新增文件：internal/handler/source.go、stats.go、audit.go；internal/service/source.go、stats.go、audit.go；internal/model/audit.go；internal/store/audit_repo.go、metric_repo.go；internal/verify/algorithm_factory.go；internal/queue/backoff.go；internal/middleware/ratelimit.go；internal/httpserver/graceful.go；internal/metrics/metrics.go。
- 规模约束满足：非测试 .go 文件数 > 20 且 < 50；非测试 Go 有效代码 > 2000 且 < 5000；无死代码（TodayStats/Stats 已随统一下沉删除）、无同义重复、所有新增类型/函数均由 API、服务或启动流程实际调用。
- 测试覆盖：verify 正确/错误签名与 SHA1/SHA512 边界；ingest 缺必填、JSON 非法、并发幂等；replay 手动重放；queue 退避计算；middleware 限流；metrics 指标格式；source 服务 CRUD/停用/轮换/审计；handler httptest 覆盖 source/stats/audit/metrics 端点及各错误码（400/401/403/404/409）。

