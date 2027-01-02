# 系统架构与现状说明

> 本文档记录 **GiveMeMoney（FaCai）** 当前已落地的多端架构、核心业务模块、数据库结构及构建发布链路，随代码演进同步维护。

---

## 1. 项目概览与运行形态

项目基于 **纯 Go（`>= 1.26`，`CGO_ENABLED=0`）+ React / TypeScript / Vite** 构建，核心业务逻辑全部收拢在 `src/internal/`，前端通过 `src/embed.go`（`//go:embed all:frontend/dist`）嵌入二进制中，支持以下运行形态：

| 形态 | 入口 | 通信与鉴权 | 数据目录默认路径 | 界面差异 |
| :--- | :--- | :--- | :--- | :--- |
| **Wails v2 桌面端** | `src/cmd/desktop` | 内嵌 `127.0.0.1:0` 回环 HTTP 服务；每次启动生成随机 `X-App-Token`（SSE 走 `?token=`） | `os.UserConfigDir()/GiveMeMoney`（含 `webview2/` 与 `screener.db`） | 展示完整 4 个工作区（含桌面端专属「周二见」「周三见」） |
| **Web 服务端** | `src/cmd/server` | 默认监听 `127.0.0.1:8000`（`SERVER_ADDR` 可覆盖），同源托管 SPA 与 `/api/*` | `./data`（`APP_DATA_DIR` 可覆盖） | 隐藏「周二见」「周三见」入口，仅保留趋势选股与细分领域复盘 |
| **无状态 CLI** | `src/cmd/server -a` / `-u` | 不启动 HTTP 服务、不读写 SQLite；`stdout` 输出单行 `BatchOutput` JSON，日志走 `stderr` | 仅在设置时只读 `APP_DATA_DIR`（默认 `./data`）下的 `.env` | 无界面；`2>&1` 不可合并，以免污染 JSON |
| **静态快照前端** | `src/frontend/src/PagesApp.tsx` | `npm run build:pages` 构建至 `pages-dist/`，纯前端读取静态 JSON | 无后端 | 只读历史快照、K 线与 30 日上榜统计 |

> 说明：桌面端通过 `App` 暴露 `GetAPIInfo()`、`OpenExternalURL()`、`SaveFileDialog()` 三个极薄桥接方法；`src/internal/` 与 `src/cmd/server/` 严禁引入 `wails` 依赖；前端所有运行时差异均收口在 `src/frontend/src/api/client.ts`。

---

## 2. 目录结构

```text
FaCai/
├── AGENTS.md                 # AI 协作规范与已验证技术红线
├── README.md                 # 用户使用说明与 CLI 调用示例
├── build.ps1 / Debug.ps1 / Release.ps1  # 全端构建与测试脚本（输出到 output/）
├── .env.example              # 长桥凭证、代理与运行时覆盖模板
├── doc/                      # 项目文档（架构现状、API 与数据契约）
├── src/
│   ├── go.mod                # Go 1.26 module（CGO_ENABLED=0）
│   ├── embed.go              # 统一嵌入 all:frontend/dist
│   ├── cmd/
│   │   ├── desktop/          # Wails v2 桌面端壳层（main.go, app.go, wails.json, build/）
│   │   ├── server/           # Web 服务端 + 无状态 CLI（-a / -u）入口
│   │   └── cli/              # 预留独立 CLI 目录（当前无状态批跑已整合在 server -a/-u）
│   ├── internal/
│   │   ├── api/              # chi 路由、CORS 中间件、Token 鉴权、TaskManager、SSE 推送与行情出口 (quotes_handlers.go)
│   │   ├── config/           # 运行模式、数据目录、WebView2 路径、HTTP Transport 构造与 tzdata
│   │   ├── db/               # modernc.org/sqlite 读写池、增量迁移、仓储、30 交易日统计与导出
│   │   ├── longbridge/       # 长桥 OpenAPI（API Key / OAuth 2.0）、自选同步与错误分类
│   │   ├── market/           # A 股/美股声明式行情适配器、MarketService 接口、实时行情代理、K 线、F10 概念、日历与 TTLCache
│   │   ├── screener/         # 7 套选股策略、共振批跑、周二见/周三见算法与刷新状态机、美股扫描条件与画质过滤
│   │   ├── series/           # 纯基础时间序列与交易时段工具（Bar/WeeklyBar、W-FRI 周线聚合、241 格分时槽、USRangeRank）
│   │   └── theme/            # AI 文本/JSON 题材导入解析与校验
│   ├── integration_test.go   # 真实 SQLite WAL + api.NewHandler + SSE + CSV BOM 全链路集成测试
│   └── frontend/             # React 18 + TypeScript + Vite 6 + Tailwind CSS v4 + ECharts + Lightweight Charts
└── test/
    ├── golden/               # Python 原版算法对拍 Golden JSON（周线、画质、7 套策略）
    └── integration/          # 集成测试固定样本（题材导入等）
```

