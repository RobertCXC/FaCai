> [!WARNING]
> **历史归档文档（2026-12-30 重构前基线 `e27e2ad`）**：本文中列举的巨型工作台与重复拷贝已在后续前端拆分中大幅收拢（见 [归档说明](./README.md)）。请以当前源码与 [`doc/architecture.md`](../../architecture.md) 为准。

# 前端与后端行情适配层重复代码与可复用性审查报告

- **审查基准 Commit**：`e27e2ad5b41a23440d4452bb4090ad2393a535ee`（2026-12-30 07:11:17 +0000）
- **审查日期**：2026-12-30
- **审查范围**：
  - 前端：`src/frontend/src/`（重点 `components/`、`utils/`、`api/`、`types/`、`styles/` 及入口 `App.tsx`、`PagesApp.tsx`、`main.tsx`）
  - 后端：`src/internal/market/`（各数据源适配器、`flex.go`、`cache.go`、`types.go` 及调用边界 `src/internal/api/provider.go`）
- **工具运行情况**：
  - `go vet ./internal/market/...`：在 `src/` 下以 `CGO_ENABLED=0` 执行通过（无告警，退出码 `0`）。
  - `go test -count=1 ./internal/market/...`：在 `src/` 下以 `CGO_ENABLED=0` 执行通过（`ok github.com/RobertCXC/FaCai/src/internal/market 0.038s`）。
  - `go test -race ./internal/market/...`：在 `CGO_ENABLED=0` 红线约束下不可运行（报错 `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`），故竞态检测标记为 **未验证**。
  - `jscpd` / `tsc` / `knip`：本仓库 `src/frontend/` 未安装 `node_modules`（`npx --no-install jscpd` 与 `tsc` 均提示包缺失；遵照规则未强行安装），前端静态类型与死代码全量检查标记为 **未验证**；代码重复度统计改用只读 Python 滑动窗口扫描与 `difflib.SequenceMatcher` 辅助完成（结果见第 1 节）。

---

## 0. 总体结论（真问题 vs 个人项目可接受取舍）

### 真问题（高收益、直接导致「失控感」）
1. **单文件膨胀与块级复制**：[TuesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx)（2526 行）内部把「工具栏 + 表格 + 勾选 + 导出 + 搜索排序」硬复制了 3 遍（窗口三、窗口二、窗口一），扫描检出 **340 个** 8 行自重复窗口；且与 [WednesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx)（2114 行）共享大量相同业务轮子，但后者抽出了 `PoolWindowSection`，前者未抽。
2. **表格双胞胎**：[ResultsTable.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ResultsTable.tsx)（725 行）与 [BatchDashboard.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx)（1010 行）的共振主表在筛选、排序、勾选、导出、行渲染上高度重合（序列相似度 `57.8%`、`225` 个重复窗口）。
3. **三套历史侧边栏近乎同构**：[TuesdayHistorySidebar.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayHistorySidebar.tsx) 与 [WednesdayHistorySidebar.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayHistorySidebar.tsx) 序列相似度高达 `88.2%`，与 [HistorySidebar.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/HistorySidebar.tsx) 共享同一折叠/卡片/删除骨架。
4. **基础格式化与代码规范化分散且已出现语义漂移（Bug 隐患）**：
   - `toAshareTxSymbol` 在 [ThemeReviewWorkspace.tsx:73-77](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L73-L77) 把 `9` 开头映射为 `bj`，而在 [TuesdayWorkspace.tsx:104-110](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L104-L110) 与 [WednesdayWorkspace.tsx:85-91](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L85-L91) 把 `9` 开头映射为 `sh`；而后端 [ashare.go:69-70](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L69-L70) 中 `9` 归 `sh`（B 股），`8`/`4`/`920`（北交所）才属 `bj`。
   - `formatAmountYuan` 在 `TuesdayWorkspace`/`WednesdayWorkspace` 对 `0` 显示 `0 元`，在 `ThemeReviewWorkspace`（`formatAmountYuanShort`）对 `<= 0` 显示 `—` 且单位前无空格。
5. **后端 `market/` HTTP 请求与并发池样板代码重复**：`flex.go` 与 `cache.go` 抽象已经不错，但 HTTP 请求构造/头设置/Status 校验/`json.Decode`/重试与 `chan + sync.WaitGroup` 并发池在 `ashare.go`、`us.go`、`live.go`、`intraday.go`、`lookup.go`、`f10.go` 中分散实现（超 12 处 HTTP 调用点、5 处并发池），且多数 `json.NewDecoder(resp.Body)` 缺少 `io.LimitReader` 防护。

