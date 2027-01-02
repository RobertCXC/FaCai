> [!WARNING]
> **历史归档文档（2026-12-30 重构前基线 `b055784`）**：本路线图对应重构前状态，其中大部分条目已在后续提交落地（见 [归档说明](./README.md)）。请以当前源码与 [`doc/architecture.md`](../../architecture.md) 为准。

# FaCai 分阶段重构路线图

- **审查 Commit Hash**：`b055784716c2b9ef436577fac88a11d525b0846b`（`b055784`，对应源码基线 `e27e2ad5b41a23440d4452bb4090ad2393a535ee`，期间零源码变更）
- **制定日期**：`2026-12-30`
- **依据文档**：[`AGENTS.md`](file:///home/antigravity/RobertCXC/FaCai/AGENTS.md)、[`doc/architecture.md`](file:///home/antigravity/RobertCXC/FaCai/doc/architecture.md)、[`doc/api-contract.md`](file:///home/antigravity/RobertCXC/FaCai/doc/api-contract.md)、[`00-summary.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/00-summary.md)、[`01-code-quality.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/01-code-quality.md)、[`02-market-api-catalog.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/02-market-api-catalog.md)、[`03-frontend-reuse.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/03-frontend-reuse.md)

---

## 零、总览与执行红线

### 0.1 三阶段演进关系

```text
[阶段 1: 低风险速赢] ─── 修全部 P1 真 Bug / 解除 -race 阻塞 / 封堵内存与锁持 I/O / 字段瘦身 / 删死代码 / 补基础测试
        │
        ▼ （阶段 1 全部通过 ./build.ps1 且无回归）
[阶段 2: 结构性重构] ─── 后端 market 基础设施与策略解耦 + api 状态机下沉缩锁 │ 前端骨架/Hook/巨型工作台拆解 + 集成测试
        │                    (后端 2.1→2.2→2.3→2.7 与 前端 2.4→2.5→2.6 可并行推进)
        ▼ （作者拍板 00-summary.md「待决策」D1–D8）
[阶段 3: 可选优化]   ─── SQLite 日线与 F10 持久化缓存(Schema v4) / 美股合并扫描与限流 / appearances 索引 / Tab 保活 / CI 加固
```

### 0.2 全程硬性约束（摘自 `AGENTS.md`）
1. **纯 Go 零 CGO**：生产编译保持 `CGO_ENABLED=0`（Go `>= 1.26`）；`src/internal/` 与 `src/cmd/server/` 严禁引入 `wails/v2`；静态嵌入唯一入口为 [`src/embed.go:8`](file:///home/antigravity/RobertCXC/FaCai/src/embed.go#L8)。
2. **前端出口唯一化**：运行时适配、Token 鉴权、SSE、导出下载与外链跳转继续统一收口在 [`src/frontend/src/api/client.ts`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts)。
3. **交付门禁**：每个阶段（以及关键子任务合并前）**必须**在仓库根目录执行 `./build.ps1` 全部通过；提交必须使用**中文且详细**的 Commit Message。
4. **文档同步**：任何接口字段、Schema 版本或目录结构调整，须同步更新 [`doc/architecture.md`](file:///home/antigravity/RobertCXC/FaCai/doc/architecture.md) 与 [`doc/api-contract.md`](file:///home/antigravity/RobertCXC/FaCai/doc/api-contract.md)。

---

## 一、阶段 1：低风险速赢（止血修 Bug、字段瘦身、删死代码、补基础测试）

> **阶段目标**：不改整体架构与 SQLite Schema，快速清除全部已证实的 P1 真 Bug、解除 `go test -race` 失败、堵住内存泄漏与持锁等 I/O 隐患、瘦身外部请求载荷，建立可靠基线。

### 1.1 任务清单

| 编号 | 任务内容 | 涉及位置（证据） | 预期收益 | 工作量 |
| :---: | :--- | :--- | :--- | :---: |
| **1.1** | **修复 `-race` 竞态与长桥 `LONGPORT_REGION` 环境变量漏读**<br>• 将 3 处并发测试 stub 计数器改为 `atomic.Int64`；<br>• `LoadCredentials` 优先读 `LONGBRIDGE_REGION`，为空时回退 `LONGPORT_REGION`（对齐 `.env.example`）。 | [`p2_test.go:452-454`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/p2_test.go#L452-L454)、[`themes_enrich_test.go:32-38`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/themes_enrich_test.go#L32-L38)、[`tuesday_test.go:47-50`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday_test.go#L47-L50)；[`credentials.go:97`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L97) vs [`.env.example:13`](file:///home/antigravity/RobertCXC/FaCai/.env.example#L13) | 恢复竞态检测绿灯；修复国内长桥直连配置失效 Bug。 | S |
| **1.2** | **前端纯工具抽取（零风险 P0）并修复北交所前缀冲突**<br>• 新建 `src/frontend/src/utils/stockCode.ts`：统一 `normalizeAshareCode6` 与 `toAshareTxSymbol`（严格区分 `92`/`8`/`4` 为 `bj`、`90`/`6`/`5` 为 `sh`、其余 `sz`，与后端 [`ashare.go:69-70`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L69-L70) 对齐）；<br>• 新建 `utils/format.ts` 与 `utils/colorScheme.ts`，将三态基因标签样式统一迁至 `styles/tokens.ts`。 | [`TuesdayWorkspace.tsx:72-110`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L72-L110)、[`WednesdayWorkspace.tsx:65-91`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L65-L91)、[`ThemeReviewWorkspace.tsx:67-118`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L67-L118)、[`ThemeMindMap.tsx:40-57`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeMindMap.tsx#L40-L57) 等 | 消除 `~215` 行重复；根除北交所/沪 B 代码前缀冲突与金额格式分叉。 | S |
| **1.3** | **修复前端 3 处高发状态/副作用 Bug 与定时空转**<br>• `ThemeReviewWorkspace` 行情 `useEffect` 改按 `selectedThemeId + market + stocksKey` 触发，概念 `useEffect` 用 `ref` 判重避免依赖 `conceptsMap`；<br>• `App.tsx` `onAdded` 补 `activeTab === 'wednesday'` 刷新，切至 `wednesday` Tab 同步拉详情；<br>• 补全 `TuesdayWorkspace`/`WednesdayWorkspace` 的 `ref` 同步与 `ThemeImportModal` timer 清理；<br>• 全部 `setInterval` 轮询加上 `if (document.hidden) return;`。 | [`ThemeReviewWorkspace.tsx:313-349,351-418,553`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L313-L349)、[`App.tsx:623-633,1052-1060`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L623-L633)、[`TuesdayWorkspace.tsx:601-633`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L601-L633)、[`WednesdayWorkspace.tsx:1154-1196`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L1154-L1196)、[`ThemeImportModal.tsx:210`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeImportModal.tsx#L210) | 消除行内编辑清空行情闪烁、周三见题材不同步与后台最小化无效轮询。 | S |
| **1.4** | **修复后端时序、事务与退出路径隐患**<br>• 周二见 `tue_high` 前复权同步移至 `hm < 9*60+25` 拦截之后，且将历史日线超时从 `2s` 放宽至 `8s`；<br>• `live.go` 区分全停牌空行情与上游失败（避免误报 `502`）；<br>• `db/themes.go:ImportThemes` 改用 `d.withTx` 或 `defer` 保护回滚；<br>• `cmd/server/main.go` 监听失败改为 channel 返回主 goroutine，避免 `os.Exit(1)` 跳过 `defer database.Close()`；导出链路降级错误记录 `slog.Warn`。 | [`tuesday_handlers.go:211,495-529,620`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L495-L529)、[`live.go:72-105`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L72-L105)、[`themes.go:1184-1195`](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/themes.go#L1184-L1195)、[`cmd/server/main.go:180-185`](file:///home/antigravity/RobertCXC/FaCai/src/cmd/server/main.go#L180-L185)、[`api/server.go:583-584`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L583-L584) | 修正除权基准锁死、减少历史补算丢数、消除事务悬空与未刷盘退出风险。 | S–M |
| **1.5** | **封堵无界内存与 `conceptsMu` 持写锁等外部 HTTP I/O**<br>• 将 F10 概念缓存下沉至 `market.Client` 统一使用带 TTL 与容量上限的内存缓存（正值如 `24h`、空结果短 TTL 如 `10m`），使 `/api/quotes/concepts`、选股富化、周二/周三见全部共享命中；<br>• 消除 [`wednesday_refresh.go:556-565`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L556-L565) 持写锁消费 `resCh` 的阻塞问题；<br>• `TaskManager.tasks` 限制保留最近 `N`（如 `50`）个已结束任务。 | [`server.go:57`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L57)、[`wednesday_refresh.go:502-565`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L502-L565)、[`f10.go:23-73`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L23-L73)、[`themes_enrich.go:47`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/themes_enrich.go#L47)、[`task_manager.go:136`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go#L136) | 消除长驻服务端内存泄漏、并发阻塞与数百~上千次重复 F10 请求。 | S–M |
| **1.6** | **外部接口字段瘦身与 `io.LimitReader` 安全防护**<br>• 东财 `clist/get` 全市场 `20→14` 字段（删 `f17,f18,f25,f21` 等）、TopTurnover `8→4` 字段（`f12,f13,f14,f100`）；<br>• 东财 `kline/get` 日线 `fields1=f1`、Lookup `fields2=f51&lmt=1`；Yahoo Lookup `range=2d`；TradingView `tvColumns` 移除未用 `volume`；<br>• `ashare.go`/`f10.go`/`us.go`/`lookup.go` 解码响应体统一包 `io.LimitReader`（如 `16 MiB`）。 | [`ashare.go:20-21,280,1101-1106`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L20-L21)、[`lookup.go:169-174,244`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/lookup.go#L169-L174)、[`us.go:42-64,446`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L42-L64)、[`f10.go:62`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L62) | 减少 25%–80% 无效传输与 JSON 解析开销；防御异常超大响应。 | S |
| **1.7** | **清理死代码与恢复 TS 严格度**<br>• 删除 `client.ts:137` `saveCSVWithBOM`、`tuesday.go:940-943` 不可达 `"Z"` 分支、`USSnapshot` 4 个永空字段、`ashare.go:304` 无生产引用的 `fetchTencentSnapshots`；`staticExport.ts:212` 复用 `client.ts:124` 下载函数；`liveQuotes.ts:124-141` 修复 JSONP 超时清理；<br>• `tsconfig.json:15-16` 恢复 `"noUnusedLocals": true` 并清理两处 `eslint-disable`；<br>• 若作者拍板 **D1 = 删除**，同步移除 `internal/market/intraday.go` 及其仅测死代码的测试。 | [`client.ts:124-137`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L124-L137)、[`tuesday.go:940-943`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L940-L943)、[`market/types.go:132-141`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L132-L141)、[`tsconfig.json:15-16`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/tsconfig.json#L15-L16)、[`TuesdayWorkspace.tsx:599`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L599)、[`WednesdayWorkspace.tsx:1152`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L1152) | 清理历史包袱，恢复编译器死代码防护。 | S |
| **1.8** | **补齐高价值基础单元测试**<br>• 新增 `internal/config/config_test.go`（覆盖目录解析、`APP_DATA_DIR`、`NewHTTPTransport` 代理/IPv4 开关）；<br>• 补齐 `longbridge` `LONGPORT_REGION=cn` 单测、`tuesday_handlers` `09:25` 盘前不锁 `tue_high` 与 `conceptsCache` 并发单测、`TaskManager` 历史裁剪单测。 | [`internal/config/config.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go)、[`internal/longbridge/credentials_test.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials_test.go)、[`internal/api/`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api) | 消灭 `internal/config` 0% 覆盖盲区，锁死阶段 1 所有修复不回归。 | S–M |

### 1.2 依赖关系
- **内部顺序**：建议先执行 `1.1`（解除 `-race` 阻塞）与 `1.2`（纯函数抽取），再做 `1.3`（在干净工具函数上修前端 Bug）与 `1.7`（开启 TS 严格度）；后端 `1.4`、`1.5`、`1.6` 互不阻塞，最后用 `1.8` 补测固化。
- **外部决策依赖**：仅 `1.7` 中是否删 `intraday.go` 依赖 `00-summary.md` **D1**，其余全部无前置决策可直接执行。

### 1.3 验证方式
1. **Go 静态与竞态验证**：
   - 在 `src/` 下执行：`CGO_ENABLED=0 go vet ./...`
   - 在 `src/` 下执行：`CGO_ENABLED=1 go test -race -count=1 ./internal/...`（确认 3 处竞态全部清零、`conceptsCache` 并发安全）
2. **前端类型与双模式构建验证**：
   - 在 `src/frontend/` 下执行：`npx tsc --noEmit && npm run build && npm run build:pages`
3. **全端总门禁（必跑）**：
   - 在仓库根目录执行 `./build.ps1` **全部通过**（前端构建 → `CGO_ENABLED=0 go test -count=1 ./...` → Wails 桌面端打包 → Windows/Linux 服务端编译）。
4. **手工冒烟清单**：
   - 题材复盘行内修改核心逻辑/定位，价格列不清空闪烁；
   - 「周三见」添加标的至题材，返回列表后 `user_themes` 徽标立即可见；
   - 开启自动刷新后最小化窗口/切换浏览器标签页，DevTools Network 确认暂停轮询。

### 1.4 回滚思路
- 本阶段**零 SQLite Schema 变更、零 HTTP API 破坏性变更**；每个任务均对应独立可编译 Commit。
- 若单项优化触发意外（例如东财某字段裁剪导致特定边界报错），直接 `git revert <commit>` 单点回退并重跑 `./build.ps1` 即可，无需数据恢复。

### 1.5 建议的 Git 提交粒度（约 7–8 个独立中文 Commit）
1. `fix(test,longbridge): 修复并发测试数据竞争并兼容 LONGPORT_REGION 环境变量`（1.1）
2. `refactor(frontend): 抽取代码规范化/格式化/涨跌色工具并统一北交所前缀映射`（1.2）
3. `fix(frontend): 修复题材复盘副作用循环、周三见题材同步与后台轮询空转`（1.3）
4. `fix(api,db,server): 修复周二见盘前除权锁死、事务回滚保护与异常退出清理`（1.4）
5. `perf(market,api): 统一有界 TTL F10 概念缓存、消除持锁等 I/O 并裁剪历史任务`（1.5）
6. `perf(market): 瘦身东财/Yahoo/TradingView 冗余请求字段并补充响应体大小上限`（1.6）
7. `chore: 清理前后端死代码并启用 TypeScript noUnusedLocals 检查`（1.7）
8. `test(config,api,longbridge): 补充 config 包与阶段一修复点单元测试`（1.8）

---

## 二、阶段 2：结构性重构（组件/模块抽取、Provider 抽象、状态机下沉）

> **阶段目标**：彻底拔除「失控感」的根因——将后端 `api` 还原为薄 HTTP 路由层、`market` 还原为干净的数据源适配层，将前端 `1,009–2,525` 行单体拆解为「纯 Hook + 通用骨架 + 清晰业务视图」，并建立跨模块集成测试护城河。

### 2.1 任务清单

#### A. 后端结构重构（`2.1` → `2.2` → `2.3`）

| 编号 | 任务内容 | 涉及位置（证据） | 预期收益 | 工作量 |
| :---: | :--- | :--- | :--- | :---: |
| **2.1** | **`internal/market` 基础设施收口与跨包重复函数消除（包内重构，零外部签名破坏）**<br>• 新增 `http_client.go`（`doBytes`/`doJSON`/统一重试退避/`LimitReader`）、`pipeline.go`（`runBounded`/`fetchWithFallback`）、`symbol.go`（`AShareSymbolMeta`）；<br>• 将 `asString` 从 [`ashare.go:1163`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L1163) 迁入 `flex.go`；<br>• 消除跨包重复：合并 [`market/kline.go:111-202`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L111-L202) 与 [`screener/weekly.go:12-129`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/weekly.go#L12-L129) 的 `W-FRI` 周线逻辑（对齐 `CleanBars` 空日期处理）；复用 `MinuteSlot` 与美股 range 映射（[`tuesday.go:146-201`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L146-L201)、[`batch.go:424-441`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L424-L441)）。 | `src/internal/market/`（`ashare.go`、`us.go`、`live.go`、`lookup.go`、`f10.go`、`kline.go`）及 `src/internal/screener/`（`weekly.go`、`tuesday.go`、`batch.go`） | 减少 `~250+` 行样板与重复代码；统一超时、重试与限流读取语义。 | M |
| **2.2** | **`market` 策略职责剥离 + Provider / `MarketService` 接口抽象**<br>• 将 `usBlacklist`、TradingView 策略条件拼接（[`us.go:23-40,91-198`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L23-L40)）与 `7%` 止损计算（[`kline.go:254`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L254)）移交 `screener`（`market` 仅接收声明式 Scanner Query）；<br>• 抽出内部数据源接口（`AShareSnapshotSource`/`DailyBarSource`/`LiveQuoteSource`）及对外 `MarketService` 接口（草案见 `03` §4.2）；<br>• 将 `/api/quotes/concepts` 与 `/api/quotes/live` 统一收拢到独立 `internal/api/quotes_handlers.go`。 | [`us.go:23-198`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L23-L198)、[`kline.go:254`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L254)、[`types.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go)、[`wednesday_refresh.go:462-577`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L462-L577) | 斩断 `market↔screener` 双向耦合；`api` 可纯接口 Mock 测试；新增数据源免改编排代码。 | M |
| **2.3** | **`api` 刷新状态机下沉 `screener`、缩窄锁粒度与强类型响应**<br>• 将 `handleRefreshTuesdayRun`（451 行）与 `handleRefreshWednesdayRun`（411 行）的盘前/盘中/盘后状态机与历史回溯下沉至 `internal/screener`（或独立领域服务文件），并抽取周二/周三共用并发拉 K 线 helper；<br>• 拆出 `TaskManager.makeEmitter` 消除 4 个 runner 的重复进度闭包（[`task_manager.go:857-881`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go#L857-L881)）；<br>• 将全局 `Server.refreshMu` 替换为按 `(kind, runID)` 细粒度锁，且外部行情拉取在锁外执行；<br>• 用强类型 Go struct 替代 [`tuesday_handlers.go:305-315`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L305-L315) 等处 `map[string]any` 响应。 | [`tuesday_handlers.go:253-703`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L253-L703)、[`wednesday_refresh.go:48-458`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L48-L458)、[`server.go:55`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L55)、[`task_manager.go:857-881`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go#L857-L881) | HTTP Handler 回归薄路由（<80 行）；解除跨记录全局阻塞；核心状态机可脱离 `httptest` 直接单测。 | L |

#### B. 前端组件与 Hook 重构（`2.4` → `2.5` → `2.6`，可与后端并行）

| 编号 | 任务内容 | 涉及位置（证据） | 预期收益 | 工作量 |
| :---: | :--- | :--- | :--- | :---: |
| **2.4** | **抽取无业务原子骨架组件与多选 Hook（低风险高减重）**<br>• 新增 `components/common/`：`HistorySidebarShell`（合并 `TuesdayHistorySidebar`/`WednesdayHistorySidebar`/`HistorySidebar` 与 `PagesApp` 侧栏）、`ModalShell`（统一 5 个弹窗遮罩与 Esc）、`SortableTh`（统一 `aria-sort`）、`StatusStates`、`OverviewCollapsible`、`StockTableToolbar`；<br>• 新增 `hooks/useTableSelection.ts` 统一 4 处勾选集合逻辑。 | `03` §2.4–§2.5 所列 10+ 组件（[`TuesdayHistorySidebar.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayHistorySidebar.tsx)、[`WednesdayHistorySidebar.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayHistorySidebar.tsx)、5 个 `*Modal.tsx` 等） | 削减 **`~1,000+` 行**重复模板代码；交互与可访问性全站统一。 | M |
| **2.5** | **抽取 `useLiveQuotes` + `useAutoRefresh` 并消除双重行情刷新**<br>• 统一封装 `AbortController`、`reqId` 防竞态、`document.hidden` 暂停与 `skipIfInFlight` 防重入；<br>• 整理周二/周三见两套重叠定时器与 `hasMissingLiveQuote` 引发的二次全池重拉（停牌股不再触发二次拉取）；<br>• 合并 [`api/client.ts:260-280`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L260-L280) 与 [`utils/liveQuotes.ts:185-207`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts#L185-L207) 重复的并发池工具。 | [`TuesdayWorkspace.tsx:337-499,620-633`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L337-L415)、[`WednesdayWorkspace.tsx:859-1045,1182-1196`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L859-L954)、[`ThemeReviewWorkspace.tsx:186-196,351-418`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L351-L418) | 削减 `~215` 行高风险并发样板；大幅减少盘中重复行情请求。 | M |
| **2.6** | **拆解四大巨型组件（前端减重核心战役）**<br>• **周二/周三见**：拆分 [`TuesdayWorkspace.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx)（2,525 行 → ~700 行）内部三窗口，并与 [`WednesdayWorkspace.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx) 共用 `MondayCandidatePoolSection` 及通用池表组件；<br>• **选股双胞胎表**：抽出 `ScreenerStockTable` 合并 [`ResultsTable.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ResultsTable.tsx) 与 [`BatchDashboard.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx) 共振主表（保留动态列与 tie-breaker 排序差异）；<br>• **题材复盘**：将 [`ThemeReviewWorkspace.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx)（1,864 行）拆为 `ThemeSidebar`、`ThemeQuickAddForm`、`ThemeStocksTable`；<br>• **根组件瘦身**：按需从 [`App.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx) 抽离 `useScreenerTask` 与 `useStockModals`（与 `PagesApp.tsx` 共用弹窗控制）。 | 见左列核心组件文件（详细行号见 `03` §1.2, §6.2） | 累计削减 **`~1,500+` 行**重复代码；隔离局部重渲染；终结 2,000+ 行巨型单体。 | L |

#### C. 跨模块回归防护网（`2.7`）

| 编号 | 任务内容 | 涉及位置（证据） | 预期收益 | 工作量 |
| :---: | :--- | :--- | :--- | :---: |
| **2.7** | **启用 `test/integration/` 并强化核心状态机与并发测试**<br>• 在 [`test/integration/`](file:///home/antigravity/RobertCXC/FaCai/test/integration) 新增真实临时 SQLite WAL + `api.NewHandler` 全链路集成测试（覆盖回环 Token 鉴权、CORS 拦截、单活任务 `409`、SSE 流式完成、CSV UTF-8 BOM 导出）；<br>• 针对 `2.3` 下沉后的周二/周三状态机补齐盘前/盘中/盘后/历史周/外部失败单测，补齐 `TaskManager` 多订阅者并发 `-race` 测试；<br>• 将 `internal/api` 覆盖率从 `58.8%` 提升至 `75%+`。 | [`test/integration/`](file:///home/antigravity/RobertCXC/FaCai/test/integration)、[`internal/screener/`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener)、[`internal/api/task_manager.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go) | 填补端到端集成测试空白，为后续阶段 3 演进提供安全网。 | M |

### 2.2 依赖关系
- **前置门控**：阶段 1 全部合并且 `./build.ps1` 全绿。
- **后端串行链**：`2.1`（底层 HTTP/并发/符号收敛） → `2.2`（剥离策略与抽接口） → `2.3`（Handler 状态机下沉、消费 `2.2` 接口） → `2.7`（全链路集成测试）。
- **前端串行链**：`2.4`（原子骨架与多选 Hook） → `2.5`（行情与定时器 Hook） → `2.6`（用 `2.4`/`2.5` 拆解四大巨型工作台）。
- **前后端并行度**：后端 `2.1–2.3` 与前端 `2.4–2.6` 不改 HTTP JSON 契约，可完全并行推进。

### 2.3 验证方式
1. **算法与红线零回归**：
   - `cd src && CGO_ENABLED=0 go vet ./...`
   - `cd src && CGO_ENABLED=0 go test -count=1 ./...`（包含全部 `test/golden/` 对拍与 `2.7` 新增 `test/integration/`）
   - `cd src && CGO_ENABLED=1 go test -race -count=1 ./...`
   - 静态复核 `rg "wailsapp" src/internal src/cmd/server` 为 **0 命中**，`rg "/api/" src/frontend/src` 仅命中 `api/client.ts`。
2. **前端类型与双入口回归**：
   - `cd src/frontend && npx tsc --noEmit && npm run build && npm run build:pages`
   - 逐页核对桌面端 4 工作区、Web 端 2 工作区与 Pages 静态快照的筛选/排序/勾选/CSV 与代码导出/K 线切换/题材关联交互完全等价。
3. **全端总门禁（必跑）**：
   - 根目录执行 `./build.ps1` **全部通过**（前端构建 → 全量 Go 测试 → Wails 桌面端打包 → Windows/Linux 服务端交叉编译）。

### 2.4 回滚思路
- 严格遵循 **「新增抽象 → 逐个替换调用方 → 删除旧代码」** 的渐进迁移（Strangler）模式，严禁单次提交跨 20+ 文件重写。
- 后端 `2.1`/`2.2` 保留 `*market.Client` 门面签名不变，`2.3` 保持全部 `/api/*` 路由与 JSON 契约 100% 兼容；前端 `2.6` 每次仅迁移一个工作台组件。
- 若某个拆分 PR 出现视觉/排序回归，直接 `git revert` 该单个切换 Commit，底层已验证的 `common/` 骨架与 `hooks/` 可无损保留。

### 2.5 建议的 Git 提交粒度（约 12–15 个独立中文 Commit）
- **后端（6–7 个 Commit）**：
  1. `refactor(market): 新增统一 HTTP/重试、并发池与 A 股代码元数据基础设施`（2.1a）
  2. `refactor(market,screener): 合并 W-FRI 周线、分时槽与美股 range 跨包重复实现`（2.1b）
  3. `refactor(market,screener): 将美股策略筛选条件、黑名单与 7% 止损从行情层解耦`（2.2a）
  4. `refactor(market,api): 抽象数据源与 MarketService 接口并独立行情 Handler 文件`（2.2b）
  5. `refactor(screener,api): 下沉周二见与周三见刷新状态机并细化并发锁粒度`（2.3a）
  6. `refactor(api): 抽取 TaskManager 进度发射器并补齐刷新接口强类型响应 DTO`（2.3b）
  7. `test(integration,api): 新增真实 SQLite+HTTP+SSE 集成测试与状态机并发测试`（2.7）
- **前端（6–8 个 Commit）**：
  8. `refactor(frontend): 抽取 HistorySidebarShell 合并三套历史侧边栏`（2.4a）
  9. `refactor(frontend): 抽取 ModalShell、SortableTh、状态占位与表格多选 Hook`（2.4b）
  10. `refactor(frontend): 抽取 useLiveQuotes 与 useAutoRefresh 并消除双重刷新`（2.5）
  11. `refactor(frontend): 拆解 TuesdayWorkspace 内部三窗口并抽取共用周一候选池组件`（2.6a）
  12. `refactor(frontend): 抽取 ScreenerStockTable 合并单策略表与批量共振主表`（2.6b）
  13. `refactor(frontend): 将 ThemeReviewWorkspace 拆分为侧栏、快速入库与标的表格子组件`（2.6c）
  14. `refactor(frontend): 从 App.tsx 抽离任务 SSE 与股票弹窗控制 Hook`（2.6d，可选）

---

## 三、阶段 3：可选优化（强依赖作者决策与演进需求）

> **阶段目标**：在代码恢复高度清晰可控后，根据作者对 [`00-summary.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/00-summary.md) **待决策清单（D1–D8）** 的拍板，按需落地高收益性能升级、Schema 演进与工程化加固。

### 3.1 任务清单

| 编号 | 任务内容 | 前置决策 | 涉及位置（证据） | 预期收益 | 工作量 |
| :---: | :--- | :---: | :--- | :--- | :---: |
| **3.1** | **本地 SQLite 增量收盘日线缓存 + F10 概念持久化表（Schema v4）**<br>• 新增 `ashare_daily_cache`（保存近 30~60 个交易日全市场收盘 OHLCV）与 `stock_concepts_cache`（TTL 7~30 天）；<br>• 同步落库 `LookupStock` 优先查本地 `stocks` 表未命中再走外部接口；<br>• 顺带修正周三见非周一剪枝偏差（按真实周一成交额排序）。 | **D2**、**D3** | [`internal/db/schema.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/schema.go)、[`tuesday.go:702-747`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L702-L747)、[`wednesday.go:976-995`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L976-L995)、[`lookup.go:120-258`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/lookup.go#L120-L258) | 非周一补跑外网日线请求从 `~5,000` 次降至接近 `0` 次，耗时从 `20–60s` 降至 `<1s`；彻底消灭跨重启重复 F10 请求。 | L |
| **3.2** | **美股上游请求合并与限流防雪崩**<br>• `RunUSBatch` 合并 8 次 TradingView POST 为 1 次宽扫描 + Go 内存按 7 策略分发（需先与原 8 次结果做命中集 diff 验证无截断）；<br>• Yahoo `FetchUSDailyBatch` 增加令牌桶限速与 429 熔断（避免 12 并发同时打爆长桥 `459101`）；<br>• `PushThemeToDynamicReview` 单股回退（[`sync.go:303-354`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/sync.go#L303-L354)）改为二分定位坏股或加节流退避，避免 O(N) 全量替换写接口。 | **D6** | [`batch.go:556-610,693`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L556-L610)、[`us.go:298-361`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L298-L361)、[`longbridge/sync.go:303-354`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/sync.go#L303-L354) | 大幅降低 TradingView / Yahoo 429 封禁与长桥级联限流风险。 | M |
| **3.3** | **`db/appearances.go` 索引与查询性能优化**<br>• 指定 `symbols` 时下推 `rr.symbol IN (...)` 过滤；<br>• 结合 Schema v4 为 `run_results` 增加 `trade_date` 冗余/生成列及联合索引，移除 `substr(r.created_at, 1, 10)` 对索引的破坏；<br>• `calendarCache` 改为按市场缓存基准日线再按 `windowDays` 切片。 | 可与 **3.1** 合并升级 | [`appearances.go:407-418`](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go#L407-L418)、[`calendar.go:38`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/calendar.go#L38) | 避免历史运行积累后 30 日上榜统计延迟线性恶化。 | M |
| **3.4** | **前端 Tab 保活与高频操作防抖**<br>• [`App.tsx:673-816`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L673-L816) 改为 `hidden` 保活（失活 Tab 自动暂停定时器），避免切换 Tab 重挂与重复 `/refresh`；<br>• 修复 [`ThemeReviewWorkspace.tsx:1085,1096`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L1085) `onBlur` 与按钮 `onClick` 并发双发 `lookup`；<br>• 降低 `fetchLiveQuotesProxy` 前后端嵌套并发上限（如外层 2 × 内层 2）并加 1~2s 请求合并。 | **D4** | [`App.tsx:673-816`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L673-L816)、[`ThemeReviewWorkspace.tsx:1085-1096`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L1085-L1096)、[`client.ts:234-280`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L234-L280) | 切换工作区零卡顿零重复请求，消除表单竞态双发。 | S–M |
| **3.5** | **行情口径精细化打磨**<br>• `weekly_breakout`（[`patterns.go:956-962`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L956-L962)）仅对「当周尚未过周五」执行周中量能折算，排除假期/停牌短周误放大；<br>• `calendar.go:49-89` 盘中排除未收盘当日 Bar，避免历史 30 日窗口盘中右移 1 天；<br>• K 线弹窗对科创板成交量柱图明确标注单位或统一折算展示。 | **D7** | [`patterns.go:956-962`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L956-L962)、[`calendar.go:49-89`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/calendar.go#L49-L89)、[`kline.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go) | 修正边界交易日与假期周计算精度。 | S–M |
| **3.6** | **低收益代码精简与类型整理**<br>• 按决策移除新浪 `getHQNodeData` 或仅在 `FetchAShareTopTurnover` 禁用；<br>• 按域拆分 [`types/screener.ts`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/types/screener.ts)（902 行）并复用 `wailsjs/go/main/App.d.ts` 类型。 | **D5** | [`ashare.go:761-840`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L761-L840)、[`types/screener.ts`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/types/screener.ts)、[`client.ts:41-55`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L41-L55) | 消除缺北交所的劣质兜底与类型漂移。 | S |
| **3.7** | **CI 质量门禁与轻量前端测试（可选）**<br>• 新增 PR CI 工作流（Linux runner）：跑 `go vet`、`CGO_ENABLED=1 go test -race ./internal/...`、`govulncheck ./...`、`npx tsc --noEmit`、`npm audit --omit=dev`；<br>• 若拍板 **D8 = A**，引入 Vitest 仅为 `src/frontend/src/utils/` 与 `hooks/` 编写纯逻辑单测；<br>• 补齐 `cmd/desktop` 的 `OpenExternalURL` 白名单单测。 | **D8** | [`.github/workflows/`](file:///home/antigravity/RobertCXC/FaCai/.github/workflows)、[`src/frontend/package.json`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/package.json)、[`src/cmd/desktop/app.go`](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/app.go) | 将竞态、类型与 CVE 检查自动化，防止未来再次失控。 | M |

### 3.2 依赖关系
- **前置门控**：阶段 2 已稳定交付；各项按对应决策编号（**D2–D8**）授权后才实施。
- **内部协同**：`3.1` 与 `3.3` 均涉及 SQLite Schema 升级（`PRAGMA user_version: 3 → 4`），强烈建议**合并为同一次 Schema v4 迁移**，避免版本号频繁跳升；其余 `3.2`、`3.4`、`3.5`、`3.6`、`3.7` 彼此完全独立，可按需挑选。

### 3.3 验证方式
1. **Schema 迁移与性能基准验证（针对 `3.1`/`3.3`）**：
   - 复制真实历史 `screener.db`（v3）到临时目录验证自动升级至 v4 的幂等性与数据无损；
   - 新增 `BenchmarkComputeAppearanceSnapshot` 验证 `100+` 次历史运行下的查询耗时对比；
   - 验证非周一运行周二/周三见在本地缓存命中后的外部请求次数与耗时。
2. **口径对照验证（针对 `3.2`/`3.5`）**：
   - 对比 TradingView 单次宽扫描与原 8 次扫描的命中标的集合 diff；
   - 复跑 `test/golden/` 确认 `weekly_breakout` 调整未破坏既有对拍样本（或显式记录预期差异并同步更新 Golden）。
3. **常规门禁 + 全端总门禁（必跑）**：
   - `CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=1 go test -race -count=1 ./...`、`npx tsc --noEmit`、`npm run build:pages`；
   - 根目录执行 **`./build.ps1`（以及发版前 `./Release.ps1`）全部通过**。

### 3.4 回滚思路
- **非 Schema 项（`3.2`/`3.4`/`3.5`/`3.6`/`3.7`）**：均为向后兼容改动，直接 `git revert <commit>` 并重跑 `./build.ps1` 即可完整回滚。
- **涉及 Schema v4 项（`3.1`/`3.3`）**：
  - 迁移设计坚持**纯增量向后兼容**（只增新表/新可空列/新索引，不删改 v3 原有列）；
  - 升级前务必备份 `screener.db`（桌面端位于 `os.UserConfigDir()/GiveMeMoney/`，Web 端位于 `APP_DATA_DIR` / `./data`）；
  - 若需回退至 v3 代码，直接恢复升级前备份的 `screener.db` 即可无损回到原状态。

### 3.5 建议的 Git 提交粒度
- 每个可选优化独立分支、按「功能 + 测试 + 文档」控制为 1–2 个中文详细 Commit：
  - `feat(db,market): 新增 SQLite v4 收盘日线与 F10 概念持久化缓存并补齐上榜统计索引`（3.1 + 3.3，含 `doc/architecture.md` 更新）
  - `perf(screener,longbridge): 合并美股 TradingView 宽扫描、接入 Yahoo 限速并优化自选失败回退`（3.2）
  - `perf(frontend): 工作区 Tab 切换保活并消除表单校验双发与嵌套行情并发`（3.4）
  - `fix(screener,market): 修正周线假期短周折算与盘中交易日历边界`（3.5）
  - `refactor(market,frontend): 清理新浪快照兜底并按域整理前端类型定义`（3.6）
  - `ci(test): 新增 PR 竞态/类型/漏洞扫描流水线并补充前端纯函数单测`（3.7）