---

## 3. 核心模块现状

### 3.1 选股策略引擎（`src/internal/screener`）

- **已注册 7 套策略**（均支持 `ashare` 与 `us`）：
  1. `stage2`：Stage 2 趋势模板（多头排列、52 周强度、斜率、连续齐头天数 `align_days`）。
  2. `livermore`：Livermore 放量波段（站稳 50/200 日均线 + 10 日相对放量突破）。
  3. `vcp`：真·VCP 波动收缩（波动逐级收缩 + 右侧紧绷地量蓄势或突破）。
  4. `pocket_pivot`：口袋支点 + 均线粘合。
  5. `n_pullback`：N 字回踩二波（标志性放量阳柱启动后 2~7 日缩量回踩）。
  6. `ep_htf`：EP 跳空 / 高位旗形。
  7. `weekly_breakout`：周线大底突破（`W-FRI` 周线重采样 + 30 周均线走平转多）。
- **批跑与共振**：多选策略时走批量引擎（`RunAShareBatch` / `RunUSBatch`），对市场快照与 K 线拉取去重共享（记录 `dedup_saved_requests`），输出单策略结果与多策略共振汇总。
- **结果富化**：支持合并展示所属**行业**、**核心概念**（东财 F10 过滤噪声后）与用户**自建题材**，并在前端结果表中支持按行业/题材搜索、排序及一键加入题材。
- **画质与数值约定**：`clean_chart_filter` 仅作用于 5 套形态策略；与 Python 银行家舍入对齐（`RoundHalfEven`）。

### 3.2 桌面端专项工作区：「周二见」与「周三见」

前端在桌面端（`isDesktopRuntime() === true`）展示「周二见」与「周三见」页签，Web 端隐藏入口：

1. **周二见（`tuesday.go` + `tuesday_refresh.go` + `tuesday_handlers.go`）**
   - **窗口一（冻结候选池）**：基于上证指数 `sh000001` 定位目标交易周（或最近完整交易日），按成交额排序取 Top N（默认 `2500`，上限 `10000`；剔除 ST/退/新股/北交所与停牌等不合规标的后**不补足**），保留「周一最高价 ≤ 上一交易日最高价」的标的，并异步补全东财 F10 核心概念，持久化到 `tuesday_runs` 表。
   - **窗口二（周二实时/收盘冻结）**：周二盘中调用 `POST /api/tuesday/{run_id}/refresh` 拉取非精简实时行情（含当日最高价），筛选 `tue_amount > mon_amount` 写入窗口二；周二收盘后冻结窗口二名单，周三不再执行成交额筛选或重算窗口二。
   - **窗口三（周三破高独立窗口）**：周三盘中对齐窗口二剩余标的的前复权 `tue_high`，仅判断 **周三截至当前日内最高价 ＞ 周二全天最高价**（严格大于、不判断成交额），触发标的在单事务内原子写入窗口三（按代码去重）并从窗口二移出（永不回写）；周三收盘后锁定停止转移，窗口二未触发剩余标的保留至新周记录覆盖。支持主题显示、主题搜索、排序与导出。
