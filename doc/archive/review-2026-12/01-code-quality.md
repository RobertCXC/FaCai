> [!WARNING]
> **历史归档文档（2026-12-30 重构前基线 `e27e2ad`）**：本文中的文件行数、竞态问题与部分结构评价已被后续重构取代（见 [归档说明](./README.md)）。请以当前源码与 [`doc/architecture.md`](../../architecture.md) 为准。

# FaCai 全仓代码质量、架构合规与安全审查报告

- **审查基线 Commit**: `e27e2ad5b41a23440d4452bb4090ad2393a535ee` (`e27e2ad`, 提交时间 `2026-12-30 07:11:17 +0000`)
- **审查日期**: `2026-12-30`
- **对照基线文档**: [AGENTS.md](file:///home/antigravity/RobertCXC/FaCai/AGENTS.md)、[doc/architecture.md](file:///home/antigravity/RobertCXC/FaCai/doc/architecture.md)、[doc/api-contract.md](file:///home/antigravity/RobertCXC/FaCai/doc/api-contract.md)
- **环境与工具说明**:
  - 已执行：`go vet ./internal/...`（`CGO_ENABLED=0` 通过）、`go test -count=1 ./internal/...`（`CGO_ENABLED=0` 全部测试包通过；`internal/config` 无测试文件）、`go test -count=1 -cover`（分包实测）、`go test -race -count=1 ./internal/...`（`CGO_ENABLED=1` 检出 3 处数据竞争失败，详见维度 A）、以及基于 Python / `rg` 的静态盘点。
  - **未验证（环境工具或产物缺失，按规则未强行安装/构建）**：
    - `staticcheck`、`govulncheck`、`jscpd`、`knip`、`golangci-lint`、`tsc`：当前环境未安装，且 [src/frontend/node_modules](file:///home/antigravity/RobertCXC/FaCai/src/frontend) 与 [src/frontend/dist](file:///home/antigravity/RobertCXC/FaCai/src/frontend) 不存在，因此 `tsc --noEmit` 与依赖 [src/embed.go](file:///home/antigravity/RobertCXC/FaCai/src/embed.go#L8) 的 `./cmd/server`、`./cmd/desktop` 编译及 `cmd/server` 测试均处于**未验证**状态（报错：`pattern all:frontend/dist: no matching files found`）。
    - `CGO_ENABLED=0 go test -cover ./internal/...` 全量连跑在 `internal/config` 因无测试且工具链缺少 `covdata` 报错退出；改按包逐一运行获取了全部有测试包的覆盖率。

---

## 一、全仓盘点

### 1.1 文件与代码规模

- **Git 跟踪文件总数**: `156` 个
  - 按扩展名分布：`.go` 80、`.tsx` 23、无扩展名 12、`.json` 12、`.ts` 10、`.md` 4、`.ps1` 3、`.js` 2、其余（`.example` / `.yml` / `.png` / `.ico` / `.manifest` / `.html` / `.md5` / `.css` / `.mod` / `.sum`）各 1。
- **源码文件规模**（排除 `test/golden/` 固定样本与 `package-lock.json`）：
  - 源码文件共 `117` 个：**生产源码 `92` 个（`43,954` 行）**，**测试源码 `25` 个（`9,728` 行）**，测试/生产代码行数比约为 `22.1%`。

### 1.2 文件行数 Top 20（生产源码）

> 注：若计入测试文件，[src/internal/market/market_test.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go)（`1,311` 行）与 [src/internal/screener/wednesday_test.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday_test.go)（`847` 行）分别位列全代码第 7 位与第 17 位。

| 排名 | 行数 | 文件路径 | 职责/备注 |
|---:|---:|---|---|
| 1 | 2,525 | [TuesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx) | 周二见工作台（巨型组件） |
| 2 | 2,113 | [WednesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx) | 周三见工作台（巨型组件） |
| 3 | 1,864 | [ThemeReviewWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx) | 细分领域复盘工作台（巨型组件） |
| 4 | 1,495 | [themes.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/themes.go) | 题材 CRUD、关联、导入事务 |
| 5 | 1,427 | [runs.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/runs.go) | 选股/批次读写、共振计算、JSON 清洗 |
| 6 | 1,392 | [tuesday.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go) | 周二见冻结与双窗口实时评估 |
| 7 | 1,252 | [patterns.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go) | VCP / 口袋支点 / N字 / EP-HTF / 周突破 |
| 8 | 1,172 | [ashare.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go) | A 股全市场快照、K 线、板块映射 |
| 9 | 1,147 | [wednesday.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go) | 周三见核心选股与日历解析 |
| 10 | 1,072 | [task_manager.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go) | 后台任务槽、SSE 广播与 4 路 runner |
| 11 | 1,071 | [App.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx) | 根状态编排、全局 Modal 与 SSE 管理 |
| 12 | 1,009 | [BatchDashboard.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx) | 多策略共振与子策略Tab面板 |
| 13 | 902 | [screener.ts](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/types/screener.ts) | 前端全部 DTO 与预设常量 |
| 14 | 871 | [batch.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go) | A 股/美股单及批量策略编排 |
| 15 | 852 | [KlineModal.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/KlineModal.tsx) | 交互式日/周 K 线弹窗与预加载 |
| 16 | 835 | [appearances.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go) | 30 交易日上榜统计与历史查询 |
| 17 | 801 | [tuesday.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/tuesday.go) | 周二见运行记录持久化与窗口3合并 |
| 18 | 759 | [tuesday_handlers.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go) | 周二见路由与实时刷新/回溯状态机 |
| 19 | 758 | [ThemeImportModal.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeImportModal.tsx) | AI 题材批量导入弹窗与内置 Prompt 模板 |
| 20 | 724 | [ResultsTable.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ResultsTable.tsx) | 单策略结果表筛选、排序与导出 |

### 1.3 函数长度 Top 20

#### Go 生产函数 Top 20（按函数体总行数）

| 排名 | 行数 | 位置 | 函数名 |
|---:|---:|---|---|
| 1 | 522 | [tuesday.go:464-985](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L464-L985) | `RunTuesdayFreezeWithClock` |
| 2 | 451 | [tuesday_handlers.go:253-703](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L253-L703) | `(*Server).handleRefreshTuesdayRun` |
| 3 | 424 | [batch.go:448-871](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L448-L871) | `RunUSBatch` |
| 4 | 417 | [appearances.go:275-691](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go#L275-L691) | `(*DB).computeAppearanceSnapshot` |
| 5 | 411 | [wednesday_refresh.go:48-458](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L48-L458) | `(*Server).handleRefreshWednesdayRun` |
| 6 | 356 | [wednesday.go:792-1147](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L792-L1147) | `RunWednesdayScreening` |
| 7 | 338 | [themes.go:1158-1495](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/themes.go#L1158-L1495) | `(*DB).ImportThemes` |
| 8 | 320 | [batch.go:92-411](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L92-L411) | `RunAShareBatch` |
| 9 | 228 | [stage2.go:44-271](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/stage2.go#L44-L271) | `PrefilterAShare` |
| 10 | 214 | [quality.go:29-242](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/quality.go#L29-L242) | `EvaluateChartQuality` |
| 11 | 214 | [ashare.go:515-728](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L515-L728) | `(*Client).fetchEastmoneySnapshotsWithOpts` |
| 12 | 204 | [patterns.go:476-679](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L476-L679) | `EvaluateNPullback` |
| 13 | 203 | [patterns.go:683-885](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L683-L885) | `EvaluateEPHTF` |
| 14 | 197 | [tuesday.go:1156-1352](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L1156-L1352) | `EvaluateTuesdayWindow3Live` |
| 15 | 185 | [ashare.go:308-492](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L308-L492) | `(*Client).fetchTencentSnapshotsWithOpts` |
| 16 | 160 | [patterns.go:164-323](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L164-L323) | `EvaluateVCP` |
| 17 | 159 | [stage2.go:319-477](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/stage2.go#L319-L477) | `EvaluateAShareStage2` |
| 18 | 152 | [tuesday.go:1000-1151](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L1000-L1151) | `EvaluateTuesdayLive` |
| 19 | 146 | [wednesday.go:273-418](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L273-L418) | `resolveWednesdayWeekContext` |
| 20 | 146 | [patterns.go:327-472](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L327-L472) | `EvaluatePocketPivot` |

#### 前端组件与函数补充说明

前端的巨型体量主要体现在 **React 函数式组件体本身**（多以 `export const X: React.FC = ...` 定义，而非独立工具函数）：
- **巨型组件体**：`TuesdayWorkspace`（[287–2526](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L287-L2526)，`2,239` 行）、`WednesdayWorkspace`（[820–2114](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L820-L2114)，`1,294` 行）、`ThemeReviewWorkspace`（[120–1865](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L120-L1865)，`1,745` 行）、`App`（[63–1072](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L63-L1072)，`1,009` 行）、`BatchDashboard`（[66–1010](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx#L66-L1010)，`944` 行）、`KlineModal`（[109–853](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/KlineModal.tsx#L109-L853)，`744` 行）、`ResultsTable`（[55–725](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ResultsTable.tsx#L55-L725)，`670` 行）、`PagesApp`（[68–639](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/PagesApp.tsx#L68-L639)，`571` 行）、`ThemeImportModal`（[180–759](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeImportModal.tsx#L180-L759)，`579` 行）。
- **独立纯工具函数前 5 位**：`computeStaticAppearanceHistory`（`97` 行，[staticExport.ts:347-443](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L347-L443)）、`fetchTencentBatch`（`76` 行，[liveQuotes.ts:29-104](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts#L29-L104)）、`buildJsonExample`（`66` 行，[ThemeImportModal.tsx:32-97](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeImportModal.tsx#L32-L97)）、`buildKlineResponseFromStatic`（`64` 行，[staticExport.ts:102-165](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L102-L165)）、`buildAiPrompt`（`61` 行，[ThemeImportModal.tsx:118-178](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeImportModal.tsx#L118-L178)）。

### 1.4 依赖列表

- **Go 直接依赖**（[src/go.mod:3-11](file:///home/antigravity/RobertCXC/FaCai/src/go.mod#L3-L11)，Go 工具链 `1.26.0`）：
  1. `github.com/go-chi/chi/v5 v5.5.0`（HTTP 路由与中间件）
  2. `github.com/longbridge/openapi-go v0.34.0`（长桥 OpenAPI SDK；间接引入 `github.com/joho/godotenv v1.4.0`、`github.com/shopspring/decimal` 等）
  3. `github.com/shopspring/decimal v1.3.1`（长桥价格精度辅助）
  4. `github.com/wailsapp/wails/v2 v2.17.4`（桌面壳，仅 `cmd/desktop` 引入）
  5. `modernc.org/sqlite v1.64.0`（纯 Go SQLite 驱动，含 JSON1）
- **前端依赖**（[src/frontend/package.json:12-27](file:///home/antigravity/RobertCXC/FaCai/src/frontend/package.json#L12-L27)）：
  - **Runtime**: `react` (`^18.3.1`), `react-dom` (`^18.3.1`), `echarts` (`^5.5.1`), `lightweight-charts` (`^4.2.3`), `lucide-react` (`^0.469.0`)
  - **Dev**: `typescript` (`^5.6.3`), `vite` (`^6.0.5`), `@vitejs/plugin-react` (`^4.3.4`), `tailwindcss` (`^4.0.0`), `@tailwindcss/vite` (`^4.0.0`), `@types/react` (`^18.3.12`), `@types/react-dom` (`^18.3.1`)

### 1.5 测试覆盖概况

| 包/目录 | 覆盖率（`CGO_ENABLED=0`） | `-race`（`CGO_ENABLED=1`） | 现状说明 |
|---|---|---|---|
| `internal/theme` | `95.6%` | 通过 | 解析校验与文案逻辑覆盖高 |
| `internal/screener` | `87.3%` | **失败**（2 处） | Golden 算法对拍扎实，但测试 stub 并发写入存在竞态 |
| `internal/db` | `75.3%` | 通过 | schema、runs、themes、tuesday/wednesday 覆盖较好 |
| `internal/market` | `74.5%` | 通过 | HTTP mock 覆盖 Yahoo/东财/腾讯/新浪/F10 |
| `internal/longbridge` | `59.0%` | 通过 | 凭证与错误分类有测；真实 SDK/OAuth 流程覆盖弱 |
| `internal/api` | `58.8%` | **失败**（1 处） | `wednesday_refresh.go`、`task_manager.go` 分支覆盖偏低 |
| `internal/config` | **0%（无测试）** | 跳过 | 未测试目录解析、`NewHTTPTransport`、环境变量覆盖 |
| `cmd/server` | 未验证 | 未验证 | 有 `main_test.go`，因缺少 `frontend/dist` 无法编译执行 |
| `cmd/desktop` | **0%（无测试）** | 未验证 | 无单元测试 |
| `test/integration` / `test/e2e` | **空（仅 `.gitkeep`）** | — | 缺少端到端/跨模块真实 SQLite+HTTP+SSE 集成测试 |
| `src/frontend` | **0%（无测试）** | — | 未配置 Vitest/Jest 或 Playwright |

---

## 二、维度 A：「失控」信号与问题清单

> 区分原则：**P0/P1** 指向真实 Bug、数据竞态、配置契约失效或会随使用迅速恶化的架构腐化；**P2/P3** 为结构拆分、代码重复与可维护性债务；低价值工程细节收拢在「杂项」。

### A.1 真实 Bug、并发竞态与契约失效（P0–P1）

1. **[严重度 P1] `go test -race` 检出 3 处并发测试数据竞争，阻塞竞态检测流水线**
   - **位置**: [p2_test.go:452-454](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/p2_test.go#L452-L454)；[themes_enrich_test.go:32-38](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/themes_enrich_test.go#L32-L38)；[tuesday_test.go:47-50](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday_test.go#L47-L50)
   - **现象**: 生产代码通过 `wg.Go(...)` 并发调用概念/日线拉取（[wednesday_refresh.go:533-549](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L533-L549)、[themes_enrich.go:42-47](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/themes_enrich.go#L42-L47)、[tuesday.go:573-578](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L573-L578)），但对应测试里的 `f10Calls++`、`s.calls++`、`f.dailyCalls++` 均无互斥锁或 `atomic.Int64` 保护。实测 `CGO_ENABLED=1 go test -race -count=1 ./internal/...` 直接失败。
   - **影响**: CI 中只跑 `CGO_ENABLED=0 go test`（见 [release.yml:16](file:///home/antigravity/RobertCXC/FaCai/.github/workflows/release.yml#L16) / [build.ps1](file:///home/antigravity/RobertCXC/FaCai/build.ps1)），导致竞态检测长期失明，未来一旦引入真实共享 map/slice 竞态难以及时发现。
   - **建议**: 将上述 3 处计数器改为 `atomic.Int64`，并在 CI 或开发测试脚本中补充 `CGO_ENABLED=1 go test -race ./internal/...`（Linux/macOS 可直接跑）。
   - **工作量**: S

2. **[严重度 P1] 长桥地域配置环境变量名不一致：`LONGPORT_REGION` 在代码里完全未读取**
   - **位置**: [credentials.go:97](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L97)；对比 [.env.example:13](file:///home/antigravity/RobertCXC/FaCai/.env.example#L13) 与 [doc/architecture.md:100](file:///home/antigravity/RobertCXC/FaCai/doc/architecture.md#L100)
   - **现象**: `.env.example` 第 13 行默认示范的是 `LONGPORT_REGION=cn`，`architecture.md` 也承诺同时支持 `LONGPORT_REGION=cn` 或 `LONGBRIDGE_REGION=cn`，但 [credentials.go:97](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L97) 仅调用 `lookup("LONGBRIDGE_REGION")`，并未回退读取 `LONGPORT_REGION`。
   - **影响**: 按 `.env.example` 复制填写 `.env` 的国内用户，其 `UseCNDirect` 实为 `false`，会默认连向海外端点而非 `openapi.longbridge.cn` 直连。
   - **建议**: 在 `LoadCredentials` 中优先读 `LONGBRIDGE_REGION`，为空时回退 `LONGPORT_REGION`，并在 `longbridge` 单测中覆盖 `.env.example` 键名。
   - **工作量**: S

3. **[严重度 P1] `ThemeReviewWorkspace` 两个 `useEffect` 依赖自写状态，导致行内编辑清零行情与概念请求重触发**
   - **位置**: [ThemeReviewWorkspace.tsx:313-349](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L313-L349)；[ThemeReviewWorkspace.tsx:351-408](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L351-L408)（及行内更新 [553](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L553)）
   - **现象**:
     1. 实时行情 `useEffect`（394–408 行）将 `stocks` 与依赖 `stocks` 的 `handleRefreshLiveQuotes` 放在依赖数组。当用户只修改某行「核心逻辑 / 定位 / 细分」（553 行 `setStocks(prev => ...)`）时，effect cleanup 会先 abort 请求并清空 `liveQuotes` / `liveError` / `liveUpdatedAt`，随后重新全量拉取实时行情。
     2. 自动概念拉取 `useEffect`（313–349 行）依赖了它自身 `setConceptsMap` 修改的 `conceptsMap`。每次 `getStockConcepts` 返回并更新 `conceptsMap` 都会触发 effect cleanup（置 `cancelled = true`）并重跑一遍全量扫描。
   - **影响**: 编辑单条标的信息时表格价格列整行闪烁归空并多余请求外部接口；在概念加载期间若 `stocks` 切换，依赖环路放大请求抖动风险。
   - **建议**: 仅以「主题 ID + 市场 + 排序后去重标的 code 键（`stocksKey`）」驱动行情与概念拉取；`conceptsMap` 判重改用 `ref` 镜像读取，避免放进 `useEffect` 依赖。
   - **工作量**: S

4. **[严重度 P1] 「周三见」添加至题材后未刷新详情且切换 Tab 不自动重拉，导致 `user_themes` 标签不同步**
   - **位置**: [App.tsx:623-633](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L623-L633)、[App.tsx:1052-1060](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L1052-L1060)
   - **现象**: 点击全局 `AddToThemeModal` 的 `onAdded` 回调时，仅刷新了 `tuesday`、`batchDetail` 或 `runDetail`，漏掉了 `activeTab === 'wednesday' && wednesdayDetail?.id`；同时顶部导航切换到「周二见」会重新 `loadTuesdayRunDetail`（609–611 行），切换到「周三见」（624 行）却只改 `activeTab`。
   - **影响**: 用户在「周三见」把股票加入某题材，或在「细分领域复盘」编辑题材后切回「周三见」，界面中的 `user_themes` 徽标不会更新，给人数据未保存的错觉。
   - **建议**: 在 `onAdded` 补齐 `activeTab === 'wednesday' && wednesdayDetail?.id` 分支调用 `loadWednesdayRunDetail`，并在切换至 `wednesday` Tab 时保持与 `tuesday` 一致的刷新行为。
   - **工作量**: S

5. **[严重度 P1] `WednesdayWorkspace` / `TuesdayWorkspace` 跨文件复制的 `toAshareTxSymbol` 对北交所（`8/4/92`）前缀判断互相冲突**
   - **位置**: [TuesdayWorkspace.tsx:104-110](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L104-L110)；[WednesdayWorkspace.tsx:85-91](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L85-L91)；[ThemeReviewWorkspace.tsx:73-77](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L73-L77)
   - **现象**: 周二/周三工作台写 `if (c.startsWith('6') || c.startsWith('5') || c.startsWith('9')) return sh...; return sz...`（把北交所 `8/4/92` 错拼成 `sz8xxx`/`sh92xx`）；复盘工作台写 `if (code6.startsWith('8') || code6.startsWith('4') || code6.startsWith('9')) return bj...`（又把沪市 B 股 `900xxx` 判成 `bj`）。
   - **影响**: 若用户在题材复盘中加入北交所标的并拉取腾讯行情，或周二/周三候选出现相关代码，前端 JSONP 拼错交易所前缀会静默查不到行情。
   - **建议**: 统一收口到 [liveQuotes.ts](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts)（精确区分 `92` 为 `bj`、`90` 为 `sh`、`8/4` 为 `bj`），删掉 3 份组件内重复实现。
   - **工作量**: S

6. **[严重度 P1] `Server.conceptsCache` 与 `TaskManager.tasks` 为只增不减的无界内存 Map**
   - **位置**: [server.go:57](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L57) & [wednesday_refresh.go:556-565](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L556-L565)；[task_manager.go:136](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go#L136)
   - **现象**: `conceptsCache` 命中后永久驻留内存，既无 TTL（东方财富概念调整后长驻服务端永远不刷新）也无容量上限；`TaskManager.tasks` 每次运行追加一个带最多 1,000 条日志的 `taskEntry`，从未清理已结束的历史任务。
   - **影响**: Web 服务端长期运行下内存缓慢泄漏且概念数据陈旧。
   - **建议**: 复用或抽取 [market/cache.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/cache.go) 的带 TTL 有界缓存用于概念缓存；`TaskManager` 在新任务启动或定时清理时仅保留最近 N（如 50）个已结束任务。
   - **工作量**: S

### A.2 架构「失控」信号：巨型文件、职责越界与重复膨胀（P1–P2）

7. **[严重度 P1] 后端 HTTP Handler 承载复杂业务状态机与粗粒度全局锁阻塞**
   - **位置**: [tuesday_handlers.go:253-703](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L253-L703)（451 行）；[wednesday_refresh.go:48-458](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L48-L458)（411 行）；[server.go:55](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L55)
   - **现象**: 本应属于 `screener` / 领域服务层的交易日历判断、盘前/盘中/盘后时间切割（`hm < 9*60+25` 等）、批量并发拉取历史前复权 K 线、Qfq 基准对齐、分时曲线比对与双窗口冻结回写，全写在 `internal/api` 的 HTTP handler 函数内，且共用同一个 `s.refreshMu.Lock()` 在持锁期间执行多轮外部 HTTP 请求与 SQLite 写入。
   - **影响**: ① 逻辑无法脱离 `httptest` 单独测试（导致 `internal/api` 覆盖率仅 `58.8%`）；② 刷新一条周二见历史记录（可能涉及 50+ 只股票并发拉 K 线）期间会全局阻塞所有周二见/周三见刷新请求，且锁内未用 `context` 超时兜底整个流程。
   - **建议**: 将周二/周三刷新状态机与数据拉取下沉至 `internal/screener`（或独立 `service` 子包），把锁粒度缩窄到「按 `(kind, runID)` 级锁」且仅保护读改写临界区，外部行情拉取与 HTTP handler 解耦。
   - **工作量**: L

8. **[严重度 P1] `internal/market` 夹杂选股策略业务规则、硬编码选股黑名单与展示文案**
   - **位置**: [us.go:23-40](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L23-L40)（`usBlacklist`）；[us.go:91-198](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L91-L198)（`BuildTradingViewPayload` 按策略名拼接 `stage2`/`livermore`/`vcp` 等筛选条件）；[kline.go:254](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L254)（计算 `lc*0.93` 7% 止损价）；[ashare.go:47-60](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L47-L60) & [kline.go:69-100](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L69-L100)（中文板块标签与错误提示）。
   - **现象**: 外部行情适配器层直接硬编码了特定策略的 TradingView 筛选参数（如 `market_cap_basic > 2e9`、`Perf.6M > 0`）以及「7% 固定止损」策略口径。
   - **影响**: 策略参数调整必须改动行情包；`market` 层与 `screener` 层双向耦合，职责边界模糊。
   - **建议**: 在 `screener` 中定义声明式过滤条件或美股 Scanner Query 结构体传给 `market`；`7%` 止损由 `screener` 或前端图表计算；`usBlacklist` 转为可配置参数。
   - **工作量**: M

9. **[严重度 P2] 三大前端 Workspace 与 `App.tsx` 膨胀为 1,000–2,525 行的单体巨型组件**
   - **位置**: [TuesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx)（2,525 行）、[WednesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx)（2,113 行）、[ThemeReviewWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx)（1,864 行）、[App.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx)（1,071 行）、[BatchDashboard.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx)（1,009 行）
   - **现象**: 单个组件同时管理 20+ 个 `useState`、多套 `AbortController` / 请求序号竞态 refs、轮询定时器、排序筛选 `useMemo`、CSV 导出、多 Tab 大表格 JSX 渲染，以及多份重复的行情/金额格式化工具。在 `ThemeReviewWorkspace` 顶部甚至用 `displayedStocks` 过滤、轮询和拖拽等逻辑与近千行 JSX 混杂。
   - **影响**: 任意子表局部状态变化都会导致整页上千行 JSX 重计算重渲染；状态同步（如 `detailRef` / `matchedRowsRef`）容易漏同步。
   - **建议拆分点**:
     - `TuesdayWorkspace.tsx` / `WednesdayWorkspace.tsx`：抽离 `useLiveQuotesPolling` Hook、`useRunAutoRefresh` Hook、公共格式化工具（`utils/format.ts`），并将「窗口一/候选池」「窗口二/共振池」「窗口三/突破池」拆为独立子表组件。
     - `ThemeReviewWorkspace.tsx`：拆为 `ThemeSidebar`、`ThemeQuickAddForm`、`ThemeStocksTable`（含概念/行情 Hook）、与已有的 `ThemeMindMap`。
     - `App.tsx`：抽离 `useScreenerSSE` Hook（任务启动/取消/SSE 订阅重连）及全局 Modal 管理器。
   - **工作量**: L

10. **[严重度 P2] `screener` / `db` / `api` 存在多处 300–520 行「上帝函数」与显著跨模块复制粘贴**
    - **位置**:
      - 巨型函数：`RunTuesdayFreezeWithClock`（[tuesday.go:464-985](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L464-L985)，522 行）、`RunUSBatch`（[batch.go:448-871](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L448-L871)，424 行）、`computeAppearanceSnapshot`（[appearances.go:275-691](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go#L275-L691)，417 行）、`RunWednesdayScreening`（[wednesday.go:792-1147](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L792-L1147)，356 行）、`ImportThemes`（[themes.go:1158-1495](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/themes.go#L1158-L1495)，338 行）、`RunAShareBatch`（[batch.go:92-411](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L92-L411)，320 行）。
      - 跨包重复逻辑：
        1. 241 格分时槽与时间解析：`MinuteSlotFromHHMM` / `HHMMFromMinuteSlot` / `ParseQuoteHHMM`（[market/intraday.go:26-84](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L26-L84)）原封不动复制了一份为 `TuesdayMinuteSlot` / `TuesdaySlotHHMM` / `parseTuesdayQuoteTime`（[screener/tuesday.go:146-201](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L146-L201)）。
        2. 美股 range 天数映射：`usRangeBars`/`usRangeRank`（[market/us.go:513-527](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L513-L527)）与 `usRangeRankScreener`（[screener/batch.go:424-441](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L424-L441)）。
        3. 周二/周三并发拉 K 线闭环：`tuesday.go` 与 `wednesday.go` 各自实现了一份工作池并发拉日线与统计累加；`TaskManager`（[task_manager.go:857-881](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go#L857-L881) 等 4 个 worker）各拷贝了一遍完全相同的 `emit` 进度/日志裁剪闭包。
        4. `/api/quotes/concepts` 与核心概念拉取放在了 [wednesday_refresh.go:462-577](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L462-L577)，实际上已被 `ThemeReviewWorkspace` 跨模块共用。
    - **影响**: 修改分时规则、美股 range 或进度日志格式需多处同步，极易漏改产生隐性不一致。
    - **建议**: 抽离 `TaskManager.makeEmitter(e)`、复用 `market` 的分时槽/range 工具函数、将周二/周三通用交易日历与并发抓 K 线抽象为共享 helper，并把概念查询 handler 移入独立 `quotes_handlers.go`。
    - **工作量**: M

11. **[严重度 P2] `db/appearances.go` 全表扫描区间内所有 `run_results` 后在 Go 内存中按股票过滤**
    - **位置**: [appearances.go:407-418](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go#L407-L418)
    - **现象**: 查询某只或一批股票 30 天上榜统计时，SQL 仅过滤 `r.market = ? AND r.status = 'completed' AND substr(r.created_at, 1, 10) >= ?`，未对 `rr.symbol IN (...)` 过滤，且在 `substr(r.created_at, 1, 10)` 上用函数导致无法利用普通日期索引，随后全量读入 Go 内存丢弃非目标股票。
    - **影响**: 随着历史运行积累，打开单股上榜历史或批量结果页延迟线性增长，且 `json_extract(rr.row_json, '$.trade_date')` 在大结果集上重复解析大段 JSON。
    - **建议**: 当调用方指定了 `symbols`（单股详情查询场景）时拼接标准化后的 `rr.symbol IN (...)`（或对常见格式建规范化索引列）；至少把 `trade_date` 冗余为索引/生成列或先过滤再解析 JSON。
    - **工作量**: M

### A.3 错误处理、资源生命周期与前端细节（P2–P3）

12. **[严重度 P2] `cmd/server` 异常退出调用 `os.Exit(1)` 绕过 `defer` 清理，且后台 HTTP Handler 存在多处被吞掉的错误**
    - **位置**: [cmd/server/main.go:180-185](file:///home/antigravity/RobertCXC/FaCai/src/cmd/server/main.go#L180-L185)；[api/server.go:583-584](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L583-L584)；[p1_handlers.go:211-212](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/p1_handlers.go#L211-L212)；[tuesday_handlers.go:303](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L303)；[wednesday_refresh.go:101](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L101)；[p2_handlers.go:285](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/p2_handlers.go#L285)
    - **现象**:
      - `cmd/server/main.go` 在后台 goroutine 中若 `srv.ListenAndServe()` 返回非 `ErrServerClosed` 错误直接调用 `os.Exit(1)`，会跳过 `main()` 中的 `defer database.Close()` 与 `defer lbClient.Close()`。
      - CSV/Codes 导出和周二/周三刷新响应中，`_ = s.opts.DB.Enrich...Themes(...)` / `Enrich...Appearances(...)` 静默丢弃了数据库错误（仅在 `GetRun`/`GetBatch` 详情接口检查了该错误，导出接口却吞掉）。
    - **影响**: 服务端端口冲突或异常退出时未刷盘关闭连接；导出时若 DB 临时失败不会记录任何告警日志。
    - **建议**: `cmd/server` 用 error channel 传回主 goroutine 走正常退出路径；对降级允许继续导出的丰富步骤至少用 `slog.Warn` 记录失败原因。
    - **工作量**: S

13. **[严重度 P2] `db/themes.go:ImportThemes` 手动管理事务未使用 `withTx`；`tuesday/wednesday` 前端刷新存在 Ref 未同步细节**
    - **位置**: [themes.go:1184-1195](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/themes.go#L1184-L1195)；[TuesdayWorkspace.tsx:601-607](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L601-L607)；[WednesdayWorkspace.tsx:1154-1169](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L1154-L1169)；[ThemeImportModal.tsx:210](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeImportModal.tsx#L210)
    - **现象**:
      - `ImportThemes` 因兼容 `dryRun` 模式而手动写 `BeginTx` + `rollback` 闭包并逐个错误分支手写 `rollback()`（非 `defer rollback()`），一旦内部发生 `panic` 或漏写某分支，`Write` 单连接上的事务将长期悬空直到连接关闭，导致后续写入全部 `SQLITE_BUSY`；而同包其余写方法均安全使用 [db.go:92-100](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/db.go#L92-L100) 的 `withTx`。
      - `TuesdayWorkspace` 601–607 行与 `WednesdayWorkspace` 1154–1169 行从 `detail` prop 同步状态时更新了 `setMatchedRows`/`setTuesdayRows`，但未同步 `matchedRowsRef.current` / `tuesdayRowsRef.current`。
      - `ThemeImportModal.tsx:210` 的 `setTimeout` 未保存在 ref 中并在组件卸载时 `clearTimeout`。
    - **影响**: `ImportThemes` 异常分支/panic 抗风险能力弱；父组件外部更新 `detail` 时（如重加载）轮询行情读取的 `ref` 仍可能指向旧数组一瞬。
    - **建议**: `ImportThemes` 在 `!dryRun` 时直接改用 `d.withTx` 或用 `defer` 注册 `committed` 标志保护的回滚；前端 `useEffect` 同步同步更新对应 `ref.current` 并清理定时器。
    - **工作量**: S

14. **[严重度 P3] 死代码、严格度配置缺失与零散硬编码/魔法数字**
    - **位置**:
      - 未使用导出：[client.ts:137](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L137) `saveCSVWithBOM` 在全前端无任何引用；[tuesday.go:940-943](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L940-L943) 先按 `-07:00` 格式化 `frozenAt` 再判断 `strings.Contains(frozenAt, "Z")`（该布局永远输出 `+08:00` 等偏移量，绝不可能包含 `"Z"`）。
      - TS 配置宽松：[tsconfig.json:15-16](file:///home/antigravity/RobertCXC/FaCai/src/frontend/tsconfig.json#L15-L16) 显式关闭 `"noUnusedLocals": false` 和 `"noUnusedParameters": false`；[TuesdayWorkspace.tsx:599](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L599) 与 [WednesdayWorkspace.tsx:1152](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L1152) 使用 `eslint-disable-line react-hooks/exhaustive-deps` 压制依赖告警。
      - 前端口袋式硬编码与魔法数字：外部行情地址写死在 [liveQuotes.ts:6,32](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts#L6) 与 [staticExport.ts:325-344](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L325-L344)；A 股涨停阈值 `9.8`（[livermore.go:60](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/livermore.go#L60)）、交易时间窗 `9*60+15`/`9*60+25`/`15*60+5`、以及东财/新浪分页上限（[ashare.go:22-27](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L22-L27)）分散于多文件；Go HTTP 路由同时通过结构体与非结构化 `map[string]any` 传回字段（例如 [tuesday_handlers.go:305-315](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L305-L315)），缺少后端强类型 DTO 校验。
      - （已验证无大段注释代码/无 `any` 滥用：`rg` 全量检索 `:\s*any\b`、`as\s+any\b`、`<any>` 均 **0 命中**；多行注释掉的代码块检索亦 **0 命中**。）
    - **建议**: 删除死代码 `saveCSVWithBOM` 与冗余 `"Z"` 判断，开启 TS `noUnusedLocals` 并清理两个 `eslint-disable` 依赖；为周二/周三刷新响应补齐强类型 Go struct，防止前后端 DTO 隐式漂移。
    - **工作量**: S

### A.4 杂项（低价值观察与「个人项目可接受的取舍」）

> 以下项经评估属于个人单机工具在开发效率与代码洁癖之间可接受的取舍，不建议现阶段大动干戈：

- **[严重度 P3] 杂项：个人项目可接受的工程取舍汇总**
  - **位置**: [types/screener.ts:286](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/types/screener.ts#L286)（`StockRow` 保留 `[key: string]: unknown` 兼容动态策略扩展列）；[sdk 拼写兼容](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/sync.go)（受 `openapi-go` `WatchedGroup.Securites` 上游拼写限制）；[market/us_industry_zh.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us_industry_zh.go)（静态中英文行业映射字典内嵌于二进制免配置）；以及 [internal/api/server.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go) 未引入独立 ORM/代码生成而手写 SQL 与 JSON。
  - **现象/影响**: 单人维护阶段上述做法能显著降低跨策略字段演进成本，且当前 `types/screener.ts` 核心字段经比对与后端 JSON key 保持了一致（仅靠 `StockRow` 索引签名兜底动态指标）。
  - **建议**: 维持现状即可，待以后策略字段稳定或引入多人协作再考虑 OpenAPI/TypeScript 自动代码生成。
  - **工作量**: S

### A.5 测试盲区 Top 10（按风险排序）

1. **[internal/api/wednesday_refresh.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go)** — 411 行盘前/盘中/盘后/历史回溯状态机与无界 `conceptsCache`，当前 `internal/api` 覆盖率仅 `58.8%`，盘中边界与异常回退覆盖极薄。
2. **[internal/api/tuesday_handlers.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go)** — 451 行周二见刷新与窗口3跨日持久化逻辑，`refreshMu` 长锁下外部失败/上下文取消路径缺乏测试。
3. **[internal/config/config.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go)** — **0% 覆盖**，完全缺少桌面可写目录、环境变量覆盖与 `NewHTTPTransport(useProxy, forceIPv4)` 的单测。
4. **[internal/longbridge/sync.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/sync.go) & [credentials.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go)** — 包覆盖率仅 `59.0%`，`LONGPORT_REGION` 与真实 OAuth/API Key 路径及自选分组覆盖更新缺乏契约测试。
5. **[internal/api/task_manager.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/task_manager.go)** — 单活槽位抢占、SSE 多订阅者断连清理、背压丢弃与并发取消缺乏高并发 `-race` 压测。
6. **[src/frontend/src/api/client.ts](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts) & 三大 `*Workspace.tsx`** — **0% 前端自动化测试**，桌面 Token 注入、SSE 重连、并发 `AbortController`、以及 `ThemeReviewWorkspace` 行内编辑副作用全靠手工回归。
7. **[src/cmd/desktop/app.go](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/app.go) & [main.go](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/main.go)** — **0% 覆盖**，`OpenExternalURL` URL 白名单拦截、`SaveFileDialog`、以及 `shutdown` 四步顺序无自动化验证。
8. **[src/cmd/server/main.go](file:///home/antigravity/RobertCXC/FaCai/src/cmd/server/main.go)** — 含 CLI 跑批与 HTTP 优雅退出路径，因依赖嵌入 `frontend/dist`，无静态产物时被 CI/本地跳过风险高。
9. **[test/integration/](file:///home/antigravity/RobertCXC/FaCai/test/integration)** — 当前为空，缺少从 `api.NewHandler` → 真实磁盘 SQLite WAL → SSE 流式完成 → CSV 导出全链路集成测试。
10. **[internal/db/appearances.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/appearances.go)** — 虽整体 `db` 包达 `75.3%`，但跨百次历史 `runs` 积累下的上榜统计性能边界与指数停牌日回退缺乏基准/大数据量回归测试。

---

## 三、维度 B：架构红线合规核查（对照 `AGENTS.md` 第 2、3 节）

| # | 红线要求（来自 `AGENTS.md`） | 判定 | 代码证据与说明 |
|---|---|---|---|
| 1 | `internal/` 与 `cmd/server/` 严禁引入 Wails 依赖 | **通过** | 全局搜索 `wailsapp` 仅出现在 [src/go.mod:9](file:///home/antigravity/RobertCXC/FaCai/src/go.mod#L9)、[cmd/desktop/main.go](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/main.go)、[cmd/desktop/app.go](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/app.go) 与 `frontend/wailsjs/`。 |
| 2 | 纯 Go `CGO_ENABLED=0` 可编译测试（Go >= 1.26） | **部分通过 / cmd 未验证** | [go.mod:3](file:///home/antigravity/RobertCXC/FaCai/src/go.mod#L3) 为 `go 1.26.0`；`CGO_ENABLED=0 go vet ./internal/...` 与 `go test -count=1 ./internal/...` 全部通过；`cmd/server` 与 `cmd/desktop` 因本地缺少构建后的 `src/frontend/dist/`（[embed.go:8](file:///home/antigravity/RobertCXC/FaCai/src/embed.go#L8)）本次**未验证**完整构建。 |
| 3 | 静态嵌入必须置于 `src/embed.go` | **通过** | 唯一 `//go:embed all:frontend/dist` 位于 [src/embed.go:8](file:///home/antigravity/RobertCXC/FaCai/src/embed.go#L8)，`cmd/server` 与 `cmd/desktop` 共用。 |
| 4 | SSE 不挂在 Wails `AssetServer.Handler`，走独立回环 HTTP | **通过** | 桌面端将共享路由挂在独立 `127.0.0.1:0` 服务上（[cmd/desktop/main.go:51-89](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/main.go#L51-L89)），`wails.Run` 仅用内置 `AssetServer` 托管前端。 |
| 5 | 桌面固定内建 WebView Origin + 显式可写 `WebviewUserDataPath` | **通过** | 桌面不 `Navigate` 到随机端口；[config.go:59](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go#L59) 设置 `filepath.Join(dataDir, "webview2")`，[cmd/desktop/main.go:111-113](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/main.go#L111-L113) 注入 `windows.Options.WebviewUserDataPath`。 |
| 6 | 回环 HTTP：监听 `127.0.0.1:0`、CORS 禁用 `*`、Token（Header + SSE `?token=`） | **通过** | [config.go:58,63-66](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go#L58-L66) 监听 `127.0.0.1:0` 且仅放行 `http://wails.localhost`/`wails://wails`；[server.go:73,163-220](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L73) 显式过滤 `*`，普通请求验 `X-App-Token`，SSE 允许 `?token=`，使用 `subtle.ConstantTimeCompare`。 |
| 7 | SQLite DSN 4 个 Pragma + 读写分离防 `SQLITE_BUSY` | **通过（含1处潜在风险）** | [db.go:14,58-80](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/db.go#L14) 严格配置 `WAL`、`busy_timeout(5000)`、`foreign_keys(1)`、`synchronous(NORMAL)`，且 `Write` 限制单连接、`Read` 4 连接；全部写语句均走 `d.Write` / `withTx`（仅 [themes.go:1184](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/themes.go#L1184) 未用 `withTx` 存在异常分支风险）。 |
| 8 | 外部行情与长桥 `http.Transport` 显式代理与 `tcp4` 策略 | **通过** | [config.go:79-100](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go#L79-L100) 统一构造 `NewHTTPTransport`；[market/types.go:335-341](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L335-L341) 明确区分 `ashareDirectTr(false, true)`、`ashareProxyTr(true, false)`、`usTr(true, false)`（F10 亦复用 `ashareHTTP` [f10.go:48](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L48)）；[longbridge/client.go:187-189](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/client.go#L187-L189) 根据 `UseCNDirect` 注入自定义 Client 并设 `QuoteTransport = "http"`。*小瑕疵见 A.1 #2：`LONGPORT_REGION` 环境变量兼容失效。* |
| 9 | `NaN`/`Inf` 清洗、空切片序列化 `[]`、CSV UTF-8 BOM、`time/tzdata` | **通过** | [math.go:47](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/math.go#L47)、[runs.go:130](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/runs.go#L130)、[flex.go:36](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/flex.go#L36) 多层兜底 `NaN`/`Inf`；API/DB 列表初始化为非 `nil` 空切片；[export.go:14](file:///home/antigravity/RobertCXC/FaCai/src/internal/db/export.go#L14) 强制写入 `\xef\xbb\xbf` BOM；[config.go:11](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go#L11) 等 3 处引入 `_ "time/tzdata"`。 |
| 10 | 前端禁止散落 `/api/...` 或裸 `target="_blank"` | **通过** | 全局检索 `/api/` 仅存于 [api/client.ts](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts)（和 [vite.config.ts:13](file:///home/antigravity/RobertCXC/FaCai/src/frontend/vite.config.ts#L13) dev 代理配置）；外链跳转统一收口在 `openExternalUrl`（`target="_blank"` 0 命中，`window.open` 仅在 [client.ts:121](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L121) 桌面不可用时兜底并带 `noopener,noreferrer`）。 |
| 11 | `OnShutdown` 顺序（取消后台任务 → 关 HTTP → 关 Longbridge → 关 SQLite） | **桌面通过 / 服务端有瑕疵** | 桌面端 [cmd/desktop/app.go:51-66](file:///home/antigravity/RobertCXC/FaCai/src/cmd/desktop/app.go#L51-L66) 严格按四步执行；服务端 [cmd/server/main.go:142-195](file:///home/antigravity/RobertCXC/FaCai/src/cmd/server/main.go#L142-L195) 正常信号退出顺畅，但 HTTP goroutine 异常分支直接 `os.Exit(1)`（184 行）会跳过 `defer` 关闭。 |

---

## 四、维度 C：安全与合规审查（简要）

1. **密钥与日志/入库安全（总体良好）**
   - [credentials.go:42-52](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L42-L52) 实现了 `String()` / `GoString()` 脱敏，所有日志（`slog` 仅在 `cmd/server` 与 `cmd/desktop`）及长桥错误翻译 [errors.go:97-143](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/errors.go#L97-L143) 均未输出明文 Key/Secret/Token；回环随机 Token 每次启动生成 24 字节随机数（[server.go:61-67](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/server.go#L61-L67)）。
   - [.gitignore:64-78](file:///home/antigravity/RobertCXC/FaCai/.gitignore#L64-L78) 已正确忽略 `.env`、`.env.*`（保留 `!.env.example`）、`*.db*`、`*.sqlite*` 与 `/output/`；唯一小风险是桌面模式向 WebView SSE `/api/tasks/{id}/events?token=...` 传参时 Token 会短暂出现在本地进程内请求的 URL Query 中（属 `EventSource` API 限制及仅 `127.0.0.1` 回环环境可接受折中，但服务端日志中间件若日后开启 URL 全量打印需注意脱敏）。

2. **依赖漏洞与版本过期评估（`govulncheck` 未验证）**
   - **[未验证]** 本机未安装 `govulncheck` 与 `npm audit` 所需 `node_modules`，无法给出 CVE 自动扫描结果；建议在 CI（[release.yml](file:///home/antigravity/RobertCXC/FaCai/.github/workflows/release.yml)）中增加 `govulncheck ./...` 与 `npm audit --omit=dev`。
   - 从版本配置观察（[go.mod](file:///home/antigravity/RobertCXC/FaCai/src/go.mod)、[package.json](file:///home/antigravity/RobertCXC/FaCai/src/frontend/package.json)）：`go 1.26.0`、`wails/v2 v2.17.4`、`modernc.org/sqlite v1.64.0`、`openapi-go v0.34.0`、`chi/v5 v5.5.0`、`x/crypto v0.57.0`、`x/net v0.60.0` 均较新；前端 `react 18.3.1`、`echarts 5.5.1`、`vite 6.0.5`、`tailwindcss 4.0.0` 处于现代稳定大版本。主要陈旧点为间接依赖 `github.com/golang/protobuf v1.5.2` / `google.golang.org/protobuf v1.28.1`（随长桥/旧依赖传入，受限上游）及 `shopspring/decimal v1.3.1`（可按需评估升级）。

3. **第三方接口与数据合规提示（仅提示）**
   - **非官方公开行情端点**：项目在 [ashare.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go)、[f10.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go)、[us.go](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go) 及前端 [liveQuotes.ts](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts) 中直接请求东方财富、腾讯财经、新浪财经、Yahoo Finance v8 及 TradingView Scanner 接口。此类接口无 SLA 担保，高频并发扫描存在 IP 限流/封禁与页面结构变更失效风险；若将 Web 服务端部署为多人公网服务或商业化分发，存在第三方数据再分发条款合规风险，**建议仅限个人本地研究使用，且勿开放公网未鉴权访问**。
   - **长桥 OpenAPI**：需严格遵守长桥账户持牌区域（`cn` 与全球站差异）、API 调用频次限制（已做 `CodeGatewayRateLimited` 识别）以及个人 Token 不跨设备传播原则。

---

## 五、总结评分与「失控根因」判断

### 5.1 工程维度评分（1–5 分）

| 维度 | 评分 | 简评 |
|---|---:|---|
| **可维护性** | **2.5 / 5** | 前后端出现 1,000–2,525 行的巨型工作台与 400+ 行 handler/领域函数，并发/格式化/状态机逻辑在周二见、周三见与复盘模块间大量复制，后续再加“周四见”或新策略改动成本会成倍放大。 |
| **正确性** | **3.5 / 5** | 架构核心红线（纯 Go、SQLite WAL、回环安全、代理隔离、NaN 清洗、Golden 算法对拍）执行非常严谨；扣分项集中在 `ThemeReviewWorkspace` 的 `useEffect` 自更新抖动、`App.tsx` 周三见刷新遗漏、`LONGPORT_REGION` 漏读、及 3 处 `-race` 失败。 |
| **可测试性** | **3.0 / 5** | `internal/screener` / `theme` / `db` / `market` 有不错的单元与 Golden 基础，但业务逻辑塞进 `api` HTTP handler 与巨型 React 组件后，端到端闭环（`test/integration`、前端、桌面端、`config`）几乎空白，且 `-race` 未接入测试门槛。 |

### 5.2 「失控根因」判断

基于全仓代码演进痕迹（**推断**），作者之所以体感代码「有点失控」，**并非底层技术选型或安全基线出错（恰恰相反，底层 `db`、`market`、`screener` 核心算法底座写得相当扎实）**，根因在于以下三点叠加：

1. **「周二见 → 周三见 → 细分领域复盘」纵向功能快速叠加，横向未及时做模块/Hook 抽取**：周三见在周二见之上“复制改写”了一整套前后端代码（从 `tuesday.go`/`tuesday_handlers.go`/`TuesdayWorkspace.tsx` 到 `wednesday.go`/`wednesday_refresh.go`/`WednesdayWorkspace.tsx`），导致状态机、分时槽工具、并发抓 K 线、前端实时行情轮询和 `toAshareTxSymbol` 形成镜像拷贝并开始出现细节漂移。
2. **「接口层（`api`）与表现层（`Workspace.tsx`）充当了胶水黑洞」**：每当需要新增“盘中回溯”、“并发概念补全”、“窗口3转入”、“行情失败前端 JSONP 兜底”等联动特性时，代码最容易直接堆进 `handleRefresh*` HTTP handler 或 `*Workspace.tsx` 顶层组件，最终催生出 450 行的 handler 与 2,500 行的单文件组件。
3. **缺乏自动化的跨端回归防护网**：关闭 `noUnusedLocals`、跳过 `go test -race`、以及前端和集成测试为空，使局部复制带来的隐性漂移（如 `onAdded` 漏刷新周三见、`toAshareTxSymbol` 北交所冲突、`ThemeReviewWorkspace` effect 循环依赖）只能靠人肉体感发现。

**最优先的止损重构顺序**：先修掉 P1 真实 Bug（`-race`、`LONGPORT_REGION`、前端 3 处 effect/同步 Bug、`toAshareTxSymbol` 统一） → 抽取 `api` 刷新状态机回 `screener` 并拆小 `refreshMu` → 按“状态 Hook + 子表组件”拆解三大 `*Workspace.tsx`，即可迅速恢复可控感。