### 个人项目可接受的取舍（不建议过度工程化）
1. **未引入重型表格库（如 TanStack Table）或全局状态库（Redux/Zustand）**：当前看板仅 4 个核心工作区，组件内状态 + 轻量通用组件足够，引入重型库反而增加心智负担。
2. **`PagesApp.tsx` 与 `App.tsx` 入口分离 + `utils/staticExport.ts` 独立计算周线/均线/上榜统计**：为了支持纯静态 GitHub Pages 离线快照模式（无 Go 后端），前端在 [staticExport.ts:67-165](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L67-L165) 与 [kline.go:109-249](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L109-L249) 分别维护一套周线/MA 计算是架构上可接受的跨运行时权衡（仅需留意 `staticExport.ts:97-100` 使用 `Math.round` 而 Go `kline.go:218-243` 使用 `roundToEven`）。
3. **未把单处使用的交互逻辑强行抽成 Hook**：如 [KlineModal.tsx:134-322](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/KlineModal.tsx#L134-L322) 的 K 线本地缓存与静默预加载、[ThemeMindMap.tsx:76-140](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeMindMap.tsx#L76-L140) 的缩放平移，目前均只在一处使用，保留就地实现反而更清晰。

---

## 1. 相似页面/组件分析

### 1.1 辅助工具扫描结果（替代 `jscpd`）

使用只读 Python 滑动窗口脚本（8 行去空白标准化窗口精确哈希匹配 + `difflib.SequenceMatcher` 序列相似度），扫描 `src/frontend/src` 下所有 `.ts`/`.tsx` 文件，Top 重复文件对如下：

| 匹配文件对 | 8 行重复窗口数 | 序列相似度 (`SequenceMatcher`) | 非平凡行 Jaccard | 典型重复位置 |
| :--- | :---: | :---: | :---: | :--- |
| `TuesdayWorkspace.tsx`（自重复） | **340** | — | — | L1315-1556 / L1695-2208 / L2300-2489 |
| `BatchDashboard.tsx` <-> `ResultsTable.tsx` | **225** | 57.8% | 39.8% | 工具栏/筛选/批量勾选/导出/表头与行渲染 |
| `TuesdayWorkspace.tsx` <-> `WednesdayWorkspace.tsx` | **152** | 30.5% | 25.8% | 工具函数/实时行情刷新/窗口一候选池/状态徽章 |
| `TuesdayHistorySidebar.tsx` <-> `WednesdayHistorySidebar.tsx` | **74** | **88.2%** | **68.9%** | 几乎整文件结构一致 |
| `HistorySidebar.tsx` <-> `TuesdayHistorySidebar.tsx` | **40** | 50.9% | 30.7% | 折叠态/展开态外壳/时间格式化/删除按钮 |
| `HistorySidebar.tsx` <-> `WednesdayHistorySidebar.tsx` | **40** | 50.2% | 30.7% | 同上 |
| `App.tsx`（自重复） | **22** | — | — | L247-359 周二/周三加载、L692-816 Tab 布局 |
| `BatchDashboard.tsx` <-> `FunnelAndCharts.tsx` | **16** | 13.0% | 5.0% | 折叠概览条 + 4 KPI 卡片结构 |
| `WednesdayWorkspace.tsx`（自重复） | **16** | — | — | 窗口一内联表（L1747-2107）与 `PoolWindowSection` |
| `ThemeReviewWorkspace.tsx`（自重复） | **10** | — | — | 三态下拉框（快速添加 L1105-1143 / 筛选 L1232-1275 / 行内编辑 L1610-1766） |
| `App.tsx` <-> `PagesApp.tsx` | **8** | 11.8% | 6.5% | 顶栏、`KlineModal` / `AppearanceHistoryModal` 挂载 |
| 弹窗三件套（`AddToThemeModal` / `LongbridgeSyncModal` / `ThemeImportModal`） | **6~7** | 11.2%~26.7% | 7.2%~11.5% | 遮罩层、Esc 监听、Header、关闭按钮 |

---

### 1.2 相似页面与组件对比表

| 组件对 | 相似度（定性+定量） | 证据位置 | 差异点 |
| :--- | :--- | :--- | :--- |
| [TuesdayHistorySidebar.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayHistorySidebar.tsx) vs [WednesdayHistorySidebar.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayHistorySidebar.tsx) | **极高**（88.2% / 74 窗口） | `TuesdayHistorySidebar.tsx:19-178` vs `WednesdayHistorySidebar.tsx:19-184` | 仅卡片第 1 行日期连接符（`→` vs `~`）、计数角标（`三:x · 二:y` vs `并:x`）、第 2 行芯片内容及空状态提示文案不同 |
| [HistorySidebar.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/HistorySidebar.tsx) vs 周二/周三历史侧栏 | **中偏高**（~50.5% / 40 窗口） | `HistorySidebar.tsx:38-319` | `HistorySidebar` 混排 `batches` 与 `standaloneRuns` 两类卡片，支持批量子策略 Mini Chips 点击直达 Tab，无 TopN/冻结徽章 |
| [PagesApp.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/PagesApp.tsx) 侧栏 & [ThemeReviewWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx) 侧栏 vs 上述历史侧栏 | **结构相同**（折叠骨架一致） | `PagesApp.tsx:377-460`、`ThemeReviewWorkspace.tsx:598-900` | `PagesApp` 侧栏无删除按钮、含 `盘中/盘后` 标签；`ThemeReviewWorkspace` 侧栏顶部含市场切换/新建/导入表单、行内编辑/归档/二次确认删除、底部归档开关 |
| [TuesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx)（内部三窗口自重复） | **极高**（340 窗口） | 窗口三 `L1198-1557`、窗口二 `L1560-2209`、窗口一 `L2212-2519` | 窗口三突出突破幅度/触发时刻；窗口二含独立实时行情刷新与超周一量比；窗口一可折叠且带前端 100 条/页分页 |
| [TuesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx) vs [WednesdayWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx) | **高**（152 窗口 + 429 个非平凡共享行） | `TuesdayWorkspace.tsx:50-1195,2212-2519` vs `WednesdayWorkspace.tsx:49-1598,1747-2107` | 业务规则不同：周二见窗口三按「周三高 > 周二高」从窗口二原子移出；周三见窗口三按「周三额 > 周二额」并最终取并集；周三见已支持 `isStatic` 静态模式并抽出了 `PoolWindowSection`，周二见未抽 |
| [ResultsTable.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ResultsTable.tsx) vs [BatchDashboard.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx) | **高**（57.8% / 225 窗口） | `ResultsTable.tsx:82-723` vs `BatchDashboard.tsx:79-982` | `ResultsTable` 服务单策略，有形态标签胶囊过滤及 `setup_score`/`chart_quality_score`/`aligned_days`/`pct_from_52w_high` 动态列；`BatchDashboard` 多了策略子 Tab 切换、折叠概览条、命中门槛 `minHits` 过滤、`包含策略` 过滤及 `命中策略` 列 |
| [FunnelAndCharts.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/FunnelAndCharts.tsx) vs [BatchDashboard.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/BatchDashboard.tsx)（概览与 KPI 部分） | **中高**（16 窗口） | `FunnelAndCharts.tsx:216-309` vs `BatchDashboard.tsx:386-478` | `FunnelAndCharts` 展开后下方渲染 ECharts 漏斗图与形态饼图；`BatchDashboard` 展开后下方渲染子策略进度条卡片 |
| 5 个弹窗组件（`AddToThemeModal`、`AppearanceHistoryModal`、`LongbridgeSyncModal`、`ThemeImportModal`、`KlineModal`） | **外壳同构** | `AddToThemeModal.tsx:80-161`、`AppearanceHistoryModal.tsx:74-125`、`LongbridgeSyncModal.tsx:41-101`、`ThemeImportModal.tsx:198-280`、`KlineModal.tsx:324-354,523-628` | 除 `KlineModal` 有额外左右/上下键监听、`ThemeImportModal` 头部带市场徽标和二级 Tab、`AppearanceHistoryModal` 内容区滚动外，遮罩、圆角、阴影、Esc 关闭与 Header 结构完全相同 |
| [ThemeReviewWorkspace.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx) vs [ThemeMindMap.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeMindMap.tsx) | **局部重复** | `ThemeReviewWorkspace.tsx:101-118` vs `ThemeMindMap.tsx:40-57` | 同一套 A 股三态基因标签样式映射在两个文件各写了一遍（仅 `font-semibold`/`border` 微调） |
| [App.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx) vs [PagesApp.tsx](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/PagesApp.tsx) | **低-中**（8 窗口） | `App.tsx:976-1027` vs `PagesApp.tsx:577-633` | `App.tsx` 是全功能交互终端（选股、SSE、周二/周三见、题材复盘）；`PagesApp.tsx` 是静态只读日报；但两处重复了 `klineTarget`/`appearanceTarget` 状态管理与弹窗挂载逻辑 |

---

## 2. 前端抽取候选清单（逐项覆盖 5 类必查维度）

### 2.1 数据请求与任务进度 Hook（行情、K 线、任务进度/SSE）

| 建议名称 | 接口/Hook 草案 | 涉及现有文件与行号 | 预计减少行数 | 迁移风险 |
| :--- | :--- | :--- | :---: | :--- |
| **`useLiveQuotes`** | `useLiveQuotes({ items, enabled, intervalSec, autoFetchKey, seededQuotes }) => { quotes, source, updatedAt, loading, error, refresh, setQuotes }`（内置 `reqId` 防竞态、`AbortController` 卸载取消、`skipIfInFlight` 定时器防重入） | `TuesdayWorkspace.tsx:337-415,627-633`、`WednesdayWorkspace.tsx:859-954,1188-1196`、`ThemeReviewWorkspace.tsx:186-196,351-418` | ~180 行 | **低**（三处逻辑几乎逐行相同，仅注意 `TuesdayWorkspace`/`WednesdayWorkspace` 会在 `refreshTuesday`/`refreshWednesday` 后用后端结果回填 `seededQuotes`） |
| **`useAutoRefresh`** | `useAutoRefresh(fn, intervalSec, enabled)`（统一封装 `setInterval` + `skipIfInFlight` 保护与卸载清理） | `TuesdayWorkspace.tsx:610-633`、`WednesdayWorkspace.tsx:1171-1196`、`ThemeReviewWorkspace.tsx:410-418` | ~35 行 | **极低**（纯副作用定时器封装） |
| **`useScreenerTask`**（可选） | `useScreenerTask({ onCompleted }) => { activeTask, isRunning, attachTask, cancelTask, dismissTask }`（收拢 `getActiveTask` 恢复、`subscribeTaskEvents` SSE 清理、`cancelTask`） | `App.tsx:92,200-202,361-437,472-480` | ~45 行 | **低-中**（当前仅 `App.tsx` 使用，抽取价值主要在为 `App.tsx` 瘦身，避免继续膨胀） |
| *K 线请求 Hook 评估* | *暂不建议抽取通用 `useKline`* | `KlineModal.tsx:134-322` | 0 | K 线加载+内存 `Map` 缓存+下一只预加载目前**仅在 `KlineModal.tsx` 一处**，不存在重复造轮子；保持就地实现即可。 |

---

### 2.2 格式化函数（价格、涨跌幅、成交额/量、日期、代码标准化）

| 建议名称 | 函数签名草案 | 涉及现有文件与行号 | 预计减少行数 | 迁移风险 |
| :--- | :--- | :--- | :---: | :--- |
| **`src/utils/format.ts`** | - `formatPrice(val, decimals = 2, empty = '—')`<br>- `formatPct(val, opts?: { signed?: boolean; decimals?: number; empty?: string })`<br>- `formatAmountYuan(yuan, opts?: { signed?: boolean; zeroAsEmpty?: boolean; space?: boolean; empty?: string })`<br>- `formatShortTime(iso)`（`MM-DD HH:mm`）<br>- `formatDateTime(iso)`（`YYYY-MM-DD HH:mm`）<br>- `formatCstDateTime(iso)`（`Asia/Shanghai` 时区格式） | - `formatAmountYuan`/`formatSignedAmountYuan`/`formatAmountYuanShort`: `TuesdayWorkspace.tsx:72-87`、`WednesdayWorkspace.tsx:65-70`、`ThemeReviewWorkspace.tsx:79-84`<br>- `formatPct` 与内联 `+x.toFixed(2)%`: `TuesdayWorkspace.tsx:89-93`、`WednesdayWorkspace.tsx:72-76`、`ResultsTable.tsx:605`、`BatchDashboard.tsx:903`、`KlineModal.tsx:693`、`AppearanceHistoryModal.tsx:279`、`ThemeReviewWorkspace.tsx:1553`<br>- `formatShortTime`: `HistorySidebar.tsx:38-50`、`TuesdayHistorySidebar.tsx:19-31`、`WednesdayHistorySidebar.tsx:19-31`<br>- `formatDateTime`/`formatCstTime`/切片: `ThemeReviewWorkspace.tsx:86-99`、`PagesApp.tsx:39-58`、`BatchDashboard.tsx:475`、`FunnelAndCharts.tsx:306` | ~90 行 | **极低**（注意显式通过参数保留原有 `'-'` vs `'—'` 与 `0` 值显示差异，避免意外改变 UI 预期） |
| **`src/utils/stockCode.ts`** | - `normalizeAshareCode6(symbol): string`<br>- `toAshareTxSymbol(code): string`（**统一与后端 [ashare.go:69-70](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L69-L70) 对齐**：`6`/`9` 开头为 `sh`，`8`/`4` 开头为 `bj`，其余 `sz`；若已有 `sh`/`sz`/`bj` 前缀则保留）<br>- `normalizeSymbolForMarket(raw, market)`<br>- `getStockCode(row: { code?: string; symbol?: string }): string` | `TuesdayWorkspace.tsx:104-110`、`WednesdayWorkspace.tsx:85-91`、`ThemeReviewWorkspace.tsx:67-77`、`utils/staticExport.ts:315-323`、`ResultsTable.tsx:552`、`BatchDashboard.tsx:817` | ~40 行 | **极低**（同时修复 `ThemeReviewWorkspace.tsx:75` 将 `9` 开头误判为 `bj` 的潜在不一致） |

---

### 2.3 涨跌色规则（A 股红涨绿跌 vs 美股绿涨红跌）

| 建议名称 | 接口草案 | 涉及现有文件与行号 | 预计减少行数 | 迁移风险 |
| :--- | :--- | :--- | :---: | :--- |
| **`src/utils/colorScheme.ts`** | - `getMoveDirectionColors(colorScheme: ColorScheme): { upText: string; downText: string; upHex: string; downHex: string }`<br>- `getPriceChangeTextClass(val: number \| null \| undefined, colorScheme: ColorScheme): string` | `TuesdayWorkspace.tsx:95-102`、`WednesdayWorkspace.tsx:78-83`、`ResultsTable.tsx:118-119,554`、`BatchDashboard.tsx:117-118,819`、`AppearanceHistoryModal.tsx:82-83,246-253`、`KlineModal.tsx:359-360,517-519`、`ThemeReviewWorkspace.tsx:1458-1467` | ~55 行 | **极低**（纯映射函数，`UI_TOKENS` 已有 `crimson`/`emerald` 常量，可在 `styles/tokens.ts` 直接复用） |
| **`src/utils/themeTags.ts`** | 统一导出 `RELEVANCE_BADGE_CLASSES`、`CHARACTER_BADGE_CLASSES`、`RECOGNITION_BADGE_CLASSES`（可放在 `styles/tokens.ts` 与 `PATTERN_BADGE_CLASSES` 并列） | `ThemeReviewWorkspace.tsx:101-118`、`ThemeMindMap.tsx:40-57` | ~30 行 | **极低** |

---

### 2.4 表格列定义、Loading/Error/Empty 状态、排序/勾选/筛选骨架

| 建议名称 | Props / 接口草案 | 涉及现有文件与行号 | 预计减少行数 | 迁移风险 |
| :--- | :--- | :--- | :---: | :--- |
| **`useTableSelection<T>`** | `useTableSelection(getCode: (row: T) => string, visibleRows: T[]) => { selectedCodes, allSelected, toggleOne, toggleAll, clear, setSelectedCodes }` | `ResultsTable.tsx:88,196-238`、`BatchDashboard.tsx:86,240-282`、`TuesdayWorkspace.tsx:329-351,823-932`、`WednesdayWorkspace.tsx:867-870,1230-1260` | ~140 行 | **低**（纯状态集合操作，极易单测） |
| **`SortableTh`** | `<SortableTh label="收盘价" sortKey="close" currentKey={sortKey} asc={sortAsc} onSort={toggleSort} align="right" title="..." variant="chevron \| arrow" />` | `ResultsTable.tsx:430-538`、`BatchDashboard.tsx:725-801`、`TuesdayWorkspace.tsx:1337-1447,1717-2069,2318-2381`、`WednesdayWorkspace.tsx:371-387,542-678,1861-1986` | ~260 行 | **低**（建议统一 `aria-sort` 可访问性，目前 `TuesdayWorkspace` 窗口一和 `ResultsTable`/`BatchDashboard` 缺少 `aria-sort`） |
| **`StockTableToolbar`** & **`ExportActionButtons`** | 封装「搜索框 + 板块/30日频次筛选 + 批量加入主题 + 导出 CSV/代码 + 错误条」 | `ResultsTable.tsx:261-409`、`BatchDashboard.tsx:520-704`、`TuesdayWorkspace.tsx:1256-1301,1632-1683,2229-2291`、`WednesdayWorkspace.tsx:464-513,1772-1826` | ~200 行 | **低**（`staticMode` 切换客户端导出 vs 后端下载可内置或通过回调传入） |
| **`ScreenerStockTable`**（统一 `ResultsTable` 与 `BatchDashboard` 主表） | 接受 `rows: (StockRow \| ResonanceStockRow)[]`、`columns` 配置或 `mode: 'single' \| 'resonance'`、`renderLeadCells` / `extraFilters` 插槽，复用代码/名称/30日上榜/板块/行业主题/价格/涨跌/RS/量比/MA10/市值/操作列 | `ResultsTable.tsx:55-724`、`BatchDashboard.tsx:66-982` | ~380 行 | **中**（两者在 tie-breaker 排序、动态列 `setup_score`/`aligned_days` 与 `match_count` 列上存在业务差异，需通过列描述符/插槽保留行为一致） |
| **`TuesdayPoolSection`** & **`MondayCandidateSection`** | 1) 在 `TuesdayWorkspace` 中参照 `WednesdayWorkspace` 抽出 `TuesdayWindowSection`（或合并为跨周二/周三见通用的 `PoolWindowTableSection<TRow>`）<br>2) 把周二见/周三见几乎完全相同的「窗口一 · 周一冻结候选池（折叠 + 100条分页 + 导出 + 批量加主题）」抽成 `MondayCandidatePoolSection` | `TuesdayWorkspace.tsx:1198-2519`、`WednesdayWorkspace.tsx:248-818,1747-2107` | **~900 行** | **中**（涉及较多 state 下沉；可先拆 `TuesdayWorkspace` 内部三个窗口，再与 `WednesdayWorkspace` 合并窗口一与通用池表） |
| **`StatusStates`（`EmptyState` / `ErrorBanner` / `LoadingBox`）** | `<ErrorBanner message={...} onDismiss={...} />`、`<LoadingState text="..." />`、`<EmptyState title="..." description="..." icon={...} />` | `App.tsx:701-714,763-776,849-860,961-969`、`ThemeReviewWorkspace.tsx:906-920,922-933,1372-1376,1422-1442`、`PagesApp.tsx:464-493,549-554`、`AppearanceHistoryModal.tsx:129-138`、`KlineModal.tsx:816-844` | ~90 行 | **极低** |
| **`OverviewCollapsible`** & **`KpiCardGrid`** | 折叠概览条 + 4 列 KPI 卡片 | `FunnelAndCharts.tsx:216-309`、`BatchDashboard.tsx:386-478` | ~90 行 | **低** |

