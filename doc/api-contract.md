# HTTP API 与数据契约

> 本文档整理当前后端（`src/internal/api`、`src/internal/db`、`src/internal/theme`、`src/cmd/server`）全部已实现的接口路由、鉴权规则与数据语义。

---

## 1. 通信安全与通用约定

1. **回环鉴权（桌面端启用）**：
   - 普通 JSON / 文件下载接口通过请求头 `X-App-Token: <token>` 鉴权。
   - SSE 流式接口（`/api/tasks/{task_id}/events`、`/api/events/ping`）同时支持 `?token=<token>` 查询参数。
   - Token 校验失败返回 `401 Unauthorized`。
2. **CORS 中间件**：
   - 统一包裹在 `chi` 路由外层，禁用 `*`，仅放行配置允许的 Wails Origin（`http://wails.localhost`、`wails://wails`）及开发模式显式开启的本地端口（`http://localhost:5173`、`http://127.0.0.1:5173`、`http://wails.localhost:<port>`）。
   - 非法 Origin 访问 `/api/*` 返回 `403 Forbidden`。
3. **统一响应与数值清洗**：
   - 错误响应统一返回 `{"detail": "<错误信息>"}`。
   - JSON 序列化前自动将 `NaN` / `Inf` 清洗为 `null`，空集合输出 `[]` 而非 `null`。
   - 请求体单次读取上限为 `4 MiB`；长任务全局采用**单活任务槽位**（单策略 / 批量 / 周二见 / 周三见互斥），冲突时返回 `409 Conflict`。

---

## 2. HTTP & SSE 接口清单

所有接口均挂载在 `/api` 前缀下。

### 2.1 系统与策略

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/health` | 健康检查：返回运行模式、`sqlite_version`、`schema_version`、长桥配置状态与上海/纽约当前时间 |
| `GET` | `/api/strategies` | 列出已注册选股策略；支持 `?market=ashare\|us` 过滤 |

### 2.2 异步任务与 SSE 事件流

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/tasks/active` | 获取当前运行中的任务状态（无运行任务时返回 `null`） |
| `GET` | `/api/tasks/{task_id}` | 查询指定任务快照（进度、阶段、日志、关联 `run_id` / `batch_id`） |
| `POST` | `/api/tasks/{task_id}/cancel` | 取消指定任务（触发对应 `context.CancelFunc`） |
| `GET` | `/api/tasks/{task_id}/events` | SSE 订阅任务实时进度与日志流（每 15s 发送 `: keep-alive` 心跳，终态自动关闭） |
| `GET` | `/api/events/ping` | SSE 连通性自检端点（发送 3 条测试事件后结束） |

### 2.3 单策略与批量选股

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `POST` | `/api/runs` | 创建单策略选股异步任务（`202 Accepted`），传 `market` 及 `ashare_params` / `us_params` |
| `GET` | `/api/runs` | 列出历史单策略运行记录（`?limit=50` 范围 `[1,200]`，`?market=ashare\|us`） |
| `GET` | `/api/runs/{run_id}` | 获取单策略详情（自动富化 `appearance_30d`、`appearance_meta` 及行业/自建题材） |
| `DELETE` | `/api/runs/{run_id}` | 删除单策略记录 |
| `GET` | `/api/runs/{run_id}/export` | 导出运行结果：`?format=csv`（UTF-8 BOM CSV）或 `?format=codes`（纯文本代码清单） |
| `POST` | `/api/batches` | 创建多策略批量选股异步任务（`202 Accepted`），`strategies` 长度 `[1, 50]` |
| `GET` | `/api/batches` | 列出历史批量运行记录（`?limit=50` 范围 `[1,200]`，`?market=ashare\|us`） |
| `GET` | `/api/batches/{batch_id}` | 获取批量详情与多策略共振汇总（含 `appearance_30d` 与题材富化） |
| `DELETE` | `/api/batches/{batch_id}` | 删除批量运行记录（级联删除下属 `runs`） |
| `GET` | `/api/batches/{batch_id}/export` | 导出批量共振汇总：`?format=csv\|codes`，支持 `?min_hits=1..50` |

