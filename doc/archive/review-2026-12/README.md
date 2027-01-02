# 历史审查报告归档（2026-12-30 重构前基线）

> [!WARNING]
> 本目录保存的是 **2026-12-30**（Commit `e27e2ad` / `b055784`）在全仓重构前产出的代码体检与路线图文档，**仅供追溯历史演进背景，不再代表当前代码现状**。
>
> 后续提交（`cbd7c57` ~ `db64f4d`）已落地了其中绝大部分改造，例如：
> - 抽离 `src/internal/series/` 与 `MarketService` 接口，策略过滤从 `internal/market` 移回 `internal/screener`；
> - 周二见 / 周三见刷新状态机下沉至 `internal/screener`，`internal/api` 补齐 `TaskManager` 与分段锁；
> - 新增 Schema v4（`stock_concepts_cache`）与 Schema v5（`ashare_daily_cache`）；
> - 前端拆分 `components/common|screener|theme|weekly/`、`hooks/`、分域 `types/` 与工作区保活；
> - 补齐 `.github/workflows/ci.yml`（`tsc --noEmit`、`go vet`、`go test`、`-race`）。
>
> 开发或评估当前项目时，请以当前源码及 [`doc/architecture.md`](../../architecture.md)、[`doc/api-contract.md`](../../api-contract.md)、[`AGENTS.md`](../../../AGENTS.md) 为准。
