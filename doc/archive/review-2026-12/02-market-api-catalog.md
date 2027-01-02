> [!WARNING]
> **历史归档文档（2026-12-30 重构前基线 `e27e2ad`）**：本文中的部分缓存缺失、新浪兜底及 `us.go` 职责越界问题已在后续重构中调整（见 [归档说明](./README.md)）。请以当前源码与 [`doc/architecture.md`](../../architecture.md) 为准。

# FaCai 外部数据源与行情接口台账（审查报告）

> **审查基线**：Commit `e27e2ad5b41a23440d4452bb4090ad2393a535ee`（2026-12-30）
> **审查范围**：`src/internal/market`、`src/internal/longbridge`、`src/internal/screener`、`src/internal/api`、`src/internal/config`、`src/internal/db/appearances.go`、`src/cmd/` 及前端 `src/frontend/src/utils/liveQuotes.ts`、`src/frontend/src/api/client.ts` 与各工作区轮询组件。
> **声明**：本报告仅基于当前源码静态分析生成，**未进行外网实测请求**；所有涉及上游接口完整响应结构、未解析字段、服务端限流阈值及 ToS 风险的描述均标注为「基于代码推断」或「未验证」。响应样例均已脱敏。

---

## 目录

1. [总体架构与链路概览](#1-总体架构与链路概览)
2. [外部接口总台账](#2-外部接口总台账)
3. [分接口请求/响应样例与字段语义](#3-分接口请求响应样例与字段语义)
4. [专项分析一：字段瘦身建议](#4-专项分析一字段瘦身建议)
5. [专项分析二：替代方案对比](#5-专项分析二替代方案对比)
6. [专项分析三：请求浪费清单（按收益排序）](#6-专项分析三请求浪费清单按收益排序)
7. [专项分析四：数据一致性与边界核查](#7-专项分析四数据一致性与边界核查)
8. [专项分析五：健壮性评估与取舍区分](#8-专项分析五健壮性评估与取舍区分)
9. [杂项（低优先级/微瑕疵汇总）](#9-杂项低优先级微瑕疵汇总)
10. [待作者决策事项](#10-待作者决策事项)

---

## 1. 总体架构与链路概览

项目采用 **后端统一代理 + 静态 Pages 前端直连兜底** 的双态行情接入结构：

- **网络与传输基线**（[`src/internal/config/config.go:79-100`](file:///home/antigravity/RobertCXC/FaCai/src/internal/config/config.go#L79-L100)、[`src/internal/market/types.go:320-396`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L320-L396)）：
  - **A 股（国内源）**：默认 `Proxy: nil` + 强制 `tcp4`（`ashareDirectClient`，超时 10s），仅在用户显式传 `use_proxy=true` 时切换 `ashareProxyClient`（走环境变量 `HTTP_PROXY`/`HTTPS_PROXY`）。
  - **美股（海外源）**：固定走环境变量代理 + 双栈（`usClient`，超时 15s）。
  - **长桥 OpenAPI**：通过 `cfg.Client` 注入独立 `*http.Client`（超时 20s，[`src/internal/longbridge/client.go:22,183-199`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/client.go#L22)）；启用 CN 直连时采用 `Proxy: nil` + `tcp4` + `https://openapi.longbridge.cn`；强制 `QuoteTransport = "http"` 避免建 WebSocket 长连接（[`src/internal/longbridge/client.go:230`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/client.go#L230)）。
- **核心路由策略**：
  - **A 股市场快照**：腾讯排行 → 东方财富 `clist` → 新浪列表（[`src/internal/market/ashare.go:149-220`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L149-L220)）。
  - **A 股历史日线 / 基准日历**：腾讯前复权日线 → 东方财富前复权日线（[`src/internal/market/ashare.go:870-954`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L870-L954)）。
  - **A 股实时行情**：桌面/Web 端经 `/api/quotes/live` 代理走「腾讯 `qt.gtimg.cn` → 东财 `ulist.np/get`」；静态 GitHub Pages 模式（`VITE_PAGES_MODE=true`）在浏览器端经 `<script>` / JSONP 直连同一主备链路（[`src/frontend/src/utils/liveQuotes.ts:18-287`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts#L18-L287)）。
  - **A 股分时成交额**：腾讯 `day/query` → 东财 `trends2/get` → 东财 5 分钟 K 线（**注意：当前仅单元测试调用，生产路径无调用方**，见 [`src/internal/market/intraday.go:112-181`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L112-L181)）。
  - **A 股核心概念（F10）**：东财 `CoreConception/PageAjax` 无兜底，失败静默降级 `[]`（[`src/internal/market/f10.go:23-73`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L23-L73)）。
  - **美股初筛与行业**：TradingView `america/scan`（[`src/internal/market/us.go:208-371`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L208-L371)）。
  - **美股日线 / 基准日历**：Yahoo Finance v8 `chart` → 长桥 `HistoryCandlesticksByDate`（[`src/internal/market/us.go:533-597`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L533-L597)）。

---

## 2. 外部接口总台账

> 共梳理出 **13 个外部数据接口**（A 股 9 个、美股/长桥 4 个；不含仅作浏览器外链跳转的 `quote.eastmoney.com/{sym}.html` 与 `tradingview.com/chart`）。

| 接口/提供方 | 调用位置(文件:函数) | URL/方法/关键参数 | 用途(日线/分时/实时/F10/行业/自选) | 请求字段 vs 代码实际使用字段(标出多余) | 响应体量级/调用频率/缓存 TTL | 并发/限流/重试/超时/代理 | 稳定性与风险(非官方?易变?反爬?ToS?) | 失败降级/兜底 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1. 腾讯财经 - A 股成交额排行** | `market/ashare.go`: `fetchTencentRankPage`、`fetchTencentSnapshotsWithOpts`、`FetchAShareSnapshots`、`FetchAShareTopTurnover` | `GET https://proxy.finance.qq.com/cgi/cgi-bin/rank/hs/getBoardRankList`<br>`board_code=aStock&sort_type=turnover&direct=down&offset&count=200&_appver=11.17.0` | **初筛快照 / 成交额榜**<br>（全市场扫描、`周二见`周一直接取 TopN） | **返回无字段筛选**：解析 15 字段（`code, name, zxj, zdf, zf, volume, turnover, hsl, lb, zsz, ltsz, pe, zdf_d60, zdf_w52, state`）。<br>**多余**：`pe` 解析后在 `api/provider.go:47-75` 丢弃未传给选股；另有其他未解析响应字段（基于代码推断） | ~45–70 KB/页（200只，基于代码推断）；全市场 ~25 页，早停 ~5–15 页，Top2500 为 13 页；**无缓存** | TopN 并发 10；全市场首屏后波次并发 6（早停 4）；3 次重试（200/400ms）；10s 超时；默认直连 `tcp4` | 非官方移动端/Web 接口；`_appver` 依赖协议版本；频繁并发翻页可能触发限流（未验证） | 东财 `clist/get` → 新浪 `getHQNodeData` |
| **2. 东方财富 - A 股板块排行快照** | `market/ashare.go`: `fetchEastmoneySnapshotsWithOpts` | `GET https://push2.eastmoney.com/api/qt/clist/get`<br>`pn, pz=100, po=1, np=1, ut, fltt=2, invt=2, fid={f10\|f6\|f24}, fs, fields` | **初筛快照 / 成交额榜（备用）**<br>兼带 `f100` 行业 | **普通请求 20 字段** (`f2,f3,f5,f6,f7,f8,f10,f12,f13,f14,f15,f16,f17,f18,f20,f21,f24,f25,f26,f100`)：**多余 `f17, f18, f25`**（未解析），`f21` 流通市值传下游未使用。<br>**TopTurnover 请求 8 字段** (`f2,f3,f6,f12,f13,f14,f20,f100`)：**多余 `f2, f3, f20`**（周二见未用） | ~25–35 KB/页（100只，基于代码推断）；全市场最多 64 页；**无缓存** | TopN 并发 4；全市场串行翻页（支持早停）；2 次重试（300ms）；10s 超时；默认直连 `tcp4` | 非官方行情接口；对高频无 Cookie/高频并发较敏感，偶发断连或 `data:null`（基于代码推断） | 新浪 `getHQNodeData` |
| **3. 新浪财经 - A 股行情列表** | `market/ashare.go`: `fetchSinaSnapshotsWithOpts` | `GET https://vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/Market_Center.getHQNodeData`<br>`page, num=80, sort=amount, asc=0, node=hs_a` | **初筛快照 / 成交额榜（二级备用）** | **无服务端字段筛选**，返回约 20+ 字段对象（基于代码推断）；代码仅解码 `sinaListItem` 11 字段（`code,name,trade,changepercent,high,low,volume,amount,turnoverratio,mktcap,nmc`），其中 `nmc` 下游未用，其余 10+ 字段全多余 | ~30–40 KB/页（80只，基于代码推断）；最多 49 页；**无缓存** | 纯串行；每页固定 `sleep 50ms`；**无重试**；10s 超时；默认直连 `tcp4` | 非官方老旧接口；高频翻页极易 HTTP 456/封 IP（未验证）；`node=hs_a` **缺北交所** | 报错终止快照流程 |
| **4. 腾讯财经 - A 股前复权日线 & 校验** | `market/ashare.go`: `fetchAShareDailyTencent`<br>`market/lookup.go`: `lookupAShareTencent` | `GET https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newfqkline/get`<br>`param={txSymbol},day,,,{days},qfq&type=rtjson` | **日线 / 指数日历 / 周线底座 / 股票校验** | 返回 `qfqday`/`day`（每行 9 列）+ `qt` 节点。<br>**日线场景**：仅用行 `[0..5,8]`，**`row[6]`, `row[7]` 及整个 `qt` 节点多余**；<br>**Lookup 场景**：传 `days=5`，仅用 `qt[sym][1]` 与存在性，5 天 K 线主体几乎全多余 | 单只 320 日 ~25–35 KB（基于代码推断）；批跑 500–800 次，周二/三见回溯可达 **~5000 次**；`ashareDailyCache`（仅非交易时段有效，跨日失效）、`klineCache` 600s、`lookupCache` 300s、`calendarCache` 10m | 受上层 worker 控制（选股 12~24、周三见 24~32、周二见 32~48、历史补算 12）；单请求独立超时 **5s**；2 次重试（150ms）；默认直连 `tcp4` | 非官方接口；48 并发全市场拉取有短时限流/超时风险（基于代码推断）；科创板 `row[5]` 单位为股而非手 | 东财 `kline/get` |
| **5. 东方财富 - A 股 K 线（日/5m）& 校验** | `market/ashare.go`: `fetchAShareDailyEastmoney`<br>`market/lookup.go`: `lookupAShareEastmoney`<br>`market/intraday.go`: `fetchIntradayEastmoney5Min` | `GET https://push2his.eastmoney.com/api/qt/stock/kline/get`<br>`secid, fields1, fields2, klt={101\|5}, fqt=1, end=20500101, lmt` | **日线（备用）/ 股票校验（备用）/ 5 分钟分时（二级备用，目前生产未调用）** | **日线**：`fields1=f1..f6`（全多余，不用头字段），`fields2=f51..f57`（全用）；<br>**Lookup**：`fields1=f1..f6` 多余，`lmt=5` 仅需 `lmt=1`；<br>**5m 分时**：`fields1=f1..f6` 多余，`fields2=f51..f57` 中 **`f52..f56`（OHLCV）全多余**，仅用 `f51,f57`，且 `lmt=2500` 过长 | 日线 320 日 ~20 KB；5m 2500 条 ~140 KB（基于代码推断）；日线/分时共用上层缓存；Lookup 300s | 随上层并发；**无重试**；日线 10s 客户端超时，5m 线 6s 独立超时；默认直连 `tcp4` | 非官方历史 K 线接口；`klt=101` 较稳，但无重试时单次抖动即失败 | 日线/Lookup/5m 均为末端兜底，失败返回错误 |
| **6. 腾讯财经 - A 股分时资金流（遗留未使用）** | `market/intraday.go`: `fetchIntradayTencentDayQuery`（仅 `intraday_test.go` 调用） | `GET https://proxy.finance.qq.com/ifzqgtimg/appstock/app/day/query`<br>`code={txSymbol}` | **分时累计成交额**<br>（**生产无调用方，遗留死代码**） | 返回近 5 日每分钟 `"HHMM price vol cumAmt"`；仅用 `fields[0]` 与 `fields[3]`（**价格、成交量多余**；且一次性返回 5 天仅取 1 天） | ~40–60 KB/只（5 天×241 条，基于代码推断）；生产调用频率 **0**；`ashareIntradayCache` 6h（历史或闭市） | 无批量接口，单股 6s 超时；**无重试**；默认直连 `tcp4` | 非官方接口；仅保留近 5 个交易日 | 东财 `trends2/get` → 东财 `kline/get?klt=5` |
| **7. 东方财富 - A 股 1 分钟分时（遗留备用）** | `market/intraday.go`: `fetchIntradayEastmoneyTrends2`（仅 `intraday_test.go` 调用） | `GET https://push2his.eastmoney.com/api/qt/stock/trends2/get`<br>`secid, ndays=5, iscr=0, ut, fields1=f1..f13, fields2=f51..f58` | **分时成交额（备用，生产无调用方）** | `fields1=f1..f13` **全部多余**（未使用）；`fields2=f51..f58` **多余 `f52..f56,f58`**（仅用 `f51` 时间和 `f57` 成交额）；`ndays=5` 当日场景多余 | ~50–70 KB/只（5 天×241 条，基于代码推断）；生产调用频率 **0**；6h 缓存 | 单股 6s 超时；**无重试**；默认直连 `tcp4` | 非官方接口；仅支持近 5 个交易日 | 东财 `kline/get?klt=5` |
| **8. 腾讯财经 - A 股批量实时行情** | **后端**：`market/live.go`: `fetchLiveQuotesTencent`（被 `/api/quotes/live`、周二/三见 refresh 调用）<br>**前端**：`utils/liveQuotes.ts`: `fetchTencentBatch`（Pages 静态模式） | `GET https://qt.gtimg.cn/q={txSymbols逗号拼接}&_={ts}`<br>（前端用 `<script>` 注入全局变量 `v_{sym}`） | **实时报价**（现价、涨跌幅、成交额、日内最高、时间戳） | **无服务端字段裁剪**，固定返回 50+ `~` 分隔字段（含五档盘口等）。<br>非精简模式用 11 字段；**后端 `Lite=true` 仍拉全量 50+ 字段，仅转给前端时裁剪为 3 字段**；前端 JSONP 仅用 5 字段 | ~18–22 KB/批（60只，基于代码推断）；轮询 10s/30s/60s 或手动刷新；**无缓存** | 每批 **60 只**；后端并发 3（前端代理外层又并发 3，**嵌套可达 9 并发**）；前端 JSONP 并发 4；**无重试**；后端 10s / 前端 8s 超时；直连 `tcp4` | 非官方老牌接口，可用性较高；固定 GBK 编码（后端已做 `0x7E` 避让） | 东财 `ulist.np/get`（后端支持仅对失败批次缺失股按需补拉） |
| **9. 东方财富 - A 股批量实时行情** | **后端**：`market/live.go`: `fetchLiveQuotesEastmoney`<br>**前端**：`utils/liveQuotes.ts`: `fetchEastmoneyBatch` | `GET https://push2.eastmoney.com/api/qt/ulist.np/get`<br>`fltt=2&fields={f12,f2,f3,f6 \| 全9字段}&secids={0\|1.code6...}`（前端追加 `&cb=` JSONP） | **实时报价（备用）** | 精简模式请求 `f12,f2,f3,f6`（**0 多余**）；非精简请求 `f12,f2,f18,f3,f6,f15,f16,f17,f5`（**0 多余**）。**缺少时间戳字段** | 精简 ~3–4 KB/批，全量 ~6–8 KB/批（60只，基于代码推断）；仅主源失败或部分缺失时调用；**无缓存** | 每批 60 只；后端并发 3 / 前端并发 4；**无重试**；10s / 8s 超时；直连 `tcp4` | 非官方接口；高频轮询可能限流；缺 `Time` 导致周二见回退本机时钟 | 报错返回给前端/调用方 |
| **10. 东方财富 - F10 核心概念** | `market/f10.go`: `FetchCoreConcepts` <- `themes_enrich.go`、`wednesday.go`、`tuesday.go`、`wednesday_refresh.go` (`/api/quotes/concepts`) | `GET https://emweb.securities.eastmoney.com/PC_HSF10/CoreConception/PageAjax`<br>`code={SH\|SZ}{code6}` | **F10 概念标签**（选股富化、周二/三见、题材工作区） | **无服务端字段裁剪**，返回 `ssbk` 全字段 + `hxtc` 核心题材长文；代码**仅用 `ssbk[].BOARD_NAME`**，其余字段与 `hxtc` 全部多余 | ~8–25 KB/只（含长文 JSON，基于代码推断）；单股 1 次：批跑 100~300 次，周二见可达 ~1000 次，题材区每批 ≤100；**仅 `/api/quotes/concepts` 有永久无上限 `Server.conceptsCache`（不缓存空值），选股/周二/周三见无缓存！** | 选股/周二/三见并发 `min(16, workers)`；`/api/quotes/concepts` 并发 8；**无重试**；6s / 5s 超时；默认直连 `tcp4` | 非官方 Web Ajax 接口；对并发较敏感，长文本载荷大，偶发超时或空响应 | 静默降级为 `[]`，不阻塞主流程 |
| **11. TradingView - 美股扫描器** | `market/us.go`: `postTradingViewScan`、`FetchUSSnapshots`<br>`market/lookup.go`: `lookupUSTradingView` | `POST https://scanner.tradingview.com/america/scan`<br>JSON Body：`filter`, `columns`, `sort`, `range` | **美股初筛快照 / 扇区与行业分类 / 美股校验（备用）** | 扫描请求 `tvColumns` 21 列；**多余 `volume`**（映射进 `USCandidate.Volume` 后全站未读取）；图型策略还多拉了不用作前置过滤的 `SMA10/Perf.*` 等列；Lookup 仅请求 4 列（0 多余） | ~15–80 KB/次（80–300 只，基于代码推断）；单/批跑 1~8 次（7 策略并发发 8 次，`ep_htf` 发 2 次）；**无缓存** | 多策略 `RunUSBatch` 并发 4；`ep_htf` 并发 2；**无重试**；429 直接中止报错；15s 超时；走环境变量代理 | 非官方公开 Screener API；易受 ToS 变更或高频 **HTTP 429** 影响（尤其多策略并发 8 次） | 扫描无兜底；Lookup 为 Yahoo 兜底 |
| **12. Yahoo Finance - v8 Chart** | `market/us.go`: `fetchYahooChart`、`FetchUSDaily`、`FetchUSDailyBatch`<br>`market/lookup.go`: `lookupUSYahoo` | `GET https://query1.finance.yahoo.com/v8/finance/chart/{yfSymbol}`<br>`range={5d\|1mo\|3mo\|6mo\|1y\|18mo\|2y}&interval=1d` | **美股前复权日线 / `SPY` 交易日历 / K 线弹窗 / 美股校验（主）** | **无服务端字段裁剪**，返回 `meta` 完整元数据（含 `currentTradingPeriod`、`validRanges` 等冗余）、`timestamp`、`quote`、`adjclose`；日线用 `shortName/longName/timezone/OHLCV/adjclose`；Lookup 传 `range=5d` 多拉 4 天 K 线 | ~15–35 KB/只（18mo/2y，基于代码推断）；批跑几十至数百只；`usDailyCache` **30m**（大 range 向下切片）、`klineCache` **600s**、`lookupCache` **300s**、`calendarCache` **10m** | `FetchUSDailyBatch` 并发 6~16（`RunUSBatch` 用 12）；**仅 429 重试 3 次**（400/800ms）；其他错误不重试；15s 超时；走环境变量代理 | 非官方 v8 接口（免 crumb 绕开 v10 401）；对高并发极易触发 **429**，Yahoo 随时可能收紧 UA/crumb 校验 | 日线回退长桥 `HistoryCandlesticksByDate`；Lookup 回退 TradingView；日历回退 DB 已观测日期 |
| **13. 长桥证券 - OpenAPI (`openapi-go v0.34.0`)** | `longbridge/client.go`: `FetchUSHistory`、`HistoryCandlesticksByDate`、`WatchedGroups`、`CreateWatchlistGroup`、`UpdateWatchlistGroup`<br>`longbridge/sync.go`: `SyncRows`、`PushThemeToDynamicReview` | SDK (`QuoteTransport="http"`)<br>默认全球 `openapi.longbridge.com` 或 CN `https://openapi.longbridge.cn`（REST/Protobuf 封装，基于代码推断） | **美股前复权日线（兜底）/ 美股自选分组读写** | **日线**：返回 `Timestamp, Open, High, Low, Close, Volume, Turnover`（`Turnover` 存 `Bar.Amount`，美股策略未用）；<br>**自选**：仅用 `Group.Id, Name, Securites[].Symbol` | 日线 ~20–40 KB/只（基于代码推断）；仅 Yahoo 失败兜底或用户手动同步/推送自选时调用；**无独立缓存**（日线兜底成功后写入 `usDailyCache` 30m） | 自选写操作串行；批量推送失败且非致命错误时回退**逐股串行全量替换（O(N) 请求）**；**无重试**；20s 超时；CN 直连 `tcp4`，否则走环境代理 | **官方 SDK（稳定合规）**；需开户凭证（API Key 或 OAuth 2.0）；受网关限流（`429` / `459101`）与区域限制约束；注意 `credentials.go:97` **未读取 `.env.example` 中的 `LONGPORT_REGION`** | 致命错误直接中止报错；推自选单股无效时逐股回退并报告明细 |

---

## 3. 分接口请求/响应样例与字段语义

> 以下请求示例均摘自源码构造逻辑；响应样例除已明确声明的 mock 结构外，均标明 **「基于代码推断」** 并已做完全脱敏处理。

### 3.1 腾讯财经 - A 股成交额排行 (`getBoardRankList`)

- **最小请求示例**（[`src/internal/market/ashare.go:254-261`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L254-L261)）：
  ```http
  GET https://proxy.finance.qq.com/cgi/cgi-bin/rank/hs/getBoardRankList?_appver=11.17.0&board_code=aStock&sort_type=turnover&direct=down&offset=0&count=200 HTTP/1.1
  User-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36
  Referer: https://gu.qq.com/
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:218-244`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L218-L244) 推断）：
  ```json
  {
    "code": 0,
    "data": {
      "rank_list": [
        {
          "code": "sh600000",
          "name": "示例股份",
          "zxj": "12.50",
          "zdf": "2.10",
          "zf": "3.45",
          "volume": "100000",
          "turnover": "12500.0",
          "hsl": "1.50",
          "lb": "1.35",
          "zsz": "100.0",
          "ltsz": "80.0",
          "pe": "15.2",
          "zdf_d60": "18.5",
          "zdf_w52": "35.2",
          "state": ""
        }
      ]
    }
  }
  ```
- **关键字段含义**：
  - `turnover`：当日累计成交额，单位 **万元**（代码中 `* 1e4` 转为元，[`ashare.go:340`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L340)）。
  - `zsz` / `ltsz`：总市值 / 流通市值，单位 **亿元**（`api/provider.go:66-67` `* 1e8` 转为元）。
  - `zxj` / `zdf` / `zf` / `hsl` / `lb`：最新价（元，**未复权实时价**）、涨跌幅（%）、振幅（%）、换手率（%）、量比。
  - `state`：股票状态（如 `"S"` 停牌、`"D"` 退市）。
  - 时区：`Asia/Shanghai` 盘中实时快照；**缺失 `high`、`low`、`list_date`、`industry`**。

---

### 3.2 东方财富 - A 股板块排行快照 (`clist/get`)

- **最小请求示例**（[`src/internal/market/ashare.go:533-544`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L533-L544)）：
  ```http
  GET https://push2.eastmoney.com/api/qt/clist/get?pn=1&pz=100&po=1&np=1&ut=bd1d9ddb04089700cf9c27f6f7426281&fltt=2&invt=2&fid=f24&fs=m%3A0%2Bt%3A6%2Cm%3A0%2Bt%3A80%2Cm%3A1%2Bt%3A2%2Cm%3A1%2Bt%3A23&fields=f2,f3,f5,f6,f7,f8,f10,f12,f13,f14,f15,f16,f17,f18,f20,f21,f24,f25,f26,f100 HTTP/1.1
  Referer: https://quote.eastmoney.com/
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:285-303`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L285-L303) 推断）：
  ```json
  {
    "data": {
      "diff": [
        {
          "f2": 90.5,
          "f3": 3.2,
          "f5": 50000,
          "f6": 450000000,
          "f7": 4.1,
          "f8": 2.5,
          "f10": 1.45,
          "f12": "688000",
          "f13": 1,
          "f14": "示例科创",
          "f15": 91.2,
          "f16": 87.5,
          "f17": 88.0,
          "f18": 87.69,
          "f20": 700000000000.0,
          "f21": 200000000000.0,
          "f24": 12.3,
          "f25": 25.0,
          "f26": 20200716,
          "f100": "半导体"
        }
      ]
    }
  }
  ```
- **关键字段含义**：
  - `fltt=2`：返回浮点实数（元 / %），非 `fltt=1` 的放大整数。
  - `f5`：成交量，单位 **手**（基于代码推断，`ashare.go:638`）；`f6`：成交额，单位 **元**。
  - `f20` / `f21`：总市值 / 流通市值，单位 **元**（代码中 `/ 1e8` 转为亿元，[`ashare.go:604-611`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L604-L611)）。
  - `f13`：市场标志（`1`=上交所 `sh`，`0`=深交所 `sz`）。
  - `f26`：上市日期整数 `YYYYMMDD`；`f100`：东财所属行业名称；`f24`：60 日涨跌幅（%）。
  - **缺 `Perf52W` 与 `State`**（停牌股通常 `f2`/`f6` 返回 `"-"`，由 `FlexFloat` 过滤）。

---

### 3.3 新浪财经 - A 股行情列表 (`getHQNodeData`)

- **最小请求示例**（[`src/internal/market/ashare.go:761-768`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L761-L768)）：
  ```http
  GET https://vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/Market_Center.getHQNodeData?page=1&num=80&sort=amount&asc=0&node=hs_a&symbol= HTTP/1.1
  Referer: https://vip.stock.finance.sina.com.cn/
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:322-334`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L322-L334) 推断）：
  ```json
  [
    {
      "symbol": "sz300000",
      "code": "300000",
      "name": "示例创业",
      "trade": "250.00",
      "changepercent": "1.50",
      "high": "252.00",
      "low": "246.00",
      "volume": 1000000,
      "amount": 250000000,
      "turnoverratio": 0.90,
      "mktcap": 110000000,
      "nmc": 95000000
    }
  ]
  ```
- **关键字段含义**：
  - `volume`：成交量，单位 **股**（代码 `/ 100.0` 转为手，[`ashare.go:817`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L817)）。
  - `amount`：成交额，单位 **元**；`mktcap` / `nmc`：总市值 / 流通市值，单位 **万元**（`/ 1e4` 转为亿元，[`ashare.go:822-827`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L822-L827)）。
  - `node=hs_a`：仅沪深 A 股，**不含北交所**。

---

### 3.4 腾讯财经 - A 股前复权日 K 线 (`newfqkline/get`)

- **最小请求示例**（[`src/internal/market/ashare.go:969-972`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L969-L972)）：
  ```http
  GET https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newfqkline/get?param=sh600000,day,,,320,qfq&type=rtjson HTTP/1.1
  Referer: https://gu.qq.com/
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:365-377,582-592`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L365-L377) 推断）：
  ```json
  {
    "code": 0,
    "data": {
      "sh600000": {
        "qfqday": [
          ["2026-12-28", "10.00", "10.50", "10.80", "9.90", "120000", {}, "1.20", "12600.0"]
        ],
        "qt": {
          "sh600000": ["1", "示例银行", "600000", "10.50"]
        }
      }
    }
  }
  ```
- **关键字段含义**：
  - `qfqday`（指数无复权时退回 `day`）：每行下标 `[0]=日期(YYYY-MM-DD, Asia/Shanghai), [1]=开盘(元), [2]=收盘(元), [3]=最高(元), [4]=最低(元), [5]=成交量, [6]=除权元信息, [7]=换手率(%), [8]=成交额(万元)`。
  - **复权**：参数 `qfq` 为 **前复权**。
  - **单位陷阱**：`row[5]` 在主板/创业板为 **手**，在 **科创板（`688`/`689`）为股**；`row[8]` 全板块均为 **万元**（`* 10000` 转元，缺失时非科创板按 `close * vol * 100`、科创板按 `close * vol` 回算，[`ashare.go:1063-1076`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L1063-L1076)）。

---

### 3.5 东方财富 - A 股 K 线 (`stock/kline/get`)

- **最小请求示例**（日线 [`ashare.go:1099-1107`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L1099-L1107)；5m [`intraday.go:365-373`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L365-L373)）：
  ```http
  GET https://push2his.eastmoney.com/api/qt/stock/kline/get?secid=1.600000&fields1=f1,f2,f3,f4,f5,f6&fields2=f51,f52,f53,f54,f55,f56,f57&klt=101&fqt=1&end=20500101&lmt=320 HTTP/1.1
  Referer: https://quote.eastmoney.com/
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:399-406`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L399-L406) 推断）：
  ```json
  {
    "data": {
      "name": "示例银行",
      "klines": [
        "2026-12-28,10.00,10.50,10.80,9.90,120000,126000000.0"
      ]
    }
  }
  ```
- **关键字段含义**：
  - `klt=101` 为日线，`klt=5` 为 5 分钟线；`fqt=1` 为 **前复权**。
  - `klines` 逗号分隔：`[0]=日期/时间(Asia/Shanghai), [1]=开, [2]=收, [3]=高, [4]=低(元), [5]=成交量(全市场统一为手), [6]=成交额(元)`。

---

### 3.6 腾讯财经 - A 股 1 分钟分时 (`day/query`，生产未使用)

- **最小请求示例**（[`src/internal/market/intraday.go:195`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L195)）：
  ```http
  GET https://proxy.finance.qq.com/ifzqgtimg/appstock/app/day/query?code=sh688000 HTTP/1.1
  Referer: https://gu.qq.com/
  ```
- **脱敏响应样例**（基于代码及 [`intraday_test.go:62-81`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday_test.go#L62-L81) 推断）：
  ```json
  {
    "code": 0,
    "data": {
      "sh688000": {
        "data": [
          {
            "date": "20261228",
            "data": [
              "0930 114.50 100 1000000",
              "0931 114.15 200 2500000"
            ]
          }
        ]
      }
    }
  }
  ```
- **关键字段含义**：空格分隔：`[0]=HHMM(Asia/Shanghai), [1]=价格(元,未复权), [2]=累计成交量, [3]=累计成交额(元)`。代码会忽略 `> 15:00` 盘后定价行（[`intraday.go:254`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L254)）。

---

### 3.7 东方财富 - A 股 1 分钟分时 (`trends2/get`，生产未使用)

- **最小请求示例**（[`src/internal/market/intraday.go:287-294`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L287-L294)）：
  ```http
  GET https://push2his.eastmoney.com/api/qt/stock/trends2/get?secid=0.300000&ndays=5&iscr=0&ut=7eea3edcaed734bea9cbfc24409ed989&fields1=f1,f2,f3,f4,f5,f6,f7,f8,f9,f10,f11,f12,f13&fields2=f51,f52,f53,f54,f55,f56,f57,f58 HTTP/1.1
  Referer: https://quote.eastmoney.com/
  ```
- **脱敏响应样例**（基于代码及 [`intraday_test.go:115-124`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday_test.go#L115-L124) 推断）：
  ```json
  {
    "data": {
      "code": "300000",
      "name": "示例科技",
      "trends": [
        "2026-12-28 09:30,0,200,200,200,10,100000,200"
      ]
    }
  }
  ```
- **关键字段含义**：逗号分隔：`[0]=YYYY-MM-DD HH:MM(Asia/Shanghai), [6]=该分钟成交额(元)`（非累计值，代码自行累加 `running += perSlot[slot]`，[`intraday.go:344-359`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L344-L359)）。

---

### 3.8 腾讯财经 - A 股实时行情 (`qt.gtimg.cn`)

- **最小请求示例**（[`src/internal/market/live.go:208`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L208)、[`utils/liveQuotes.ts:32`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts#L32)）：
  ```http
  GET https://qt.gtimg.cn/q=sh600000,sz000001&_=1767081600000 HTTP/1.1
  Referer: https://gu.qq.com/
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:829-844`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L829-L844) 推断）：
  ```text
  v_sh600000="1~示例银行~600000~10.52~10.40~10.45~123456~...~20261229140000~...~1.15~10.60~10.35~10.52/123456/129800000~...~12980~...";
  ```
- **关键字段含义**：
  - `~` 分隔（GBK 字节流）：`[2]=code, [3]=现价(元,未复权), [4]=昨收, [5]=今开, [6]=成交量, [30]=时间戳(YYYYMMDDHHMMSS, Asia/Shanghai), [32]=涨跌幅(%), [33]=最高价, [34]=最低价, [35]="价/量/精确成交额(元)", [37]=成交额(万元)`。
  - 代码优先取 `[35]` 第 3 段精确元，缺失时退回 `[37] * 10000`（[`live.go:285-297`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L285-L297)）。

---

### 3.9 东方财富 - A 股批量实时行情 (`ulist.np/get`)

- **最小请求示例**（[`src/internal/market/live.go:353-357`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L353-L357)）：
  ```http
  GET https://push2.eastmoney.com/api/qt/ulist.np/get?fltt=2&fields=f12,f2,f3,f6&secids=1.600000,0.000001 HTTP/1.1
  Referer: https://quote.eastmoney.com/
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:873-889`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L873-L889) 推断）：
  ```json
  {
    "data": {
      "diff": [
        { "f12": "000001", "f2": 11.25, "f3": 1.35, "f6": 987654321.0 }
      ]
    }
  }
  ```
- **关键字段含义**：`f12=code, f2=现价(元,未复权), f3=涨跌幅(%), f6=成交额(元), f18=昨收, f15=最高, f16=最低, f17=今开, f5=成交量(手)`。**无时间戳字段**。

---

### 3.10 东方财富 - F10 核心概念 (`CoreConception/PageAjax`)

- **最小请求示例**（[`src/internal/market/f10.go:36`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L36)）：
  ```http
  GET https://emweb.securities.eastmoney.com/PC_HSF10/CoreConception/PageAjax?code=SH600000 HTTP/1.1
  Referer: https://emweb.securities.eastmoney.com/
  ```
- **脱敏响应样例**（基于代码推断）：
  ```json
  {
    "ssbk": [
      { "BOARD_NAME": "银行" },
      { "BOARD_NAME": "高股息精选" }
    ],
    "hxtc": [ { "...": "（代码未解析的冗余核心题材描述数组）" } ]
  }
  ```
- **关键字段含义**：`ssbk[].BOARD_NAME` 为所属板块/概念中文名称，需经 `FilterWednesdayConcepts` 过滤指数/制度噪声词表（[`src/internal/screener/wednesday.go:31-79,137-181`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L31-L79)）。

---

### 3.11 TradingView - America Scanner (`america/scan`)

- **最小请求示例**（[`src/internal/market/us.go:186-197,213-218`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L186-L197)）：
  ```http
  POST https://scanner.tradingview.com/america/scan HTTP/1.1
  Content-Type: application/json

  {
    "filter": [
      {"left": "exchange", "operation": "in_range", "right": ["NYSE", "NASDAQ"]},
      {"left": "close", "operation": "greater", "right": 10},
      {"left": "average_volume_30d_calc", "operation": "greater", "right": 300000}
    ],
    "options": {"lang": "en"},
    "markets": ["america"],
    "symbols": {"query": {"types": []}, "tickers": []},
    "columns": ["name", "description", "exchange", "close", "change", "volume", "...共21列"],
    "sort": {"sortBy": "Perf.6M", "sortOrder": "desc"},
    "range": [0, 300]
  }
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:475-487`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L475-L487) 推断）：
  ```json
  {
    "totalCount": 142,
    "data": [
      {
        "s": "NASDAQ:DEMO",
        "d": ["DEMO", "Demo Holdings Inc.", "NASDAQ", 350.0, 2.5, 4000000, 3000000, 1.8, 85000000000, 340.0, 320.0, 290.0, 270.0, 360.0, 210.0, 10.0, 25.0, 45.0, 60.0, "Technology Services", "Packaged Software"]
      }
    ]
  }
  ```
- **关键字段含义**：
  - `close` / `SMA*` / `price_52_week_*`：美元（拆股复权，基于代码推断）。
  - `market_cap_basic`：美元（代码中 `/ 1e9` 转为十亿美元 `market_cap_b`，[`stage2.go:577`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/stage2.go#L577)）。
  - `volume` / `average_volume_30d_calc`：股；`change` / `Perf.*`：百分比（%）；`sector` / `industry`：英文原始标签，入库前经 [`us_industry_zh.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us_industry_zh.go#L1-L40) 转中文。

---

### 3.12 Yahoo Finance - v8 Chart (`v8/finance/chart`)

- **最小请求示例**（[`src/internal/market/us.go:403-407`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L403-L407)）：
  ```http
  GET https://query1.finance.yahoo.com/v8/finance/chart/DEMO?range=18mo&interval=1d HTTP/1.1
  Accept: application/json
  User-Agent: Mozilla/5.0 ...
  ```
- **脱敏响应样例**（基于代码及 [`market_test.go:498-526`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/market_test.go#L498-L526) 推断）：
  ```json
  {
    "chart": {
      "result": [
        {
          "meta": {
            "symbol": "DEMO",
            "shortName": "Demo Corp.",
            "exchangeTimezoneName": "America/New_York",
            "regularMarketPrice": 120.5
          },
          "timestamp": [1766955600],
          "indicators": {
            "quote": [{ "open": [118.0], "high": [121.0], "low": [117.0], "close": [120.0], "volume": [1000000] }],
            "adjclose": [{ "adjclose": [119.5] }]
          }
        }
      ],
      "error": null
    }
  }
  ```
- **关键字段含义**：
  - `timestamp`：Unix 秒级时间戳，按 `meta.exchangeTimezoneName`（通常 `America/New_York`）转 `YYYY-MM-DD`。
  - **复权**：`O/H/L` 乘以 `adjclose / close`，`Close` 取 `adjclose`（**拆股+股息全复权**，[`us.go:487-493`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L487-L493)）。
  - `volume`：股；价格：美元；**不返回 `Amount`（成交额置 `0`）**。

---

### 3.13 长桥证券 - OpenAPI (`openapi-go v0.34.0`)

- **最小调用示例**（SDK 封装，具体底层 REST/Protobuf 路径未展开 SDK 源码验证，[`src/internal/longbridge/client.go:250-338`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/client.go#L250-L338)）：
  - 日线兜底：`qctx.HistoryCandlesticksByDate(ctx, "BRK.B.US", quote.PeriodDay, quote.AdjustTypeForward, &start, &end)`
  - 自选读写：`qctx.WatchedGroups(ctx)` / `CreateWatchlistGroup(ctx, name, symbols)` / `UpdateWatchlistGroup(ctx, id, name, symbols, quote.ReplaceWatchlist)`
- **脱敏数据样例**（基于 SDK 结构与代码映射推断）：
  ```json
  {
    "watchlist_groups": [{ "id": 10001, "name": "【动态复盘】", "securities": ["DEMO.US"] }],
    "candlesticks": [
      { "timestamp": 1766955600, "open": "118.0", "high": "121.0", "low": "117.0", "close": "120.0", "volume": 1000000, "turnover": "119500000" }
    ]
  }
  ```
- **关键字段含义**：
  - 标的代码格式：`{TICKER}.US`（点分如 `BRK.B.US`，[`sync.go:49-55`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/sync.go#L49-L55)）。
  - **复权**：`quote.AdjustTypeForward`（前复权）；时区：`America/New_York`；`volume` 为股、`turnover` 为美元。

---

## 4. 专项分析一：字段瘦身建议

| 接口 | 现状请求/使用字段 | 建议最小字段集 / 范围 | 预估收益 | 代码位置 |
| :--- | :--- | :--- | :--- | :--- |
| **东财 `clist/get`（全市场选股）** | `f2,f3,f5,f6,f7,f8,f10,f12,f13,f14,f15,f16,f17,f18,f20,f21,f24,f25,f26,f100`（20 字段） | `f2,f3,f5,f6,f7,f8,f10,f12,f13,f14,f20,f24,f26,f100`（14 字段；删 `f17,f18,f25` 及未用的 `f21`，`f15,f16` 由 `f7` 替代一字板判断） | 单页 JSON 体积减少 **~25%–30%**（~60 页累计省数百 KB） | [`ashare.go:20,623-645`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L20) |
| **东财 `clist/get`（周二见 TopTurnover）** | `f2,f3,f6,f12,f13,f14,f20,f100`（8 字段） | `f12,f13,f14,f100`（4 字段；`fid=f6` 排序无需回传 `f6` 及 `f2,f3,f20`） | 响应体积减少 **~40%**，反序列化更快 | [`ashare.go:21,526-528`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L21) |
| **东财 `kline/get`（日线 / Lookup / 5m）** | `fields1=f1,f2,f3,f4,f5,f6`；日线 `fields2=f51..f57`；Lookup `lmt=5`；5m `fields2=f51..f57, lmt=2500` | 日线 `fields1=f1`（不用元数据）；Lookup `fields2=f51, lmt=1`；5m `fields2=f51,f57` 且 `lmt` 按需（如 `days*48`） | 5m 分时体积减少 **~80%**（字段减半+行数按需）；Lookup 减少 **~80%** | [`ashare.go:1101-1106`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L1101-L1106)、[`lookup.go:169-174`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/lookup.go#L169-L174)、[`intraday.go:367-372`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L367-L372) |
| **东财 `trends2/get`（分时）** | `fields1=f1..f13`（13 个）、`fields2=f51..f58`（8 个）、`ndays=5` | `fields1=f1`、`fields2=f51,f57`；查询当日时 `ndays=1` | 单次分时体积减少 **~65%–90%**（若保留该模块） | [`intraday.go:289-293`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L289-L293) |
| **TradingView `america/scan`** | 固定 `tvColumns` 21 列（含全策略未用的 `volume`） | 至少移除 `volume`；可选按策略（如图表策略 vs Stage2）动态传入精简 `columns` | 每行省 5%–30%（总量仅 ~20–75 KB，属低优先优化） | [`us.go:42-64`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L42-L64) |
| **Yahoo v8（Lookup 场景）** | `lookupUSYahoo` 请求 `range=5d` | 改为 `range=1d`（或 `2d` 防节假日） | 减少传输行数，并缩短 JSON 解析耗时 | [`lookup.go:244`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/lookup.go#L244) |
| **腾讯 `qt.gtimg.cn`（`Lite=true` 实时）** | 上游不支持裁剪，后端 `Lite=true` 仍拉 50+ 字段，仅出参精简 | 上游不可裁剪；若极度在意带宽，对纯展示 `Lite` 轮询可切东财 `ulist.np/get?fields=f12,f2,f3,f6`（见「待作者决策」） | 东财精简响应比腾讯全量省 **~83%** 流量 | [`live.go:200-313,343-345`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L200-L313) |

---

## 5. 专项分析二：替代方案对比

| 痛点场景 | 现行做法 | 候选替代方案 | 稳定性 | 延迟 | 字段完整度 | 合规/ToS | 是否需 Key/配置 | 综合建议 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **1. 非周一/历史周「周二见 & 周三见」全市场回溯** | 拉全市场快照后，并发 24~48 线程逐只请求 ~5000 次日线接口（[`tuesday.go:702-747`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L702-L747)、[`wednesday.go:976-1003`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L976-L1003)） | **方案 A：本地 SQLite 增量收盘日线缓存**（每日收盘/运行后落库近 30 日全市场 OHLCV） | 极高（本地查询） | **极低**（<50ms vs 20~60s） | 100% 自控 | 完全合规 | 无需 Key | **强烈推荐**（消灭 ~5000 次外网请求） |
| 同上 | 同上 | **方案 B：Tushare Pro / 交易所公开日行情按日期批量拉取** | 高（官方/准官方） | 中（1 次/交易日） | 高（含停牌/换手） | 合规 | Tushare 需 Token 及积分 | 备选（适合补齐历史未开机日期） |
| **2. A 股 F10 核心概念频繁逐只拉取** | 选股/周二/周三见与题材区各自逐只请求东财 `PageAjax`（最高上千次/轮） | **本地 SQLite 持久化概念表（TTL 7~30 天）** + 统一收口 `market.Client` 缓存 | 高（大幅降低东财频次） | 命中 <1ms | 100% 一致 | 降低反爬风险 | 无需 Key | **强烈推荐**（概念变化极慢，性价比最高） |
| 同上 | 同上 | 东财概念板块成分股接口（~250 板块拉全市场映射） | 中（非官方，需维护板块列表） | 中 | 中（口径与 F10 `ssbk` 略有差异） | 中 | 无需 Key | 不推荐（投入产出比不如本地缓存） |
| **3. 美股批量策略扫描 TradingView 8 次 POST** | `RunUSBatch` 7 策略并发发 8 次 `POST /america/scan`（[`batch.go:556-610`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L556-L610)） | **1 次宽基础过滤扫描 + Go 内存按 7 策略分发过滤** | 高（大幅降 429 概率） | **更低**（8 次并发变 1 次） | 100% 一致 | 降低封禁风险 | 无需 Key | **推荐**（无新依赖，纯重构即可落地） |
| **4. 美股日线主源 Yahoo v8** | Yahoo v8（免费无 Key 主源）+ 长桥 SDK（兜底） | Alpaca / Polygon / Finnhub / Tiingo 免费官方 API | 高（官方） | 中~高（限流严：Polygon 5次/分） | 缺完整量（IEX）或深度不足 | 完全合规 | 均需注册 Key | **维持现状**（Yahoo 主 + 长桥兜底已是个体最优解，只需加并发限速） |
| **5. 股票代码校验 `LookupStock`** | A 股用 5 日 K 线接口、美股用 5 日 Yahoo 图表（[`lookup.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/lookup.go#L120-L258)） | **优先查本地 DB `stocks` 字典表** → 未命中再走轻量接口（A 股 `qt.gtimg.cn` 需 GBK 转码；美股 Yahoo `1d`） | 高 | 极低（本地 <1ms） | 满足校验所需 | 更低请求量 | 无需 Key | **推荐**（DB 已有 `stocks` 表可直接复用） |

---

## 6. 专项分析三：请求浪费清单（按收益排序）

| 优先级 | 浪费点描述 | 影响量级/浪费表现 | 证据位置 |
| :---: | :--- | :--- | :--- |
| **1 (极高)** | **「周二见 / 周三见」非周一当日历史回溯全量 N+1 拉日线，且交易时段 `ashareDailyCache` 完全失效** | 若不在周一收盘后运行，周二见并发 32~48 拉 ~5000 只日线，且 09:15~15:05 之间每次运行/补结算都不走缓存，重复打数千次腾讯/东财 K 线接口 | [`tuesday.go:702-747`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L702-L747)、[`tuesday_handlers.go:442,515,576`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L442)、[`cache.go:122-126`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/cache.go#L122-L126) |
| **2 (极高)** | **F10 核心概念两套缓存割裂，且空结果不缓存、批跑/周二见/周三见零缓存** | ① `Server.conceptsCache` 仅用于 `/api/quotes/concepts` 且不缓存 `[]`；② `EnrichAShareRowThemes` / `RunTuesdayFreeze` / `RunWednesdayScreening` 完全绕过缓存，每次选股或周二见重复打东财 F10 数百至上千次；③ 切回题材 Tab 卸载重挂会重新对空概念股发起查询 | [`wednesday_refresh.go:509-565`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/wednesday_refresh.go#L509-L565)、[`f10.go:23-73`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L23-L73)、[`themes_enrich.go:47`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/themes_enrich.go#L47)、[`ThemeReviewWorkspace.tsx:313-349`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L313-L349) |
| **3 (高)** | **「周二见 / 周三见」前端双重刷新与重复拉取实时行情** | ① 挂载或刷新先调 `POST /refresh`（后端已拉 `FetchLiveQuotesWithOptions`），只要结果中有停牌/缺失股（`hasMissingLiveQuote`），前端立即**再发一次** `fetchLiveQuotes` 全池重拉；② 界面存在两套独立定时器（`refreshIntervalSec` + `liveRefreshIntervalSec`/`w2RefreshIntervalSec`），同时开启会在同一周期对同一批股票请求两遍 | [`WednesdayWorkspace.tsx:968,1038-1045,1182-1196`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L968)、[`TuesdayWorkspace.tsx:428,493-499,620-633`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L428) |
| **4 (高)** | **所有定时轮询均未检测页面/窗口可见性（`document.hidden`）** | 用户在题材工作区、周二见、周三见开启 10s/30s/60s 自动刷新后，切到其他浏览器标签页或最小化桌面客户端，后台仍持续高频请求行情 | [`ThemeReviewWorkspace.tsx:414-417`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L414-L417)、[`WednesdayWorkspace.tsx:1182-1196`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/WednesdayWorkspace.tsx#L1182-L1196)、[`TuesdayWorkspace.tsx:620-633`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L620-L633) |
| **5 (中高)** | **切换工作区 Tab 组件卸载重挂载，引发自动重拉实时行情与 `/refresh`** | `App.tsx` 用条件分支卸载非激活 Tab；每次切回题材 Tab 自动重拉全部标的实时行情（且改筛选条件致 `stocks` 引用变化也会重拉）；每次切回周二/三见自动触发 `POST /refresh` | [`App.tsx:673-816`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L673-L816)、[`ThemeReviewWorkspace.tsx:401-408`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L401-L408)、[`TuesdayWorkspace.tsx:593`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/TuesdayWorkspace.tsx#L593) |
| **6 (中)** | **`RunUSBatch` 7 策略向 TradingView 发出 8 次独立扫描请求** | 多策略批跑时，除 `ep_htf` 发 2 次外其余策略各发 1 次，大量基础过滤与返回股票高度重叠，增加 429 风险 | [`batch.go:556-610`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L556-L610)、[`us.go:298-361`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L298-L361) |
| **7 (中)** | **`PushThemeToDynamicReview` 非致命失败回退 O(N) 串行全量替换** | 批量写自选若因单股无效报错，回退循环逐股调用 `UpdateWatchlistGroup` 并传递增前缀全量切片，100 只股触发 100 次写接口且无节流 | [`sync.go:303-354`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/sync.go#L303-L354) |
| **8 (低~中)** | **`calendarCache` 按 `windowDays` 分键 + `LookupStock` 输入框 `onBlur` 与按钮 `onClick` 竞态双发** | ① 不同 `days` 传参（如 30 vs 60）在 A 股交易时段无法复用已拉取的基准日线；② 用户输入代码后直接点击「校验」按钮会依次触发 `onBlur` 和 `onClick` 并发两笔相同 `lookup` 请求；③ `lookupUSYahoo` 拉到的 `5d` 数据未共享进 `usDailyCache` | [`calendar.go:38`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/calendar.go#L38)、[`ThemeReviewWorkspace.tsx:1085,1096`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/components/ThemeReviewWorkspace.tsx#L1085)、[`lookup.go:244`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/lookup.go#L244) |
| **9 (低)** | **实时行情前后端嵌套并发 + `fetchLiveQuotesProxy` 缺 1~2s 并发合并** | 前端 `240`/批 × 3 并发 + 后端 `60`/批 × 3 并发，大池可瞬间打 9 路腾讯；多处同时刷新无请求合并 | [`client.ts:234-280`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/api/client.ts#L234-L280)、[`live.go:18-19,133-198`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L18-L19) |

---

## 7. 专项分析四：数据一致性与边界核查

### 7.1 单位一致性（存在跨源不统一隐患）

1. **A 股日线 `Bar.Volume`（真问题，代码已有注释妥协）**：
   - 腾讯日线 `qfqday` `row[5]`：主板/创业板为 **手**，**科创板（`688`/`689`）为股**；
   - 东财日线 `kline/get` `parts[5]`：全市场（含科创板）统一为 **手**（[`types.go:63-65`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L63-L65)、[`ashare.go:1036-1086,1142-1154`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L1036-L1086)）。
   - **影响**：虽然策略内 `RelativeVolume10D` / `Vol5To30` 为同源比值不受影响，但 **K 线弹窗展示科创板成交量柱图时，腾讯主源与东财备用源相差 100 倍**。
2. **A 股快照 `AShareSnapshot.Volume`（真问题）**：
   - 东财 `f5` 为手（[`ashare.go:638`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L638)）、新浪 `volume` 显式 `/ 100` 转手（[`ashare.go:817`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L817)）、腾讯排行 `volume` 直接透传（未做科创板手/股区分，[`ashare.go:356`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L356)）；目前仅判 `volF <= 0` 淘汰停牌，暂未引发错误，但字段名 `VolumeHand` 语义并不严格一致。
3. **A 股成交额 `Amount`**：
   - 各源最终均统一折算为 **元**（腾讯排行 `万元*1e4`、腾讯日线 `row[8] 万元*1e4`、东财 `元`、腾讯实时 `[35] 元` 或 `[37]*1e4`）。**细微精度差**：腾讯日线 `row[8]` 仅保留到万元，在周二见/周三见将周二实时精确元对比周一万元精度时，极窄边界有 ±5,000 元级误差（个人项目可接受）。

### 7.2 复权方式一致性

1. **A 股日线前复权 vs 盘中实时未复权（已做对齐，但存在盘前竞价前时机漏洞）**：
   - 周二见窗口三比较 `wed_high > tue_high`（[`tuesday.go:1312`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L1312)）。为防止周三除权除息导致基准不一致，[`tuesday_handlers.go:495-529`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L495-L529) 在周三刷新时重拉前复权日线同步 `tue_high` 并记录 `tue_high_qfq_date = todayStr`。
   - **时序漏洞**：该同步逻辑位于 `if hm < 9*60+25` 拦截（`L620`）**之前**。若用户在周三开盘前（如 08:30 上游尚未完成除权因子刷新，基于代码推断）点过刷新，就会写入 `tue_high_qfq_date = todayStr`，导致 09:25 以后不再更新除权后 `tue_high`。
2. **美股三源复权口径差异**：
   - **Yahoo v8**：`adjclose / close`（**拆股 + 现金股息全复权**，[`us.go:487-493`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L487-L493)）；
   - **TradingView**：按**拆股复权**计算 `SMA*` 与 `Perf.*`（基于常见行情口径推断）；
   - **长桥兜底**：`quote.AdjustTypeForward`（前复权，[`longbridge/client.go:307`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/client.go#L307)）。在分红较高标的或触发长桥兜底时，两阶段均线与斜率可能出现轻微偏差。

### 7.3 交易日历、时区与涨跌幅口径

1. **交易日历含未收盘当日（轻微边界问题）**：
   - [`calendar.go:49-89`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/calendar.go#L49-L89) 用 `sh000001` / `SPY` 日线生成近 N 个交易日。若在盘中调用，数据源已返回当日未收盘 Bar，日历窗口会提前纳入当日，导致历史结果 30 日上榜窗口在盘中向右偏移 1 天。
2. **涨跌幅计算 vs 展示两套口径（轻微不一致）**：
   - A 股图表策略内部使用日线计算的 `metrics.ChangePct`（`Close/PrevClose - 1`）做形态判断（[`patterns.go:246,359,514,716`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L246)），但返回给前端的结果行却用快照里的 `item.ChangePct` 覆盖（[`patterns.go:1076`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L1076)、[`stage2.go:406`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/stage2.go#L406)）。当除权日或盘中快照/日线微差时，可能出现展示涨幅与内部触发条件不完全对应的情况。
3. **周三见历史剪枝偏差（真问题）**：
   - [`wednesday.go:976-995`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L976-L995) 在非周一或回溯历史周时，用**运行当天的快照成交额**排序剪枝取前 `TopN`（默认 1500），再从这 1500 只中拉日线排周一成交额。若标的在周一放量排前 1500 而运行当日缩量，会被错误剪枝淘汰（[`tuesday.go:706-747`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L706-L747) 已修复此问题，先全市场拉 10 日线再按周一真实成交额截取）。
4. **新浪兜底缺失北交所**：
   - `FetchAShareTopTurnover`（周二见）要求包含 `bj` 北交所以忠实保留前 2500 占坑位置（[`ashare.go:185-186`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L185-L186)），但三级兜底 `fetchSinaSnapshotsWithOpts` 硬编码 `node=hs_a`（[`ashare.go:766`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L766)），不包含北交所，降级时占坑排序会偏移。

### 7.4 `W-FRI` 周线聚合、分时与盘中折算边界

1. **`W-FRI` 周线重复实现 + `CleanBars` 语义微差**：
   - [`market/kline.go:111-202`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/kline.go#L111-L202) 与 [`screener/weekly.go:12-129`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/weekly.go#L12-L129) 存在两套几乎相同的 `ResampleToWeekly` / `ResampleWeeklyFRI` 实现，且 `CleanBars` 对空 `Date` 行处理不一致（`kline.go` 丢弃、`weekly.go` 保留）。
2. **`weekly_breakout` 周中折算对假期周/停牌周的误放大**：
   - [`patterns.go:956-962`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/patterns.go#L956-L962)：`estCurWVol := wVols[wn-1] * (5.0 / float64(curDays))` 仅根据末周 K 线天数 `BarDays < 5` 就按 `5/BarDays` 放大成交量。**边界缺陷**：无法区分「当前周尚未走完（周中）」与「某周因清明/国庆休市或个股停牌导致全周实际只有 1~4 个交易日」；且周一刚开盘不久执行选股时，当日极少分钟的量会被直接 `×5`。
3. **分时槽位重复实现**：
   - `MinuteSlotFromHHMM`（[`intraday.go:26-47`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L26-L47)）与 `TuesdayMinuteSlot`（[`tuesday.go:146-167`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/tuesday.go#L146-L167)）两处重复实现（逻辑一致，09:25~09:30→0，午休→120，15:00→240）。`intraday.go` 中的 5 分钟线性插值逻辑虽已覆盖测试，但生产并未使用。

---

## 8. 专项分析五：健壮性评估与取舍区分

### 8.1 字段解析与防御性

- **表现优秀（无需大改）**：
  - [`src/internal/market/flex.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/flex.go#L13-L277) 的 `FlexFloat` / `FlexInt` 对 `"-"`、`"--"`、`""`、`null`、`"N/A"`、`"NaN"`、`"Inf"`、千分位逗号、数字与字符串混杂做了全面防御，且 `CleanMap` / `CleanJSONValue` 保证不输出非法 JSON `NaN`/`Inf`。
  - [`live.go:315-332`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L315-L332) 的 `splitTencentGBKFields` 显式跳过 GBK 双字节尾字节 `0x7E`（`~`），避免股票名称内含特殊字节造成列错位。
- **需要关注的真问题（Real Issues）**：
  1. **长桥区域环境变量名与文档/模板不一致（真 Bug）**：
     - `.env.example:13` 与 [`doc/architecture.md:100`](file:///home/antigravity/RobertCXC/FaCai/doc/architecture.md#L100) 明确写着配置 `LONGPORT_REGION=cn`，但 [`src/internal/longbridge/credentials.go:97`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L97) 仅查找 `LONGBRIDGE_REGION`！按模板配置时大陆直连 `tcp4` 不会生效。
  2. **高并发无全局限流/退避易引发雪崩回退**：
     - 美股 `FetchUSDailyBatch` 默认 `workers=12`（[`batch.go:693`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/batch.go#L693)）打 Yahoo v8，12 路同时撞 429 并各自重试 3 次，随后瞬间全量回退至长桥 `HistoryCandlesticksByDate`，极易连带触发长桥限流 `459101`。
     - A 股周二见/周三见非周一补跑时并发 24~48 线程打 ~5000 次腾讯日线，且东财日线兜底、东财实时、腾讯实时、东财 F10、TradingView、长桥写操作均**无重试与并发节流保护**。
  3. **`tuesday_handlers.go` 历史日线 2s 超时过短**：
     - [`tuesday_handlers.go:211`](file:///home/antigravity/RobertCXC/FaCai/src/internal/api/tuesday_handlers.go#L211) 外层 `2s` 超时包裹了内部「腾讯 5s × 2 次重试 + 东财 10s」，稍有网络延迟即强制取消导致标的历史数据丢失。
  4. **部分 JSON 解码缺 `io.LimitReader` 保护**：
     - 除 [`live.go:220`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L220)（限制 `4<<20`）和 `us.go:230` 错误片段限制外，[`ashare.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L280) / [`f10.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/f10.go#L62) / [`us.go:446`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L446) 直接对 `resp.Body` 做 `json.NewDecoder`（若遭遇劫持返回超大 HTML/文本有一定内存隐患，个人环境风险可控但补上成本极低）。
  5. **全停牌批次报错误导**：
     - [`live.go:72,101,105`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/live.go#L72-L105)：若所有传入股票均因停牌 `price <= 0` 被过滤，腾讯返回 `len(quotes)==0` 后会误判失败继续打东财，最终抛出 `502` 错误而非正常返回空行情集合。

### 8.2 个人项目可接受的取舍（Acceptable Trade-offs，无需过度工程化）

- **使用非官方免费行情接口（腾讯/东财/新浪/TradingView/Yahoo v8）**：个人看板零成本免 Key、主备多源冗余，通过 `Endpoints` 注入即可做完整离线单测，性价比极高；依赖固定数组下标（如 `qfqday` / `qt.gtimg.cn`）属于此类接口的固有属性。
- **`LiveQuote` `Lite` 模式下后端仍走腾讯 `qt.gtimg.cn` 全量解析**：相比东财 `ulist.np/get`，腾讯实时通常更稳、延迟更低且带时间戳 `Time`；后端对前端返回的 DTO 已精简为 3 字段，节省了回环/网页传输。
- **`Bar.Volume` 为对齐 Python Golden 保留腾讯科创板股/主板手差异**：为保持与旧版 `test/golden/` 对拍 100% 数值一致而刻意保留（[`types.go:63-65`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L63-L65)），策略指标为比值不受影响（仅 K 线图展示量柱时需知晓该语义）。
- **东财 F10 仅取 `ssbk[].BOARD_NAME`**：虽然响应附带冗余 `hxtc` 长文，但接口本身不支持 `fields=` 裁剪，靠加缓存即可化解，无需更换数据源。

---

## 9. 杂项（低优先级/微瑕疵汇总）

1. **前端 JSONP 回调超时后残留调用警告**：[`src/frontend/src/utils/liveQuotes.ts:124-141`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/utils/liveQuotes.ts#L124-L141) 在 8s 超时 `cleanup` 删除 `window[cbName]` 后，若延迟响应最终抵达浏览器，会触发全局 `ReferenceError`（可改为置空函数再延迟清理）。
2. **`USSnapshot` 结构体存在永空占位字段**：[`src/internal/market/types.go:132,134,140-141`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L132) 定义了 `PerfYTD`、`SMA20`、`VolatilityM`、`VolatilityW`，但 `tvColumns`（[`us.go:42-64`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/us.go#L42-L64)）并未请求这 4 列，永远为 `nil`。
3. **`newYorkLoc` 极端兜底偏移量不一致**：[`src/internal/market/types.go:51`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L51) `mustLoadLocation("America/New_York", 0)` 兜底为 UTC (`0`)，而 [`src/internal/longbridge/client.go:29`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/client.go#L29) 兜底为 `-5*3600`；因两处均 `import _ "time/tzdata"`，正常不会触发兜底。
4. **`roundToEven` 内部重复实现**：[`src/internal/market/types.go:428-438`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/types.go#L428-L438) 与 [`src/internal/screener/math.go:12-24`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/math.go#L12-L24) 各自实现银行家舍入（且 `market` 版直接用 `math.RoundToEven(val*pow)/pow`，未像 `screener` 版那样通过 `strconv.FormatFloat` 规避二进制浮点尾数差异）。
5. **部分函数无生产引用**：[`src/internal/market/intraday.go`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/intraday.go#L112) 的 `FetchAShareIntradayCumAmounts` 整套分时 3 级链路（含 `day/query`、`trends2/get`、`kline?klt=5`）以及 [`src/internal/market/ashare.go:304`](file:///home/antigravity/RobertCXC/FaCai/src/internal/market/ashare.go#L304) 的 `fetchTencentSnapshots` 目前仅在 `*_test.go` 中被测试。

---

## 10. 待作者决策事项

1. **是否下线或冻结 `internal/market/intraday.go`（`day/query` + `trends2` + `k5`）？**
   - 现状：周二见/周三见已全面改为「日内实时累计成交额 vs 前日全天总成交额」，不再做同分钟分时曲线折算，`FetchAShareIntradayCumAmounts` 在生产已零调用。是否删除以减负，还是未来有新分时策略计划保留？
2. **是否引入本地 SQLite「A 股最近 30~60 日历史日线增量缓存」+「F10 核心概念 7 天持久化缓存」？**
   - 收益：可一举解决排名前 2 的高收益浪费——把非周一补跑「周二见/周三见」的 ~5000 次外网日线请求降至接近 0 次，并消除选股/周二见/周三见与题材工作区的重复 F10 请求。代价：需新增 1~2 张 SQLite 缓存表与收盘同步逻辑。
3. **`LONGPORT_REGION` 环境变量兼容与历史周剪枝口径修正**：
   - 确认是否将 [`credentials.go:97`](file:///home/antigravity/RobertCXC/FaCai/src/internal/longbridge/credentials.go#L97) 补齐 `LONGPORT_REGION` 回退（对齐 `.env.example`），以及是否将「周三见」非周一运行时的 [`wednesday.go:976`](file:///home/antigravity/RobertCXC/FaCai/src/internal/screener/wednesday.go#L976) 当日成交额剪枝改为像「周二见」一样全市场拉 20 日线后按真实周一成交额排序（权衡：准确率提升 vs 非周一跑批耗时增加）。
4. **前端 Tab 切换保活（`display: none` vs 条件卸载）与后台降频策略**：
   - 是否将 [`App.tsx:673-816`](file:///home/antigravity/RobertCXC/FaCai/src/frontend/src/App.tsx#L673-L816) 改为保留组件实例，并为所有 `setInterval` 加上 `document.hidden` 暂停检查，同时清理周二/周三见两套定时器重叠刷新的逻辑？
5. **新浪财经二级快照兜底（`getHQNodeData`）去留**：
   - 现状：腾讯排行 + 东财 `clist` 已双主备覆盖；新浪入口串行 49 页慢、缺核心字段且**不含北交所**（导致周二见占坑逻辑失真）。是否保留作极端兜底，还是直接精简移除？
6. **TradingView 美股批跑合并（8 次 POST → 1 次宽扫描）**：
   - 是否愿意将 `RunUSBatch` 改为单次宽扫描 + 内存策略筛选以彻底规避 TradingView 429？