### 2.4 行情、K 线与上榜统计

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/kline/{market}/{symbol}` | 获取日 K 或周 K 数据与均线、7% 止损参考价（`?interval=daily\|weekly`；A 股额外返回当日成交额 `latest_amount`（元），日/周 K 均取最新日线一根） |
| `GET` | `/api/stocks/lookup` | 校验并查询股票基础信息（`?market=ashare\|us&symbol=...`，优先查本地 `stocks` 字典表，未命中再走外部接口） |
| `GET` | `/api/stocks/appearances` | 查询标的近 N 个交易日上榜历史（`?market=ashare\|us&symbol=...&as_of=...&days=30`，`days` 范围 `[1,365]`） |
| `GET` | `/api/quotes/live` | A 股实时行情代理（`?codes=600519,000001` 上限 300 只；`?lite=1\|true\|yes` 返回仅含 `price` / `change_pct` / `amount` 的精简载荷） |
| `GET` | `/api/quotes/concepts` | 批量查询 A 股核心概念/主题（`?codes=600519.SH,000001.SZ` 上限 100 只，过滤噪声概念并返回每只最多 3 个标签，带进程内有界 TTL + SQLite 14 天持久化缓存） |

### 2.5 「周二见」接口

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `POST` | `/api/tuesday/run` | 启动「周二见」候选池冻结任务（`202 Accepted`，可选 `use_proxy`、`workers`、`top_n` `[1,10000]`、`week_monday`） |
| `GET` | `/api/tuesday/latest` | 获取最新一次「周二见」记录（自动富化自建题材；无记录返回 `null`） |
| `GET` | `/api/tuesday/runs` | 列出历史「周二见」记录（`?limit=50`） |
| `GET` | `/api/tuesday/{run_id}` | 获取指定「周二见」记录详情（自动富化自建题材） |
| `DELETE` | `/api/tuesday/{run_id}` | 删除指定「周二见」记录 |
| `POST` | `/api/tuesday/{run_id}/refresh` | 周二盘中对比 `tue_amount > mon_amount` 更新窗口二并在收盘冻结；周三盘中遍历窗口二剩余标的按「周三日内最高价 > 周二全天最高价（前复权、不看成交额）」原子移入独立窗口三并移出窗口二，周三收盘后锁定停止转移（剩余标的保留至新周记录覆盖） |
| `GET` | `/api/tuesday/{run_id}/export` | 导出「周二见」池：`?pool=window3\|matched\|candidate`、`?format=csv\|codes` |

### 2.6 「周三见」接口

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `POST` | `/api/wednesday/run` | 启动「周三见」筛选/冻结任务（`202 Accepted`，可选 `use_proxy`、`workers`、`top_n` `[1,10000]`、`week_monday`；进行中周先冻结窗口一候选池，已收盘历史周直接产出全量三窗口与并集） |
| `GET` | `/api/wednesday/latest` | 获取最新一次「周三见」记录（自动富化自建题材；无记录返回 `null`） |
| `GET` | `/api/wednesday/runs` | 列出历史「周三见」记录（`?limit=50`） |
| `GET` | `/api/wednesday/{run_id}` | 获取指定「周三见」详情（自动富化自建题材） |
| `POST` | `/api/wednesday/{run_id}/refresh` | 分阶段刷新三窗口：周二盘中实时更新窗口二（`tue_amount > mon_amount`）并于收盘冻结；周三盘中实时更新窗口三（`wed_amount > tue_amount`），周三收盘后冻结并对窗口二 ∪ 窗口三去重合并写入 `overlap_pool` |
| `DELETE` | `/api/wednesday/{run_id}` | 删除指定「周三见」记录 |
| `GET` | `/api/wednesday/{run_id}/export` | 导出「周三见」结果：`?pool=overlap\|tuesday\|wednesday\|candidate`、`?format=csv\|codes` |

### 2.7 题材复盘与导入

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/themes` | 列出题材（`?market=ashare\|us`、`?include_archived=true\|1`） |
| `POST` | `/api/themes` | 新建题材（`name`、`market`、`description`） |
| `POST` | `/api/themes/import` | 解析并导入 AI 题材内容（`content` 上限 200,000 字符、`market`、`format=auto\|json\|text`、`on_duplicate=skip\|overwrite\|merge`、`dry_run` 默认 `true`） |
| `PATCH` | `/api/themes/{theme_id}` | 局部更新题材（`Optional[T]` 支持仅更新传入字段） |
| `DELETE` | `/api/themes/{theme_id}` | 删除题材（级联清理关联记录） |
| `GET` | `/api/themes/{theme_id}/stocks` | 列出题材下标的（支持 `search`、`relevance`、`character`、`recognition` 过滤，并附带 `other_themes` 与 `appearance_30d`） |
| `POST` | `/api/themes/{theme_id}/stocks` | 单条添加标的到题材（自动经 `/lookup` 校验与补全名称） |
| `POST` | `/api/themes/{theme_id}/stocks/batch` | 批量添加标的到题材（`items` 数量 `[1, 500]`） |
| `PATCH` | `/api/themes/{theme_id}/stocks/{link_id}` | 局部更新标的分层与三态标签（`Optional[T]` 严格区分未传 / `null` / 新值） |
| `DELETE` | `/api/themes/{theme_id}/stocks/{link_id}` | 从题材中移除关联标的 |

