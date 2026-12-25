# Go 版架构决策与迁移契约

> 本文档敲定 `GiveMeMoney` 从 Python（`e:\github\givemimoney`）迁移至 Go + Wails v2（`e:\github\givememoney`）的全部关键取舍、接口契约与分阶段范围。后续开发以本文档与 [AGENTS.md](../AGENTS.md) 为准。

## 1. 已拍板的核心决策

| 决策项 | 结论 | 理由 |
| :--- | :--- | :--- |
| **桌面端通信方式** | 坚持 **方案 A：内嵌 `127.0.0.1:0` 本地 HTTP 服务 + `X-App-Token` / `?token=` SSE** | 否决旧说明书第 9.6 节「改用 Wails Bindings + Events」的建议。保留唯一一套 HTTP/SSE 路由与前端请求代码，避开 Wails v2.17.4 `AssetServer` 不支持 `http.Flusher` 的问题。 |
| **美股日线数据源** | **Yahoo v8 `chart` API（纯 `net/http`、免 crumb）为主 + 长桥 `HistoryCandlesticksByDate` 兜底** | 绕开 Yahoo v10 401，零第三方抓取库依赖；扫描池仍保留 TradingView Scanner。 |
| **数据库策略** | **新建干净的 SQLite 7 表 Schema，不兼容/不迁移旧库数据** | 无需保留旧库 `ALTER TABLE` 补丁；直接补齐外键（如 `runs.batch_id` 级联删除）、索引与 `schema_migrations`（或 `PRAGMA user_version`），为后续 Go 版演进打底。 |
| **统一 `market` 枚举** | **全库与前后端统一为 `ashare` \| `us`** | 不再迁就旧库 `CN` \| `US` 双口径；`stocks` / `themes` 的 `CHECK` 约束与 API 全线统一，消除转换层与混用风险。 |
| **周三见前端实时行情** | **桌面端与服务端走后端 `GET /api/quotes/live` 代理；静态 Pages 版继续 JSONP** | 避免 Wails `http://wails.localhost` / `wails://wails` 下动态 `<script>` JSONP 受 Referer / CSP 影响，同时复用 Go 的 `Proxy: nil` + `tcp4` 传输。 |
| **静态日报与 GitHub Actions** | **P0–P2 阶段暂保留 Python Actions 产出 `gh-pages` 日报；P3 再决定是否用 `src/cmd/cli` 替代** | 避免战线拉太长，确保 Go 桌面端与本地服务端优先落地。 |
| **桌面端导出与外链** | **全部收口到 `src/frontend/src/api/client.ts`** | 禁用裸 `<a href="/api/.../export">`（缺 Token 会 401）和裸 `target="_blank"`；统一走 `saveCSVWithBOM`（UTF-8 BOM + 原生保存对话框）与 `openExternalURL`。 |
| **凭证与数据目录** | **桌面端统一放 `os.UserConfigDir()/GiveMeMoney`** | 不假设 `cwd` 可写；长桥凭证由后端显式加载（支持 API Key / OAuth 双模式），禁用 `godotenv/autoload` 隐式读取 `cwd/.env`。 |
| **长任务并发模型** | **保留全局单活任务槽位（单策 / 批量 / 周三见互斥）+ `context.WithCancel`** | 简单可靠、避免对上游行情源并发打爆；关窗时通过根 `bgCtx` 自动取消并按顺序关闭 HTTP 与 SQLite。 |
| **交易日统一口径** | **所有业务/选股/统计窗口一律使用交易日** | 禁止用自然日近似股票窗口；系统运维层（缓存 TTL、快照保留期、`created_at` 时间戳）除外。 |

## 2. 固化的隐性业务契约

### 2.1 JSON 与 HTTP 语义
- **CORS 统一收口**：在 `ServeMux` 外层包一层统一 CORS 中间件，精确放行平台 Wails Origin（开发模式额外放行 `5173` 与 `http://wails.localhost:<port>`），不再为每个端点手写 `OPTIONS` 路由。
- **PATCH 三态**：`stock_themes` 的 `relevance` / `character` / `recognition` 允许 `NULL`，Go DTO 使用 `Optional[T]` 严格区分「未传 / 显式 `null` / 有值」。
- **数值清洗**：`NaN` / `Inf` 一律输出 JSON `null`；空集合初始化为 `[]` 而非 `nil`。
- **CSV 导出**：统一带 UTF-8 BOM（`\xef\xbb\xbf`），选股/共振导出扁平化附带 `appear_*_30d` 字段。
- **时间与时区**：入口包引入 `_ "time/tzdata"`，确保具备 `Asia/Shanghai` 与 `America/New_York`（正确处理美股冬/夏令时）。
- **枚举值**：
  - `relevance`：`核心正宗` | `产业链受益` | `纯情绪蹭概念`
  - `character`：`连板妖股` | `趋势中军` | `20cm弹性` | `跟风老庄`
  - `recognition`：`老龙头` | `核心前排` | `补涨小弟`