---

### 2.5 Modal 骨架、侧边栏骨架

| 建议名称 | Props / 接口草案 | 涉及现有文件与行号 | 预计减少行数 | 迁移风险 |
| :--- | :--- | :--- | :---: | :--- |
| **`ModalShell`** | `<ModalShell title={ReactNode} icon={ReactNode} badge={ReactNode} headerRight={ReactNode} maxWidthClass="max-w-xl" maxHeightClass="max-h-[88vh]" onClose={onClose} footer={ReactNode} closeOnEscape={!disableEsc}>{children}</ModalShell>`（统一 `fixed inset-0 z-50` 遮罩、点击遮罩关闭、`Esc` 键监听、`role="dialog" aria-modal="true"`） | `AddToThemeModal.tsx:80-162`、`AppearanceHistoryModal.tsx:74-125,303-317`、`LongbridgeSyncModal.tsx:41-101`、`ThemeImportModal.tsx:198-281,723-755`、`KlineModal.tsx:324-354,523-628` | ~150 行 | **低**（`KlineModal` 的方向键监听仍留在内部，通过 `onKeyDown` 或禁用 `ModalShell` 重复 Esc 即可） |
| **`HistorySidebarShell<T>`** | `<HistorySidebarShell title="历史记录" icon={...} count={items.length} emptyText="..." items={items} getKey={...} isActive={...} onSelect={...} onDelete={...} renderItem={(item, active) => ReactNode} />` | `HistorySidebar.tsx:62-319`、`TuesdayHistorySidebar.tsx:33-178`、`WednesdayHistorySidebar.tsx:33-184`、`PagesApp.tsx:377-460`（桌面端侧栏） | ~280 行 | **极低**（四个侧栏共享完全一致的 `w-11` 折叠态与 `w-64` 展开态容器及卡片左竖条交互） |
| **`useStockModals`**（App/PagesApp 共享弹窗控制器，可选） | 统一管理 `klineTarget`、`appearanceTarget` 及两者的互相跳转与上下切换 `onNavigate` | `App.tsx:96-109,976-1027`、`PagesApp.tsx:89-104,577-633` | ~80 行 | **低** |