2. **周三见（`wednesday.go` + `wednesday_live.go` + `wednesday_refresh.go` + `p2_handlers.go`）**
   - **窗口一（周一冻结候选池）**：基于 `sh000001` 锚定交易周的周一/周二/周三日期，取周一成交额 **Top 1500**（支持自定义 `top_n`，上限 `10000`）中 **周一最高价 > 上一交易日最高价** 且剔除退市/停牌的标的冻结为窗口一，并补全过滤噪声词表后的东财 F10 核心概念（历史已收盘周直接回填全部三窗口与并集）。
   - **窗口二（周二实时/收盘冻结）**：周二盘中调用 `POST /api/wednesday/{run_id}/refresh` 筛选「周二成交额 > 周一成交额」写入窗口二，周二收盘冻结并记录周二全天成交额。
   - **窗口三与最终并集**：周三盘中实时筛选「周三成交额 > 周二全天成交额」写入窗口三；周三收盘后自动对 **窗口二 ∪ 窗口三** 按股票代码去重取并集作为本周最终池并锁定。

### 3.3 题材复盘与导入（`src/internal/theme` + `src/internal/db/themes.go`）

- 支持 `ashare` / `us` 分市场题材管理（创建、归档、编辑、删除）、标的查重与批量添加。
- 关联标的包含三态标签：`relevance`（核心正宗 / 产业链受益 / 纯情绪蹭概念）、`character`（连板妖股 / 趋势中军 / 20cm弹性 / 跟风老庄）、`recognition`（老龙头 / 核心前排 / 补涨小弟）以及细分分支（`sub_theme`）与核心逻辑（`core_logic`）。
- A 股主题工作区自动通过 `/api/quotes/concepts` 补全核心概念标签展示（支持按概念关键词搜索），并集成实时价、涨跌幅、成交额与手动/定时（10s/30s/60s）刷新；美股保持原有复盘视图。
- 支持 AI 导入（`auto` / `json` / `text` 格式自动识别）、代码标准化、Dry-Run 校验预览与事务落库。
- 前端提供表格视图与思维导图视图（`ThemeMindMap`）双模式复盘。

### 3.4 行情适配、网络与缓存（`src/internal/market` + `src/internal/config`）

- **A 股**：默认 `Proxy: nil` + 强制 `tcp4`（避免系统代理或 IPv6 导致国内接口异常）。快照按 **腾讯排行（非周三见支持成交额早停） → 东财** 回退；日线按 **腾讯前复权 → 东财前复权** 回退；内置 `FlexFloat` / `FlexInt` 兼容上游异常字段；科创板 `688`/`689` 成交额统一规范化为元；实时行情支持 `lite=1` 精简传输（仅 `price`、`change_pct`、`amount`）。
- **美股**：扫描池使用声明式 TradingView America Scanner（内置扇区与行业中文映射 `us_industry_zh.go`，策略条件与黑名单由 `screener` 层注入）；日线以 **Yahoo Finance v8 `chart` API**（免 crumb、走环境变量代理，内置 429 冷却退避）为主，**长桥 `HistoryCandlesticksByDate`** 兜底。
- **交易日历**：主口径采用基准指数（A 股 `sh000001`、美股 `SPY`）最近 N 个交易日；离线/失败时回退到 SQLite 已完成运行观测到的交易日序列。
- **多级缓存**：进程内统一使用泛型并发安全 `TTLCache[K, V]`（美股日线 30m、K 线 10m、股票查询 `lookup` 5m、交易日历 10m、F10 概念有界 24h/空结果 10m、A 股非交易时段日线跨日失效）；在此基础上，`stock_concepts_cache`（14 天 TTL）与 `ashare_daily_cache`（非交易时段收盘/周末同周期复用，开盘前不跨夜复用防除权失真）支持 SQLite 持久化；`LookupStock` 优先查询本地 `stocks` 字典表，未命中再回退外部行情接口。

### 3.5 长桥自选同步（`src/internal/longbridge`）