### 2.2 近 30 个交易日上榜统计口径（Go 版已升级，覆盖旧版自然日口径）
- **窗口**：滚动 **最近 30 个交易日**（**不再使用**旧版 `backend/db.py` 的 30 个自然日）。字段名保留 `*_30d` / `appearance_30d` 以减少前端改动，语义统一为 **30 个交易日**。
- **交易日历来源**：
  - 主口径：按市场基准指数最近 `window_days`（默认 30，范围 `[1, 365]`）根日线确定交易日序列（A 股 `sh000001` 上证指数，美股 `SPY`），并复用进程内 `TTLCache`；
  - 离线/失败兜底：接口不可用时退化为 DB 内该市场已有 `completed` 运行的观测交易日序列，并在 `meta` 中返回 `calendar_source: "index" | "observed_fallback"` 显式标识。
- **取数与日期归属**：`window_start = trading_days[0]`，`window_end = trading_days[-1]`；SQL 按 `substr(created_at, 1, 10) >= window_start - 1d` 粗筛（覆盖跨日 `trade_date`）。`effective_date` 优先取 `json_extract(row_json, '$.trade_date')`，缺失时依次回退为该 `run` 最大 `trade_date` → 所属 `batch` 最大 `trade_date` → `created_at[:10]`。
- **场次（`session_key`）**：批量运行为 `b:{batch_id}`，独立运行为 `r:{run_id}`。
- **指标**：
  - `days_30d`：这 30 个交易日窗口内去重有效日期数；
  - `observed_days_30d` / `observed_sessions_30d`：这 30 个交易日内同市场全部 `completed` 运行覆盖的去重日期数 / 场次数；
  - `strategy_hits_30d`：窗口内去重 `(effective_date, strategy)` 对数；
  - `streak_days`：沿窗口内排序后的 `observed_dates` 从锚点日期（或最近观测日）向前连续命中的天数；
  - `is_first_appearance`：`days_30d == 1`（30 个交易日窗口内首现，而非全历史）；
  - `daily_history`：按 `(effective_date, strategy)` 去重，保留 `(created_at, run_id)` 最新一条。
- **测试注意**：`appearance_30d` 单元测试与对拍按本节 **30 个交易日** 契约验收，不再与旧版 Python 自然日结果强行对齐。

### 2.3 其他交易日口径统一
- 策略均线、斜率、动量、52 周高低点、连续齐头天数 `align_days`、画质过滤（近 20 根日线 / 近 1 年排除近 20 根日线）、K 线回溯深度（A 股 320 / 420 交易日）、「周三见」交易周锚定（`sh000001`）一律以 **交易日（Bar 序列 / 基准指数日历）** 为准，周末与休市日不得混入。

### 2.4 行情与算法对拍要求
- **A 股**：默认 `Proxy: nil` + `tcp4`；快照按腾讯排行（支持非周三见早停）→ 东财 → 新浪回退；日线按腾讯前复权 → 东财前复权回退；`FlexFloat` / `FlexInt` 宽松解析 `"-"` / `""` / `null` / 字符串数字；**科创板 `688`/`689` 成交量/额口径必须规范化，且周三见统一以成交金额（元）排序比较**。
- **数值算法**：纯函数模块（指标、`W-FRI` 周线重采样、画质过滤、7 套策略）与 HTTP/DB 解耦；对照 `test/golden/` 固定 OHLCV 样本与 Python 输出对拍，留意 Python `round()` 银行家舍入（half-to-even）。
- **缓存**：统一封装泛型 `TTLCache[K, V]`（`sync.RWMutex`），覆盖 A 股非交易时段日线缓存（跨日失效）、美股日线缓存（30m）、K 线接口（600s）、`lookup`（300s）。
- **长桥错误处理**：HTTP `401`/`403`/`429`、`459101`、OAuth 失效、地区限制、超时/网络错误直接中止并提示中文；单股代码无效等非致命业务错误才降级逐股写入。

## 3. 分阶段交付顺序

1. **P0（底座与核心闭环）**：
   - `internal/db` 全新 7 表 Schema（含 `runs.batch_id` 外键、统一 `ashare`\|`us` 约束、全部索引与 `user_version` 版本控制）+ `runs`/`run_batches`/`run_results` 仓储与导出
   - `internal/market`（A 股三源快照/日线、美股 TradingView + Yahoo v8、`lookup`、日/周 K 线、`TTLCache`）
   - `internal/screener` 纯算法核心（`stage2`、`livermore`、画质过滤、注册表）+ `test/golden/` 对拍
   - `TaskManager`（单活 + `context` 取消 + 缓冲 SSE）+ 统一 CORS 中间件 + 最小可用 UI
2. **P1（完整策略矩阵与复盘）**：
   - 补齐 `vcp`、`pocket_pivot`、`n_pullback`、`ep_htf`、`weekly_breakout`
   - 多策略批量去重共享拉取与共振汇总
   - 近 30 个交易日上榜统计与历史弹窗
   - `internal/theme` 题材 CRUD、`Optional[T]` PATCH、AI JSON/文本导入（Dry-Run + 事务）+ 前端表格与思维导图
3. **P2（专项与券商）**：
   - 「周三见」模块 + `GET /api/quotes/live` 后端转发（东财 F10 噪声词表配置化、失败留空降级）
   - `internal/longbridge` 状态检测、Dry-Run/真实同步、`【动态复盘】` 推送与错误分类
4. **P3（自动化与打包打磨）**：
   - 桌面端打包（图标、单实例锁、配置目录可视化提示）
   - 按需引入 `src/cmd/cli` 替代 Python GitHub Actions 日报脚本