---

## 3. 请求出口收口审查（对照 `AGENTS.md` 第 2 节）

对照 `AGENTS.md` 第 2 节约定（「前端只在 `src/frontend/src/api/` 适配一次运行时环境」「导出下载与外链跳转在桌面端统一收口」），全量检索 `fetch(`、`EventSource`、`window.open`、`target=`、`createObjectURL`、`SaveFileDialog`、`OpenExternalURL`、`GetAPIInfo` 后结果如下：

| 出口类别 | 现状评估 | 证据位置 | 是否完全收口 / 问题与建议 |
| :--- | :--- | :--- | :--- |
| **后端 API 请求 (`apiFetch`)** | **已收口** | `api/client.ts:214-232`；所有业务 API 集中在 `api` 对象 `L300-642` | 业务组件零直接 `fetch('/api/...')`。仅 `PagesApp.tsx:60-66` 使用原生 `fetch(url, { cache: 'no-cache' })` 读取静态 `./data/*.json`，属于独立静态快照入口的可接受用法。 |
| **桌面 Token 鉴权** | **已收口** | `api/client.ts:86-96,182-186,215-222,98-104` | 普通请求与文件下载统一从 `getAPIInfo()` 注入 `X-App-Token` Header；SSE 统一通过 `getTaskEventsUrl()` 拼接 `?token=`，符合 `AGENTS.md` 第 3 节红线 4。 |
| **SSE 事件流** | **已收口** | `api/client.ts:98-104,389-425` | `EventSource` 仅出现于 `client.ts:399`，`App.tsx:364` 通过 `api.subscribeTaskEvents` 订阅并在 `unmount` 时清理。 |
| **外链跳转** | **已收口** | `api/client.ts:106-122`；调用点：`KlineModal.tsx:611,836`、`ThemeReviewWorkspace.tsx:1796`、`ThemeMindMap.tsx:201`、`PagesApp.tsx:363` | 全仓库**无任何 `target="_blank"`**；所有 `<a>` 均拦截 `onClick` 并调用 `openExternalURL()`（桌面端走 `bridge.OpenExternalURL` -> `runtime.BrowserOpenURL`，Web 端走 `window.open(..., '_blank', 'noopener,noreferrer')`）。 |
| **导出下载** | **基本收口，有轻微重复** | `api/client.ts:124-212`；调用点：`ResultsTable.tsx:95`、`BatchDashboard.tsx:95`、`TuesdayWorkspace.tsx:948`、`WednesdayWorkspace.tsx:400,1312` | 1) 动态模式全部走 `downloadExportFile`，在桌面端自动调 `SaveFileDialog` 并前置 UTF-8 BOM。<br>2) **小瑕疵**：[utils/staticExport.ts:212-222](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L212-L222) 的 `triggerDownload` 与 [api/client.ts:124-135](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L124-L135) 的 `triggerWebTextDownload` 完全重复；[PagesApp.tsx:540-545](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/PagesApp.tsx#L540-L545) 有静态 CSV 直链 `<a href="./data/.../latest-resonance.csv">`（仅静态网页使用，不影响桌面端）。 |
| **Wails Bridge 类型定义** | **存在轻微漂移风险** | `api/client.ts:41-55` vs `wailsjs/go/main/App.d.ts` | `wailsjs/go/main/App.d.ts` 已随源码生成入库，但 `client.ts` 手写了一遍 `WailsAppBridge` 接口；建议保持一致或直接类型引用。 |
| **客户端直连实时行情 (`liveQuotes`)** | **双模式分流合理，并发工具重复** | `utils/liveQuotes.ts:18-287`、`api/client.ts:242-298` | `DEFAULT_USE_PROXY` 在非 Pages 模式默认走 `fetchLiveQuotesProxy`（后端 `/api/quotes/live`），Pages 静态模式走浏览器 `<script>` JSONP 兜底。但 `client.ts:260-280` 与 `liveQuotes.ts:185-207` 各自实现了一遍并发 Worker 池。 |

---

## 4. 后端适配器抽象评估（`src/internal/market`）

### 4.1 现状诊断

- **做得好的部分**：
  1. 对上游 (`screener`) 的隔离已到位：[src/internal/api/provider.go:16-231](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/provider.go#L16-L231) 将 `*market.Client` 适配为 `screener.MarketProvider` / `WednesdayProvider` / `TuesdayProvider`，`screener` 包不直接依赖 `market` 或网络。
  2. `flex.go`（`FlexFloat` / `FlexInt` / `ParseFlexFloat` / `ParseFlexInt`）和 `cache.go`（泛型 `TTLCache[K, V]`）复用度很高。
  3. 美股兜底已抽象出 `HistoryFallback` 接口（[types.go:206-208](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L206-L208)），由 `longbridge.Client` 实现。

- **当前主要重复与痛点**：
  1. **HTTP 请求样板代码高度重复（12+ 处）**：每处都要写 `http.NewRequestWithContext` → 设置 `User-Agent`/`Referer` → `client.Do(req)` → 状态码判断 → `defer resp.Body.Close()` → `json.NewDecoder(resp.Body).Decode(...)` → 错误包装。分布于：
     - `ashare.go`: `fetchTencentRankPage` (`L268-294`)、`fetchEMPage` (`L548-575`)、`fetchSinaSnapshotsWithOpts` (`L770-794`)、`fetchAShareDailyTencent` (`L979-1025`)、`fetchAShareDailyEastmoney` (`L1109-1127`)
     - `us.go`: `postTradingViewScan` (`L213-237`)、`fetchYahooChart` (`L415-453`)
     - `live.go`: `fetchLiveQuotesTencent` (`L209-227`)、`fetchLiveQuotesEastmoney` (`L359-380`)
     - `intraday.go`: `fetchIntradayTencentDayQuery` (`L200-219`)、`fetchIntradayEastmoneyTrends2` (`L299-318`)、`fetchIntradayEastmoney5Min` (`L378-397`)（三者均手写 6s `context.WithTimeout` + GET + JSON decode）
     - `lookup.go`: `lookupAShareTencent` (`L126-145`)、`lookupAShareEastmoney` (`L177-196`)、`lookupUSTradingView` (`L276-295`)
     - `f10.go`: `FetchCoreConcepts` (`L41-64`)
     - **安全性细节**：仅 `live.go:220` 与 `us.go:230` 使用 `io.LimitReader`，其余 10+ 处 `Decode` 未限制响应体上限（虽为可控行情源，统一封装 `doJSON` 时顺带加上 `io.LimitReader` 零成本更安全）。
  2. **重试策略散落且不一致**：仅 `fetchTencentRankPage`（3 次线性退避）、`fetchEMPage`（2 次 300ms）、`fetchAShareDailyTencent`（2 次 150ms*attempt）、`fetchYahooChart`（3 次仅对 HTTP 429 指数退避）有重试，其余接口无重试；均通过内联 `for attempt` 循环实现。
  3. **有界并发 Worker 池重复（5 处）**：`ashare.go:393-412`、`ashare.go:465-474`、`ashare.go:663-682`、`us.go:634-663`、`live.go:155-177` 均手写 `jobs chan` + `sync.WaitGroup` + `ctx.Err()` 检查。
  4. **A 股代码元数据转换重复（7 处）**：`ashareMarketPrefix` + `mktFlag` + `txSymbol` + `fmt.Sprintf("%d.%s", mktFlag, code6)` 逻辑分散在 `ashare.go:62-73,330-348,601-627,814-834,875-879,904-908`、`live.go:54-62`、`intraday.go:128-133`、`lookup.go:33-38`。
  5. **回退链样板重复（7 处）**：`FetchAShareSnapshots`、`FetchAShareTopTurnover`、`fetchAShareDailyBySymbol`、`FetchLiveQuotesWithOptions`、`FetchAShareIntradayCumAmounts`、`lookupAShare`、`lookupUS` 均为「按优先级遍历数据源 → 成功且非空即返回 → 若 `ctx.Err() != nil` 立即中止 → 汇总各源错误」。
  6. **杂项放置不当**：`asString(v any)` 定义在 `ashare.go:1163-1172`，实际被 `us.go`、`live.go`、`lookup.go` 跨文件调用，应归入 `flex.go`。

### 4.2 建议的接口与基础设施抽象草案

为保持对 `cmd/server`、`cmd/desktop` 与 `internal/api` 的零破坏兼容，建议保留 `*market.Client` 作为对外门面，同时抽出：**对外部可 Mock 接口（供 `api` 测试用）** + **内部统一 HTTP/重试/并发/数据源适配器**。

```go
// 1. 统一 HTTP 请求、超时、限流读取与重试工具（internal/market/http_client.go）
type RequestOptions struct {
    Headers    map[string]string
    Timeout    time.Duration     // 0 表示沿用 http.Client 默认超时
    MaxRetries int               // 0 表示不重试
    RetryOn    func(status int, err error) bool // 默认：网络错误或 5xx/429
    Backoff    func(attempt int) time.Duration
    MaxBody    int64             // 默认如 16 MiB
}

func (c *Client) doBytes(ctx context.Context, hc *http.Client, method, url string, body []byte, opts RequestOptions) ([]byte, int, error)
func doJSON[T any](ctx context.Context, c *Client, hc *http.Client, method, url string, body []byte, opts RequestOptions) (T, int, error)

// 2. 通用有界并发与回退链工具（internal/market/pipeline.go）
func runBounded[T, R any](ctx context.Context, items []T, workers int, fn func(context.Context, T) (R, error)) ([]R, []error, error)

type NamedSource[T any] struct {
    Name string
    Fn   func(context.Context) (T, error)
}
func fetchWithFallback[T any](ctx context.Context, sources []NamedSource[T], isValid func(T) bool) (T, string, error)

// 3. 统一 A 股代码元数据（internal/market/symbol.go）
type AShareSymbolMeta struct {
    Code6    string // "600519"
    Prefix   string // "sh" | "sz" | "bj"
    MktFlag  int    // 1 | 0
    StdSym   string // "600519.SH"
    TxSym    string // "sh600519"
    EMSecID  string // "1.600519"
    Board    string
}

// 4. 内部数据源适配器接口（便于单测替换单个上游，且新增源如新浪日线/F10备用源只需实现对应接口）
type AShareSnapshotSource interface {
    Name() string
    FetchSnapshots(ctx context.Context, opts AShareSnapshotOptions) ([]AShareSnapshot, error)
}

type DailyBarSource interface {
    Name() string
    FetchDaily(ctx context.Context, symbol string, limit int) ([]Bar, error)
}

type LiveQuoteSource interface {
    Name() string
    FetchLiveQuotes(ctx context.Context, items []liveCodeItem, opts LiveQuoteOptions) (map[string]LiveQuote, error)
}

type IntradayCurveSource interface {
    Name() string
    FetchIntradayCurve(ctx context.Context, sym AShareSymbolMeta, targetDate string) ([]float64, error)
}

// 5. 对外 Service 接口（可选，方便 internal/api 做 handler 单元测试与解耦 *market.Client 具体实现）
type MarketService interface {
    FetchAShareSnapshots(ctx context.Context, opts AShareSnapshotOptions) ([]AShareSnapshot, string, error)
    FetchAShareTopTurnover(ctx context.Context, topN int, useProxy bool) ([]AShareSnapshot, string, error)
    FetchAShareDaily(ctx context.Context, code string, limit int, useProxy bool) ([]Bar, string, error)
    FetchAShareIndexDaily(ctx context.Context, indexCode string, limit int, useProxy bool) ([]Bar, string, error)
    FetchAShareIntradayCumAmounts(ctx context.Context, code, targetDate string, useProxy bool) ([]float64, string, error)
    FetchUSSnapshots(ctx context.Context, strategy string, top int) ([]USSnapshot, string, error)
    FetchUSDaily(ctx context.Context, symbol, rng string) ([]Bar, string, string, error)
    FetchUSDailyBatch(ctx context.Context, symbols []string, rng string, workers int) (map[string][]Bar, int, error)
    FetchLiveQuotesWithOptions(ctx context.Context, codes []string, opts LiveQuoteOptions) ([]LiveQuote, error)
    FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error)
    GetKline(ctx context.Context, market, symbol, interval string) (*KlineData, error)
    LookupStock(ctx context.Context, market, rawSymbol string) (*StockLookup, error)
    GetTradingDays(ctx context.Context, market string, windowDays int) ([]string, error)
}
```

> **缓存抽象补充评估**：`TTLCache[K, V]` 已足够统一；无需强行把 `ashareDailyCache`（带交易时段判断与上海日历跨日清空）硬塞进 `TTLCache` 泛型中。建议仅给 `calendar.go` / `intraday.go` 补充明确的缓存策略注释即可，避免过度抽象。

---

## 5. 杂项（低优先级观察与个人项目取舍）

1. **`App.tsx` 中的周二见/周三见状态镜像代码**（[App.tsx:247-359,692-816](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L247-L359)）：`loadLatestWednesday` / `loadWednesdayRunDetail` / `refreshWednesdayHistory` / `handleDeleteWednesdayRun` 与对应周二见函数完全对称，Tab 渲染 JSX 也几乎对称。可在拆出 `HistorySidebarShell` 时顺手封装一个通用 `useFeatureRunHistory` 或直接保留（仅 ~100 行，清晰度尚可）。
2. **`ThemeReviewWorkspace.tsx` 内的三态基因下拉框**（[ThemeReviewWorkspace.tsx:1105-1143,1232-1275,1610-1766](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L1105-L1143)）：同一套 `relevance`/`character`/`recognition` `<select>` 在「快速入库」「筛选栏」「表格行内（A 股胶囊样式 + 美股紧凑样式）」各出现一次；可抽一个小组件 `<GeneTagSelects />` 统一 option 渲染。
3. **`ParameterPanel.tsx` 内部参数输入块**（[ParameterPanel.tsx:303-539](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ParameterPanel.tsx#L303-L539)）：A 股与美股高级参数表单网格有少量重复 `<label>` 样式，属正常表单代码，抽取收益不大。
4. **`types/screener.ts` 903 行**：类型定义集中在一个文件目前尚可管理；若后续继续扩展周二/周三见、题材复盘类型，可按域拆为 `types/{screener,theme,weeklyWindow}.ts` 并由 `types/index.ts` 重导出。
5. **静态资源导出链路小瑕疵**：[utils/staticExport.ts:212-222](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/staticExport.ts#L212-L222) 可复用 [api/client.ts:124-135](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L124-L135) 的 `triggerWebTextDownload`（注意 `client.ts` 本身无 Wails 强运行时副作用，静态模式也能安全导入）。

---

## 6. 建议的新目录结构与抽取优先级

### 6.1 建议的新目录结构

```text
src/
├── frontend/src/
│   ├── api/
│   │   └── client.ts                  # 唯一 HTTP / SSE / 桌面桥接 / 导出 / 外链出口
│   ├── hooks/                         # 【新增】纯逻辑与数据请求 Hooks
│   │   ├── useLiveQuotes.ts           # 实时行情拉取 + AbortController + 定时轮询
│   │   ├── useAutoRefresh.ts          # 通用防重入定时器
│   │   └── useTableSelection.ts       # 表格多选集合管理
│   ├── utils/
│   │   ├── format.ts                  # 【新增】价格/涨跌幅/成交额/短时间格式化
│   │   ├── stockCode.ts               # 【新增】A股/美股代码规范化与 txSymbol 统一映射
│   │   ├── colorScheme.ts             # 【新增】红涨绿跌 / 绿涨红跌统一语义色
│   │   ├── liveQuotes.ts
│   │   └── staticExport.ts
│   ├── styles/
│   │   ├── index.css
│   │   └── tokens.ts                  # 补充 RELEVANCE/CHARACTER/RECOGNITION 样式常量
│   ├── components/
│   │   ├── common/                    # 【新增】通用无业务骨架组件
│   │   │   ├── ModalShell.tsx         # 遮罩 + Esc + Header/Footer 骨架
│   │   │   ├── HistorySidebarShell.tsx# 折叠态/展开态历史侧栏骨架
│   │   │   ├── SortableTh.tsx         # 统一排序表头（含 aria-sort）
│   │   │   ├── StatusStates.tsx       # ErrorBanner / EmptyState / LoadingState
│   │   │   ├── OverviewCollapsible.tsx# 折叠概览条 + 4 KPI 卡片
│   │   │   └── StockTableToolbar.tsx  # 搜索 + 批量加主题 + CSV/代码导出栏
│   │   ├── screener/                  # 按业务域分组（可选，渐进迁移）
│   │   │   ├── ResultsTable.tsx
│   │   │   ├── BatchDashboard.tsx
│   │   │   ├── ScreenerStockTable.tsx # 抽出的选股结果核心表（单策略 & 共振复用）
│   │   │   ├── ParameterPanel.tsx
│   │   │   ├── FunnelAndCharts.tsx
│   │   │   └── HistorySidebar.tsx
│   │   ├── weekly/                    # 周二见 & 周三见共用窗口组件
│   │   │   ├── MondayCandidatePoolSection.tsx
│   │   │   ├── TuesdayWorkspace.tsx   # 内部窗口二/三复用 WindowTableSection
│   │   │   ├── WednesdayWorkspace.tsx
│   │   │   └── WeeklyHistorySidebars.tsx # 合并原 Tuesday/WednesdayHistorySidebar
│   │   ├── theme/
│   │   │   ├── ThemeReviewWorkspace.tsx
│   │   │   ├── ThemeMindMap.tsx
│   │   │   ├── ThemeImportModal.tsx
│   │   │   └── AddToThemeModal.tsx
│   │   └── modals/
│   │       ├── KlineModal.tsx
│   │       ├── AppearanceHistoryModal.tsx
│   │       └── LongbridgeSyncModal.tsx
│   └── types/
│       └── screener.ts
└── internal/market/
    ├── types.go                       # 公开 DTO、Client 与 MarketService 接口
    ├── http_client.go                 # 【新增】doBytes / doJSON / 重试退避 / LimitReader
    ├── pipeline.go                    # 【新增】runBounded / fetchWithFallback
    ├── symbol.go                      # 【新增】NormalizeAShareCode + AShareSymbolMeta
    ├── flex.go                        # 合并 asString
    ├── cache.go
    ├── sources_ashare.go / ashare.go  # 腾讯/东财/新浪适配器实现
    ├── sources_us.go / us.go          # TradingView / Yahoo v8 适配器实现
    ├── live.go
    ├── intraday.go
    ├── kline.go
    ├── lookup.go
    ├── f10.go
    └── calendar.go
```

---

### 6.2 抽取优先级（按「收益 / 风险」排序）

| 优先级 | 抽取项 | 预计减少行数 | 风险等级 | 是否零风险先做 | 说明 |
| :---: | :--- | :---: | :---: | :---: | :--- |
| **P0** | **`format.ts` + `stockCode.ts` + `colorScheme.ts` + 迁移三态标签常量至 `tokens.ts`** | ~215 行 | 极低 | **是（零风险）** | 纯函数抽取，不改变任何 React 组件树或状态流；同时消除 `9` 开头 `bj`/`sh` 与 `0` 成交额显示不一致问题。 |
| **P0** | **`HistorySidebarShell` 合并 `TuesdayHistorySidebar` / `WednesdayHistorySidebar` / `HistorySidebar`** | ~280 行 | 极低 | **是（零风险）** | 结构几乎逐行一致（88.2%），抽壳后卡片内容通过 `renderItem` 传入，视觉与交互 100% 保持不变。 |
| **P0** | **`ModalShell` + `StatusStates` + `SortableTh` + `useTableSelection`** | ~640 行 | 极低 | **是（零风险）** | UI 原子骨架抽取，逐个组件替换验证即可，无复杂状态耦合。 |
| **P0** | **后端 `market/` 抽 `http_client.go` + `pipeline.go` + `symbol.go` + 把 `asString` 移入 `flex.go`** | ~250 行 | 极低 | **是（零风险）** | 完全包内重构，不改任何导出函数签名，直接跑已有 `market_test.go`、`intraday_test.go` 与全量 `go test ./...` 即可 100% 回归。 |
| **P1** | **`useLiveQuotes` + `useAutoRefresh`** | ~215 行 | 低 | 否（需测竞态与定时器） | 消除三处高度复杂且容易漏改的 `AbortController` / `reqId` 并发保护样板；迁移后可在 `TuesdayWorkspace`、`WednesdayWorkspace`、`ThemeReviewWorkspace` 统一行为。 |
| **P1** | **拆分 `TuesdayWorkspace.tsx` 内部三窗口 + 抽取周二/周三共用 `MondayCandidatePoolSection`** | **~900 行** | 中 | 否（组件大、需人工回归） | **全仓库前端减重收益最大的一步**：`TuesdayWorkspace` 可从 2526 行降至 ~700 行，彻底解决最大单文件失控问题。 |
| **P1** | **抽取 `ScreenerStockTable`（合并 `ResultsTable` 与 `BatchDashboard` 共振主表）+ `OverviewCollapsible`** | ~470 行 | 中 | 否（需对齐静态页与桌面端排序/列差异） | 消除 `ResultsTable` 与 `BatchDashboard` 的 225 个重复窗口；注意保留 `BatchDashboard` 的多条件 tie-breaker 与 `ResultsTable` 的动态指标列。 |
| **P2** | **后端 `market/` 拆分 `AShareSnapshotSource` / `DailyBarSource` / `LiveQuoteSource` / `IntradayCurveSource` 接口及 `MarketService`** | ~80 行（主要提升扩展性） | 低-中 | 否（偏架构规范化） | 在不破坏现有 `*market.Client` 调用的前提下，方便未来新增数据源（如新浪日线/替代美股源）及针对 `internal/api` 做纯接口 Mock 测试。 |
| **P2** | **`App.tsx` 与 `PagesApp.tsx` 弹窗控制器 `useStockModals` 与周二/周三历史状态钩子** | ~160 行 | 低 | 否 | 待工作区拆分完成后顺带收尾，将 `App.tsx` 从 1072 行压缩至 ~600 行以内。 |