- 支持 **API Key**（`LONGBRIDGE_APP_KEY` / `APP_SECRET` / `ACCESS_TOKEN`）与 **OAuth 2.0**（`LONGBRIDGE_OAUTH_CLIENT_ID`）双模式，显式读取进程环境变量与 `<DataDir>/.env`（进程变量优先，禁用 `cwd/.env` 隐式生效）。
- 设置 `LONGPORT_REGION=cn`（或 `LONGBRIDGE_REGION=cn`）时走 `https://openapi.longbridge.cn` + 直连 `tcp4`；选股与日常同步仅启用 `QuoteTransport = "http"`。
- 支持美股选股/共振结果 Dry-Run 预览与覆盖分组同步，以及从题材复盘一键推送至长桥 `【动态复盘】` 分组；区分致命错误（鉴权/限流/OAuth 失效/地区限制/网络超时直接中止）与单股代码无效等非致命错误（逐股回退并报告失败明细）。

---

## 4. SQLite 数据库现状（`src/internal/db`）

- **驱动与连接**：纯 Go `modernc.org/sqlite`，每条连接固定启用 `journal_mode(WAL)`、`busy_timeout(5000)`、`foreign_keys(1)`、`synchronous(NORMAL)` 与 JSON1；写库单连接（`MaxOpenConns=1`）+ 读库连接池（`MaxOpenConns=4`）分离避免 `SQLITE_BUSY`。
- **当前 Schema 版本**：`PRAGMA user_version = 5`（共 **10 张表**）：

| 版本 | 表名 | 用途 |
| :--- | :--- | :--- |
| v1 | `run_batches` | 多策略批量运行汇总记录（`market` 约束 `ashare \| us`） |
| v1 | `runs` | 单策略运行记录（`batch_id` 外键级联删除、`stats_json`、`params_json`） |
| v1 | `run_results` | 选股命中明细（`rank`、`symbol`、`trade_date`、`row_json` 等；v4 补齐 `trade_date` 冗余列与联合索引加速 30 日上榜统计） |
| v1 | `stocks` | 股票基础字典（`symbol` 主键、`name`、`market`；供题材关联与 `LookupStock` 本地快速命中） |
| v1 | `themes` | 复盘题材表（`(name, market)` 唯一约束、支持归档） |
| v1 | `stock_themes` | 题材-标的关联与三态标签（`relevance` / `character` / `recognition`） |
| v1 / v3 | `wednesday_runs` | 「周三见」三窗口冻结状态与周度结果（窗口一候选池、窗口二、窗口三、并集主池） |
| v2 / v3 | `tuesday_runs` | 「周二见」窗口一冻结候选池、窗口二冻结状态与独立窗口三原子转移结果 |
| v4 | `stock_concepts_cache` | 东财 F10 股票核心概念持久化缓存（14 天 TTL，非空落库） |
| v5 | `ashare_daily_cache` | A 股前复权日线持久化缓存（非交易时段收盘/周末同周期复用，防重启重复拉全市场） |

---

## 5. 测试、构建与发布链路

- **测试验证**：
  - `test/golden/` 保存与旧版 Python 对拍的固定行情样本（周线重采样、画质过滤、7 套策略 A 股/美股输出）。
  - 在先构建前端产出 `src/frontend/dist/` 后，于 `src/` 下以 `CGO_ENABLED=0 go test -count=1 ./...` 运行全量测试。
- **本地全端构建（`build.ps1` / `Debug.ps1` / `Release.ps1`）**：
  - 每次构建前清空 `output/` 中除 `data/` 与数据库文件外的旧产物，依次执行：前端构建 → `go test -count=1 ./...` → Wails v2 桌面端构建 → Windows/Linux 服务端交叉编译（`CGO_ENABLED=0`）。
  - Release 模式启用 `-ldflags="-s -w"`，输出 `GiveMeMoney-Release.exe`、`server-Release.exe`、`server-linux-Release`。
- **CI/CD（`.github/workflows/release.yml`）**：
  - 推送 `v*` 标签触发 `windows-latest` Runner 自动执行 `./Release.ps1`，重命名产出后自动发布至 GitHub Releases：
    - `GiveMeMoney-Windows-Desktop-<tag>.exe`
    - `GiveMeMoney-Windows-Server-<tag>.exe`
    - `GiveMeMoney-Linux-Server-<tag>`