### 2.8 长桥自选同步

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/longbridge/status` | 查询长桥 SDK 与凭证就绪状态（`auth_mode`: `api_key \| oauth \| none`，不返回任何密钥） |
| `POST` | `/api/longbridge/sync` | 同步单次或批量美股命中结果至长桥自选分组（支持 `run_id` / `batch_id`、`min_hits`、`group_name`、`top_n`、`dry_run`） |
| `POST` | `/api/themes/{theme_id}/push-longbridge` | 将美股题材标的一键推送至长桥 `【动态复盘】` 分组 |

---

## 3. 核心业务与数据契约

### 3.1 统一枚举与 PATCH 三态语义

- **`market` 统一枚举**：全库、API、CLI 与前端统一使用 `ashare` | `us`，不接受 `CN` / `US`。
- **题材标的三态标签枚举**（均允许 `null`）：
  - `relevance`：`核心正宗` | `产业链受益` | `纯情绪蹭概念`
  - `character`：`连板妖股` | `趋势中军` | `20cm弹性` | `跟风老庄`
  - `recognition`：`老龙头` | `核心前排` | `补涨小弟`
- **`Optional[T]` PATCH 语义**：`stock_themes` 与 `themes` 的更新 DTO 使用自定义 `Optional[T]`，严格区分「字段未传入（保持原值）」「显式传入 `null`（清空为 `NULL`）」「传入具体值（校验并更新）」。

### 3.2 近 30 个交易日上榜统计口径

- **窗口定义**：以滚动 **最近 N 个交易日**（默认 `30`，非自然日）为统计窗口，字段名保留 `*_30d` 与 `appearance_30d` 以兼容前端。
- **交易日历来源**：
  - 主口径（`calendar_source: "index"`）：按对应市场基准指数日线确定交易日序列（A 股 `sh000001`、美股 `SPY`）。
  - 离线兜底（`calendar_source: "observed_fallback"`）：指数拉取不可用时，回退至 SQLite 内同市场 `completed` 运行观测到的交易日序列。
- **核心统计字段**：
  - `days_30d` / `observed_days_30d`：标的在窗口内命中天数 / 同市场全部已完成运行覆盖天数。
  - `sessions_30d` / `observed_sessions_30d`：命中的场次数 / 窗口内总场次数（批量为 `b:{batch_id}`，独立运行为 `r:{run_id}`）。
  - `strategy_hits_30d` / `distinct_strategies_30d`：去重 `(effective_date, strategy)` 命中数 / 去重策略数。
  - `streak_days`：沿窗口内排序后的已观测交易日从锚点向前连续命中的天数。
  - `is_first_appearance`：窗口内首次上榜（`days_30d == 1`）。

### 3.3 导出与无状态 CLI 契约

- **CSV 导出**：所有 `/export` CSV 响应均自动前置 UTF-8 BOM（`\xef\xbb\xbf`），其中选股与批量汇总导出附带 `appear_*_30d` 上榜统计字段。
- **无状态 CLI（`server -a` / `server -u`）**：
  - 仅执行对应市场全部已注册策略的默认参数扫描；禁止同时传 `-a` 与 `-u`，禁止附加额外位置参数。
  - 成功时向 `stdout` 输出单行纯净 UTF-8 `BatchOutput` JSON 并以退出码 `0` 退出；进度日志与错误仅写入 `stderr`，失败时退出码为 `1` 且 `stdout` 为空。
