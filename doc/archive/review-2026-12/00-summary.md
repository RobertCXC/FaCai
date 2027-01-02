> [!WARNING]
> **历史归档文档（2026-12-30 重构前基线 `b055784`）**：本文中的文件行数、未拆分单体与部分缺陷已由后续重构修复（见 [归档说明](./README.md)）。请以当前源码与 [`doc/architecture.md`](../../architecture.md) 为准。

# FaCai 全仓系统性体检汇总报告

- **审查 Commit Hash**：`b055784716c2b9ef436577fac88a11d525b0846b`（`b055784`，合入 01/02/03 报告后的最新提交；经 `git diff --stat e27e2ad..HEAD` 核验，与三份子报告审查的源码基线 `e27e2ad5b41a23440d4452bb4090ad2393a535ee` 相比**源码零变更**，仅新增 `doc/review/01..03`）
- **审查日期**：`2026-12-30`
- **对照基线文档**：[`AGENTS.md`](file:///home/antigravity/RobertCXC/FaCai/AGENTS.md)、[`doc/architecture.md`](file:///home/antigravity/RobertCXC/FaCai/doc/architecture.md)、[`doc/api-contract.md`](file:///home/antigravity/RobertCXC/FaCai/doc/api-contract.md)
- **子报告完备性核查**：三份专项审查报告**全部齐备（无缺失）**：
  1. [`doc/review/01-code-quality.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/01-code-quality.md)（全仓代码质量、架构红线合规与安全审查）
  2. [`doc/review/02-market-api-catalog.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/02-market-api-catalog.md)（外部数据源与行情接口台账、字段瘦身、请求浪费与数据一致性）
  3. [`doc/review/03-frontend-reuse.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/03-frontend-reuse.md)（前端组件与后端行情适配层重复度与抽象评估）
- **验证边界与「未验证」声明**：
  - **已实测验证**：`CGO_ENABLED=0 go vet ./internal/...`、`CGO_ENABLED=0 go test -count=1 ./internal/...`、分包 `-cover`、`CGO_ENABLED=1 go test -race -count=1 ./internal/...`（由 `01` 在同源码基线执行，本汇总亦直接复核了关键缺陷源码行号）。
  - **未验证**：`staticcheck`、`govulncheck`、`jscpd`、`knip`、`tsc --noEmit`（当前环境未安装且 `src/frontend/node_modules`、`src/frontend/dist` 不存在，遵照规则未强行安装或构建）；依赖 [`src/embed.go:8`](file:///home/antigravity/RobertCXC/FaCai/src/embed.go#L8) 静态资源的 `cmd/server` / `cmd/desktop` 全量编译及 `cmd/server` 测试；以及所有外部行情上游的线上实时响应、未解析冗余字段与限流阈值。

---

## 一、总体评分（1–5 分）

> 结论先行：**底座扎实，表层失控**。项目的技术选型与架构红线（纯 Go 零 CGO、Wails 严格隔离在 `cmd/desktop`、唯一 `src/embed.go`、回环随机 Token 与 CORS 白名单、SQLite WAL + 读写分离、`FlexFloat` 与 Golden 算法对拍）执行得相当规范；作者感到的「失控」，主要源于后期纵向快速叠加「周二见 / 周三见 / 题材复盘」时缺乏横向抽取，导致 HTTP Handler、前端巨型工作台和外部行情缓存出现明显膨胀与漂移。

| 维度 | 评分 | 核心依据（含证据） |
| :--- | :---: | :--- |
| **可维护性** | **2.5 / 5** | 生产源码 `92` 文件共 `43,954` 行（`01` §1.1），但头部出现 5 个 `1,009–2,525` 行巨型前端组件（[`TuesdayWorkspace.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx) 自重复 `340` 个 8 行窗口，`03` §1.1）与 2 个 `411–451` 行后端刷新 Handler（[`tuesday_handlers.go:253-703`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L253-L703)、[`wednesday_refresh.go:48-458`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L48-L458)）；`market/` 内存在 `12+` 处 HTTP 请求样板与 `5` 处并发池重复（`03` §4.1），且夹杂策略过滤逻辑（[`us.go:23-40,91-198`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L23-L40)）。 |
| **正确性** | **3.5 / 5** | 核心架构红线 11 项中 9 项完全通过、2 项仅有局部瑕疵（`01` §三），7 套选股策略有 Python Golden 对拍保障。扣分项集中在已证实的真 Bug 与口径偏差：`LONGPORT_REGION` 漏读（[`credentials.go:97`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L97)）、`ThemeReviewWorkspace` 双 `useEffect` 自更新环路（[`ThemeReviewWorkspace.tsx:313-408`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L313-L408)）、周三见题材同步遗漏（[`App.tsx:623-633,1052-1060`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L623-L633)）、`toAshareTxSymbol` 北交所前缀冲突（`01` A.1#5 / `03` §0#4）、周二见 `09:25` 前误锁除权基准（[`tuesday_handlers.go:495-529`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L495-L529)）、周三见非周一剪枝偏差（[`wednesday.go:976-995`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L976-L995)）及 3 处 `-race` 失败。 |
| **性能（含网络与资源效率）** | **2.5 / 5** | 批跑 K 线去重、美股 30m 向下切片与 SQLite 读写分离设计良好，但存在 4 类高量级浪费与阻塞：① 非周一补跑周二/周三见触发 `~5,000` 次并发日线请求且交易时段无缓存（[`tuesday.go:702-747`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L702-L747)、[`cache.go:122-126`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/cache.go#L122-L126)）；② F10 概念缓存割裂、无界增长且 `wednesday_refresh.go:556-565` **持写锁等待外部 HTTP I/O**；③ `Server.refreshMu` 粗粒度全局锁持锁做外网拉取（[`server.go:55`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L55)），`TaskManager.tasks` 只增不减（[`task_manager.go:136`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go#L136)）；④ 前端轮询无 `document.hidden` 暂停、双定时器/切 Tab 重复拉取，及 [`appearances.go:407-418`](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go#L407-L418) 全表扫描。 |
| **可测试性** | **3.0 / 5** | `internal/theme`（`95.6%`）、`internal/screener`（`87.3%`）、`internal/db`（`75.3%`）、`internal/market`（`74.5%`）单测基础扎实；但 `internal/api` 仅 `58.8%`、`internal/longbridge` 仅 `59.0%`，`internal/config` / `cmd/desktop` / `src/frontend` / `test/integration` 均为 **0%**（`01` §1.5 & A.5），且 `-race` 未接入构建门禁、`cmd/server` 测试强依赖预构建 `frontend/dist`。 |

---

## 二、Top 10 最该先修的问题（交叉去重，按「收益 / 风险」排序）

> 排序规则：**真 Bug / 低风险速赢**排在最前，其次为**高频网络浪费与内存/锁风险**，随后为**根治失控感的结构性拆分与性能/测试底座建设**。

| 排名 | 问题与影响 | 来源交叉引用 | 核心证据（文件路径:行号） | 风险 / 收益 / 工作量 |
| :---: | :--- | :--- | :--- | :--- |
| **1** | **长桥 `LONGPORT_REGION` 环境变量漏读 + 3 处 `go test -race` 测试数据竞争**<br>按 `.env.example` 配置国内直连实际不生效（默认走海外端点）；3 处并发 stub 计数器未加原子保护导致 `go test -race` 直接失败、竞态检测流水线长期失明。 | `01` A.1#1,#2<br>`02` §8.1#1 | [`credentials.go:97`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L97) vs [`.env.example:13`](file:///home/antigravity/RobertCXC/FaCai/.env.example#L13)；[`p2_test.go:452-454`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/p2_test.go#L452-L454)、[`themes_enrich_test.go:32-38`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/themes_enrich_test.go#L32-L38)、[`tuesday_test.go:47-50`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday_test.go#L47-L50) | 风险：**极低**<br>收益：**极高**<br>工作量：**S** |
| **2** | **前端 3 处高发交互 Bug：`useEffect` 自更新清空行情、周三见加题材不同步、`toAshareTxSymbol` 北交所前缀冲突**<br>行内编辑题材标的信息会清空价格列并重拉行情、概念拉取循环触发；周三见加入题材后 `user_themes` 徽标不刷新；三份 `toAshareTxSymbol` 拷贝对 `8`/`4`/`92`（北交所）与 `90`（沪 B）映射互相冲突。 | `01` A.1#3,#4,#5<br>`03` §0#4, §2.2 | [`ThemeReviewWorkspace.tsx:313-349,351-408,553`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L313-L349)；[`App.tsx:623-633,1052-1060`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L623-L633)；[`TuesdayWorkspace.tsx:104-110`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L104-L110)、[`WednesdayWorkspace.tsx:85-91`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L85-L91)、[`ThemeReviewWorkspace.tsx:73-77`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L73-L77) | 风险：**极低**<br>收益：**极高**<br>工作量：**S** |
| **3** | **F10 核心概念缓存割裂、无界内存泄漏与「持写锁等待外部 HTTP I/O」（含 `TaskManager.tasks` 无界增长）**<br>选股/周二/周三见绕过缓存每次重复打东财 F10 数百至上千次；`Server.conceptsCache` 无 TTL 无上限、不缓存空值，且**复核发现 [`wednesday_refresh.go:556-565`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L556-L565) 在 `conceptsMu.Lock()` 期间消费 `resCh`（阻塞所有并发概念查询直至外网 HTTP 完成）**；`TaskManager.tasks` 永不清理历史条目。 | `01` A.1#6<br>`02` §5#2, §6#2<br>（本汇总复核补充锁持 I/O） | [`server.go:57`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L57)、[`wednesday_refresh.go:502-565`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L502-L565)、[`f10.go:23-73`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L23-L73)、[`themes_enrich.go:47`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/themes_enrich.go#L47)、[`task_manager.go:136`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go#L136) | 风险：**低**<br>收益：**极高**<br>工作量：**S–M** |
| **4** | **周二见 / 周三见核心业务时序与边界缺陷（除权锁死、2s 过短超时、历史剪枝偏差）**<br>① 周二见 `tue_high` 前复权同步位于 `09:25` 拦截之前，盘前刷新会提前写入 `tue_high_qfq_date = todayStr`，导致开盘后除权未生效（推断）；② 历史日线拉取外层 `2s` 超时短于内部 `5s×2+10s`，易丢数据；③ 周三见非周一按**运行当日**成交额剪枝 TopN，会误淘汰周一放量标的。 | `02` §7.2#1, §7.3#3, §8.1#3 | [`tuesday_handlers.go:211,495-529,620`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L495-L529)；[`wednesday.go:976-995`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L976-L995)（对比 [`tuesday.go:706-747`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L706-L747)） | 风险：**低**<br>收益：**高**<br>工作量：**S–M** |
| **5** | **前端行情轮询重复与后台空转：缺 `document.hidden` 暂停、双定时器 + `hasMissingLiveQuote` 双重拉取、切 Tab 卸载重拉**<br>最小化窗口或切走标签页仍持续高频请求；周二/周三见刷新后若遇停牌股会立刻全池二拉实时行情，且两套定时器重叠；抽离 `useLiveQuotes` + `useAutoRefresh` 可一次性止血并减重 ~215 行。 | `02` §6#3,#4,#5<br>`03` §2.1 | [`ThemeReviewWorkspace.tsx:401-417`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L401-L417)、[`WednesdayWorkspace.tsx:968,1038-1045,1182-1196`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L1182-L1196)、[`TuesdayWorkspace.tsx:428,493-499,620-633`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L620-L633)、[`App.tsx:673-816`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L673-L816) | 风险：**低**<br>收益：**高**<br>工作量：**M** |
| **6** | **后端 HTTP Handler 承载 400+ 行复杂状态机与 `refreshMu` 粗粒度全局锁阻塞**<br>交易日历切割、并发拉 K 线、前复权对齐与双窗口写库全堆在 `api` Handler 中，且全程持有 `s.refreshMu.Lock()`，一笔历史补算会全局阻塞所有周二/周三见刷新；同时也直接拉低 `internal/api` 单测覆盖率至 `58.8%`。 | `01` A.2#7, A.2#10, A.5#1-#2 | [`tuesday_handlers.go:253-703`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L253-L703)、[`wednesday_refresh.go:48-458`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L48-L458)、[`server.go:55`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L55) | 风险：**中**<br>收益：**极高**<br>工作量：**L** |
| **7** | **前端巨型单体与块级复制失控：`TuesdayWorkspace`（2,525 行 / 340 自重复）、`ResultsTable`/`BatchDashboard` 双胞胎与三套历史侧栏**<br>三大工作台 + `App.tsx` + `BatchDashboard` 合计超 8,500 行，局部编辑触发整页重渲染、同类功能改一处漏三处；按 `03` 清单拆分骨架与窗口表预计可削减 **`~2,300+` 行**重复代码。 | `01` A.2#9<br>`03` §0#1-#3, §1.1, §6.2 | [`TuesdayWorkspace.tsx:1198-2519`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L1198-L2519)、[`WednesdayWorkspace.tsx:248-818,1747-2107`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L248-L818)、[`ResultsTable.tsx:82-723`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ResultsTable.tsx#L82-L723)、[`BatchDashboard.tsx:79-982`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx#L79-L982)、[`TuesdayHistorySidebar.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayHistorySidebar.tsx) vs [`WednesdayHistorySidebar.tsx`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayHistorySidebar.tsx) | 风险：**中**<br>收益：**极高**<br>工作量：**L** |
| **8** | **非周一历史回溯 ~5,000 次 N+1 日线请求 & 美股 TradingView 8 次并发 POST / Yahoo 12 并发无全局限流**<br>全仓最大外部流量瓶颈与限流/雪崩源头：A 股交易时段 `ashareDailyCache` 完全失效，非周一补跑发数千次日线；美股批跑并发 8 次打 TradingView、12 路打 Yahoo 撞 429 后瞬间全量打向长桥触发 `459101`（推断）。 | `02` §5#1,#3, §6#1,#6, §8.1#2 | [`tuesday.go:702-747`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L702-L747)、[`cache.go:122-126`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/cache.go#L122-L126)、[`batch.go:556-610,693`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L556-L610)、[`us.go:298-361`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L298-L361) | 风险：**中**<br>收益：**极高**<br>工作量：**M–L** |
| **9** | **`internal/market` 样板重复、策略职责越界、冗余字段与遗留死代码**<br>`12+` 处 HTTP/Decode（多数缺 `io.LimitReader`）与 `5` 处并发池重复；`us.go`/`kline.go` 硬编码选股黑名单、策略筛选条件与 `7%` 止损；东财 `clist`/`kline` 等存在 `25%–80%` 可裁剪冗余字段；`intraday.go` 整套分时 3 级链路生产 0 调用，且与 `tuesday.go`/`weekly.go` 存在跨包重复函数。 | `01` A.2#8, A.2#10<br>`02` §4, §7.4, §8.1#4, §9#5<br>`03` §0#5, §4.1 | [`us.go:23-40,91-198`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L23-L40)、[`kline.go:111-202,254`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L111-L202)、[`ashare.go:20-21,268-294,1101`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L20-L21)、[`intraday.go:26-47,112-181`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L112-L181)、[`tuesday.go:146-201`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L146-L201) | 风险：**低–中**<br>收益：**高**<br>工作量：**M** |
| **10** | **数据库与退出链路隐患 + 测试盲区补齐（`appearances` 全扫、`ImportThemes` 手动事务、`os.Exit(1)` 绕过 `defer`、空白集成测试）**<br>`appearances.go` 未过滤 `symbol` 且 `substr(created_at,1,10)` 失效索引，随运行历史积累延迟线性恶化；`ImportThemes` 手写 `BeginTx` 非 `defer` 回滚存在写锁悬空风险；`cmd/server` 启动失败 `os.Exit(1)` 跳过 `database.Close()`；`config`/`desktop`/`frontend`/`test/integration` 零覆盖。 | `01` A.2#11, A.3#12,#13, A.5 | [`appearances.go:407-418`](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go#L407-L418)、[`themes.go:1184-1195`](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/themes.go#L1184-L1195)、[`cmd/server/main.go:180-185`](file:///home/antigravity/RobertCXC/FaCai/src/cmd/server/main.go#L180-L185)、[`internal/config/config.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go) | 风险：**低–中**<br>收益：**高**<br>工作量：**M** |

---

## 三、「失控」根因判断

综合三份报告的定量指标与代码演进痕迹（**推断**），作者之所以感到代码「有点失控」，并不是底层架构选型失败，而是以下 **4 种结构性债务叠加** 导致的体感放大：

1. **纵向「复制-改写」驱动新功能，横向抽象长期缺席（推断）**
   - 当业务从「趋势选股」扩展到「多策略共振」「周二见」「周三见」「细分领域复盘」时，最高效的短期做法是整块复制并微调：
     - `TuesdayWorkspace.tsx` 内部把窗口工具栏与表格复制 3 份（`340` 重复窗口，`03` §1.1）；
     - `WednesdayWorkspace.tsx` 与 `TuesdayWorkspace.tsx`、`WednesdayHistorySidebar.tsx` 与 `TuesdayHistorySidebar.tsx`（相似度 `88.2%`）、`ResultsTable.tsx` 与 `BatchDashboard.tsx`（`225` 重复窗口）形成大面积镜像拷贝；
     - 后端 `tuesday.go` 与 `wednesday.go` / `market/intraday.go` / `market/kline.go` 同样复制了分时槽、周线重采样与并发拉 K 线逻辑（`01` A.2#10、`02` §7.4）。
   - **后果**：同一语义（如 `toAshareTxSymbol`、金额格式、概念富化）出现 3–4 个分叉版本，开始出现悄悄漂移（北交所前缀冲突、周三见漏刷新题材），每次改需求都必须靠记忆「同步改几处」。
2. **HTTP 接口层（`internal/api`）与顶层页面（`*Workspace.tsx` / `App.tsx`）沦为「胶水黑洞」**
   - 本应下沉到 `screener` 领域层的盘中/盘后时间切割、前复权同步与双窗口转移状态机被直接堆进 `tuesday_handlers.go`（451 行）和 `wednesday_refresh.go`（411 行）；而前端 `useState`、轮询 `AbortController`、导出、过滤与上千行 JSX 全部塞在单个工作台组件中（`1,864–2,525` 行）。
   - 同时 `internal/market` 反向混入策略条件（`BuildTradingViewPayload`、`usBlacklist`、`lc*0.93`），形成「领域边界上下渗透」。
3. **缓存与请求治理呈「点状打补丁」，缺少统一策略**
   - 存在至少 5 套各自独立的缓存（`ashareDailyCache`、`usDailyCache`、`Server.conceptsCache`、`KlineModal` Map、`ThemeReviewWorkspace` `conceptsMap`），导致 F10 在不同入口冷热割裂、空值反复打上游、`conceptsMu` 持写锁等 I/O，以及前端双定时器与切 Tab 重拉叠加请求。
4. **自动化回归防护网在关键薄弱环节留白**
   - `tsconfig.json:15-16` 关闭了 `noUnusedLocals`/`noUnusedParameters`，`go test -race` 未纳入 `./build.ps1` 与 CI，`internal/config`、`src/frontend`、`test/integration` 覆盖率为 0，使复制漂移与副作用 Bug 只能在实盘使用中暴露。

---

## 四、真问题 vs 个人项目可接受的取舍（附杂项）

> 遵循「不堆吹毛求疵、不过度工程化」原则，以下内容**明确建议保持现状或顺手清理**，不列入主重构负担：

### 4.1 个人项目可接受的取舍（维持现状）
- **前端不引入重型框架**：不强上 Redux / Zustand / TanStack Table；看板仅 4 个核心工作区，轻量自定义 Hook + 无业务原子组件即可控（`03` §0）。
- **后端不引入 ORM / OpenAPI 代码生成**：手写 SQL 与 JSON DTO 对单人演进足够高效；`types/screener.ts:286` 保留 `StockRow` 的 `[key: string]: unknown` 兼容动态策略列属合理折中（`01` A.4）。
- **继续采用免费非官方多源主备行情架构**：腾讯/东财/Yahoo v8 + 长桥兜底通过 `Endpoints` 注入可完整离线单测，是个人看板性价比最优解；无需强迁付费/严格限流官方 API（`02` §5#4, §8.2）。
- **`PagesApp.tsx` 静态模式独立计算周线/MA/上榜统计**：为支持无后端 GitHub Pages 静态快照，[`staticExport.ts:67-165`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L67-L165) 与 [`kline.go:109-249`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L109-L249) 双端实现属合理跨运行时权衡（`03` §0）。
- **单处复杂交互不强行抽象**：[`KlineModal.tsx:134-322`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/KlineModal.tsx#L134-L322) 的 K 线预加载、[`ThemeMindMap.tsx:76-140`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeMindMap.tsx#L76-L140) 的缩放平移均仅一处使用，就地保留更清晰（`03` §0）。
- **保留与 Python Golden 对齐的既有语义**：`Bar.Volume` 腾讯科创板股/主板手差异（[`types.go:63-65`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L63-L65)）与 `Lite` 实时后端沿用腾讯全量解析（更稳且含时间戳）再精简下发（`02` §8.2）。
- **数据合规提示（仅提醒）**：非官方公开行情接口无 SLA，**仅限个人本地研究使用，切勿开放未鉴权公网多人访问**（`01` §四.3）。

### 4.2 杂项（低优先级微瑕疵，阶段 1 顺手带过即可）
- 死代码清理：未被引用的 [`client.ts:137`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L137) `saveCSVWithBOM`、不可达的 [`tuesday.go:940-943`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L940-L943) `"Z"` 判断、[`types.go:132,134,140-141`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L132) 4 个永空 `USSnapshot` 字段、仅测试调用的 [`ashare.go:304`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L304) `fetchTencentSnapshots`（`01` A.3#14、`02` §9#2,#5）。
- 细微健壮性与去重：[`liveQuotes.ts:124-141`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts#L124-L141) JSONP 超时清理置空回调防 `ReferenceError`；[`staticExport.ts:212-222`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L212-L222) 复用 [`client.ts:124-135`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L124-L135) 的下载辅助函数；[`client.ts:41-55`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L41-L55) 手写 `WailsAppBridge` 与 `wailsjs/go/main/App.d.ts` 对齐；[`market/types.go:51,428-438`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L51) 与 `longbridge`/`screener` 对齐 `newYorkLoc` 兜底及 `roundToEven` 实现（`02` §9#1,#3,#4、`03` §3 & §5）。
- 轻微工程打磨：开启 `tsconfig.json:15-16` `noUnusedLocals` 并清理两处 `eslint-disable`；`ThemeReviewWorkspace.tsx` 3 处三态下拉框可抽小组件 `<GeneTagSelects />`；`types/screener.ts`（902 行）可待继续扩展时再按域拆分（`01` A.3#14、`03` §5）。

---

## 五、「待决策」清单（需要作者拍板的点）

以下 8 项涉及业务口径、存储形态或投入边界，建议作者在启动阶段 2/3 前逐项拍板：

| # | 待决策问题 | 可选方案与权衡 | 推荐建议 | 依据来源 |
| :---: | :--- | :--- | :--- | :--- |
| **D1** | **是否删除 `internal/market/intraday.go` 分时 3 级链路（`day/query` + `trends2` + `klt=5`）？** | **A. 直接删除**（减少 ~400 行维护面，当前生产 0 调用）<br>**B. 保留**（若未来计划开发分时量比/同分钟对比策略） | 若近半年无分时策略计划，推荐 **A（删除）**，保留 `git` 历史随时可找回。 | `02` §10#1<br>[`intraday.go:112-181`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L112-L181) |
| **D2** | **是否新增本地 SQLite 缓存表（A 股近 30~60 日收盘日线 + F10 概念 7 天表）？** | **A. 落库缓存（Schema v4）**：彻底消灭非周一补跑 ~5,000 次外网日线请求与跨重启重复 F10 请求，代价是新增 1~2 张缓存表与收盘同步逻辑。<br>**B. 仅内存 TTL 缓存**：改动极小，但重启失效且无法消除非周一历史回溯流量。 | **强烈推荐 A（先落 F10 表 + 日线增量缓存）**，是全仓性能收益最大的一步。 | `02` §5#1,#2, §10#2 |
| **D3** | **「周三见」非周一/历史周运行时的 TopN 剪枝口径是否对齐「周二见」？** | **A. 对齐周二见**：先全市场拿短日线再按**真实周一成交额**截 TopN（准确，不误杀周一放量股；若配合 D2 几乎零额外耗时）。<br>**B. 维持现状**：继续按运行当日成交额剪枝（快，但口径有偏差）。 | 推荐 **A**（若同步做 D2 则准确性与速度兼得；不做 D2 也建议至少放宽预剪枝池如 `topN×2`）。 | `02` §7.3#3, §10#3<br>[`wednesday.go:976-995`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L976-L995) |
| **D4** | **前端工作区 Tab 切换是否改为保活（`hidden` 隐藏而非条件卸载）？** | **A. `hidden` 保活**：切 Tab 不丢滚动位置/筛选态，也不再重复触发 `/refresh` 和实时行情；DOM 常驻略增内存。<br>**B. 维持条件卸载**：仅加 10s 内缓存去重防抖。 | 推荐 **A（配合 `document.hidden` 与失活 Tab 暂停定时器）**，个人桌面端内存开销可忽略，体验提升明显。 | `02` §6#5, §10#4<br>[`App.tsx:673-816`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L673-L816) |
| **D5** | **新浪财经二级快照兜底（`getHQNodeData`）是否精简移除？** | **A. 移除**：腾讯 + 东财已双源覆盖；新浪串行 49 页慢、缺核心字段且**不含北交所**（周二见降级会错位）。<br>**B. 保留**：仅限普通选股极端兜底，周二见禁用新浪。 | 推荐 **A（移除）** 或至少对 `FetchAShareTopTurnover` 显式禁用新浪，避免北交所占坑失真。 | `02` §7.3#4, §10#5<br>[`ashare.go:761-768`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L761-L768) |
| **D6** | **美股批跑 `RunUSBatch` 是否将 8 次 TradingView POST 合并为 1 次宽扫描 + Go 内存过滤？** | **A. 合并为 1 次**：大幅降低 HTTP 429 封禁概率并提速。<br>**B. 维持现状**：保持各策略独立排序 `range:[0,300]`，仅加并发限速/退避。 | 推荐先实测一次宽扫描的 `totalCount` 与原 8 次结果集 diff；若无截断风险选 **A**，否则选 **B + 降低并发至 2**。 | `02` §5#3, §6#6, §10#6<br>[`batch.go:556-610`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L556-L610) |
| **D7** | **`Lite` 实时行情是否仍以腾讯为主源，及 `weekly_breakout` 假期周折算是否修正？** | ① `Lite` 实时切东财可省 ~83% 流量但缺时间戳，维持腾讯更稳；② `patterns.go:956-962` 假期/停牌短周会被 `5/BarDays` 误放大（修改后需同步评估是否影响 Golden 样本）。 | ① 建议 `Lite` **维持腾讯主源**；② 建议在 `weekly_breakout` 仅对「末周所属周日历未过周五」执行折算，并回归 `test/golden/`。 | `02` §4, §7.4#2, §8.2<br>[`patterns.go:956-962`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L956-L962) |
| **D8** | **前端自动化测试投入边界：是否引入轻量 Vitest？** | **A. 引入 Vitest（仅测纯工具与 Hook）**：覆盖 `format`/`stockCode`/`colorScheme`/`useLiveQuotes`/`useTableSelection`，几乎零维护成本。<br>**B. 不引入**：仅靠 `tsc --noEmit` + Go 端全链路集成测试。 | 推荐 **A（严格限定只测 `utils/` 与 `hooks/`，不写脆弱的 DOM 快照测试）**，投入产出比最高。 | `01` A.5#6<br>`03` §6.1 |

> 后续分阶段执行方案、任务依赖、验证命令、回滚策略与 Git 提交粒度，详见配套文档：[`doc/review/04-refactor-roadmap.md`](file:///home/antigravity/RobertCXC/FaCai/doc/review/04-refactor-roadmap.md)。
