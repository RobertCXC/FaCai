# AGENTS.md

本文件面向参与本仓库开发的所有 AI Coding Agent 与协作者，约定项目核心方向、目录结构与已验证的技术红线。

## 1. 项目目标与核心架构

**核心目标**：用一套 Go 核心业务逻辑，同时产出 **Web 服务端** 与 **独立桌面客户端（离线/本地可用）**，并让两端共用同一套 Web 前端页面，保持最低的开发与维护成本。

四项已敲定的技术选型：

1. **技术栈**：Go（`>= 1.26`，纯 Go、`CGO_ENABLED=0`）+ Web 前端（React + Vite + TypeScript）。
2. **双端形态**：
   - **Web 服务端**：通过 `src/cmd/server` 编译部署，直接托管 API 与嵌入的前端静态资源。
   - **独立桌面客户端**：通过 `src/cmd/desktop` + **Wails v2** 打包，把 Go 后端一并打进客户端，支持离线运行与本地文件/系统能力，不依赖外部服务器。
3. **代码复用**：核心业务逻辑全部沉入 `src/internal/`；`cmd/server`、`cmd/desktop`（及按需新增的 `cmd/cli`）仅做启动组装与入口适配。
4. **桌面通信（方案 A — 内嵌本地 HTTP 服务）**：桌面端启动时在后台监听 `127.0.0.1:0`（随机端口），直接复用服务端 HTTP 路由。前端只维护一套 HTTP / SSE 请求代码，F12 DevTools 可直接抓包调试。

## 2. 目录结构

顶层按 **文档（`doc/`）/ 源码（`src/`）/ 测试（`test/`）** 三段划分；全部可构建工程（Go 模块、Wails 配置、前端工程）收拢在 `src/` 内：

```text
givememoney/
├── AGENTS.md                 # Agent 协作指引与架构红线（本文件）
├── .gitignore
├── .gitattributes
├── .env.example              # 环境变量占位模板（真实 .env 禁止入库）
├── LICENSE
├── doc/                      # 文档：架构决策(ADR)、API 契约、部署说明、迁移排雷记录
├── src/                      # 全部源码（单一 Go module + 单一前端工程）
│   ├── go.mod                # module 根目录（如 github.com/RobertCXC/FaCai/src）
│   ├── go.sum
│   ├── embed.go              # 统一 //go:embed all:frontend/dist（避免子包无法用 ..）
│   ├── cmd/
│   │   ├── server/           # Web 服务端入口（HTTP 服务 + 静态资源/SPA 回退）
│   │   │   └── main.go
│   │   ├── desktop/          # Wails v2 桌面端入口（仅壳层与薄桥接）
│   │   │   ├── wails.json    # 配置 frontend:dir="../../frontend"、wailsjsdir="../../frontend"
│   │   │   ├── build/        # 图标与各平台打包配置（build/bin/ 已忽略）
│   │   │   ├── main.go       # 启动 127.0.0.1:0 回环服务、配置 WebviewUserDataPath、生命周期
│   │   │   └── app.go        # 极薄绑定：GetAPIInfo()、OpenExternalURL()、SaveFileDialog()
│   │   └── cli/              # （按需）批处理 / GitHub Actions 定时跑批入口，共用 internal/
│   ├── internal/             # 多端复用的 Go 核心业务代码（禁止 import Wails 包）
│   │   ├── config/           # 配置加载、可写数据目录、内嵌 tzdata、HTTP/代理传输构造
│   │   ├── db/               # modernc.org/sqlite 连接池、WAL/FK/JSON1、增量迁移与仓储
│   │   ├── market/           # 外部行情适配器（Yahoo v8 / A 股直连 tcp4 / TradingView / 长桥）
│   │   ├── screener/         # 选股策略、指标、W-FRI 周线聚合、任务取消与 SSE 事件中心
│   │   ├── theme/            # 题材复盘与文本/JSON 导入解析
│   │   ├── longbridge/       # 长桥自选同步（API Key / OAuth 2.0）与错误分类
│   │   └── api/              # 共享 HTTP 路由、DTO、中间件（CORS/Token/SSE）、CSV 导出
│   └── frontend/             # 两端共用的 React + Vite + TS 前端
│       ├── package.json
│       ├── vite.config.ts
│       ├── index.html
│       ├── src/              # 页面、组件、状态、唯一一套 API/SSE 请求封装
│       ├── wailsjs/          # Wails 生成绑定（默认建议入库，方便 CI 无 Wails 构建前端）
│       ├── dist/             # 构建产物（忽略）
│       └── pages-dist/       # 静态快照构建产物（忽略）
└── test/                     # 自动化测试与固定样本（不放生产代码）
    ├── golden/               # 小体积固定快照/K 线 JSON（算法与旧版对拍用）
    ├── integration/          # DB / HTTP / SSE / 回环鉴权集成测试
    └── e2e/                  # （按需）桌面端或浏览器冒烟测试
```

### 目录放置规则

- **静态嵌入必须放在 `src/embed.go`**：Go 的 `//go:embed` 不允许 `..` 上级路径，`cmd/server` 与 `cmd/desktop` 通过导入 `src` 包复用同一份 `frontend/dist` `embed.FS`。
- **Wails 隔离在 `src/cmd/desktop/`**：`src/internal/` 与 `src/cmd/server/` **严禁**引入任何 `github.com/wailsapp/wails/v2` 依赖，保证服务端与 CLI 可纯 Go 无界面编译运行。
- **前端只在 `src/frontend/src/api/` 适配一次运行时环境**：
  - Web 服务端模式：使用同源相对路径 `""`，无需桌面 Token。
  - Wails 桌面模式：启动时调一次 `window.go.main.App.GetAPIInfo()` 拿到 `{ baseUrl, token }`。
  - 导出下载与外链跳转在桌面端统一收口（如 `runtime.BrowserOpenURL` / 原生保存对话框或纯前端导出），不要散落写死 `/api/...` 相对 `<a href>` 或裸 `target="_blank"`。
- **文档与测试归位**：架构改动与接口契约同步更新到 `doc/`；跨模块验证与 Golden 样本放入 `test/`；单元测试可按 Go 惯例与源码同包放 `*_test.go`。
- **工作区边界**：本仓库是新主项目，旧项目（如 `givemimoney`）仅作只读参考，除非用户明确要求，否则不要修改旧仓库源码或原数据库。

## 3. 已验证的技术红线（不要重复踩坑）

以下约束均已通过本机 PoC 与源码核对实测确认：

1. **纯 Go 零 CGO**：所有依赖必须保持 `CGO_ENABLED=0` 可在 Windows 与 Linux（`ubuntu-latest`）编译通过；工具链要求 Go `1.26+`（以支持 `modernc.org/sqlite@v1.64+`、`wails/v2@v2.17+`、`openapi-go@v0.34+`）。
2. **禁止把 SSE 挂在 Wails `AssetServer.Handler` 上**：Wails v2.17.4 的 `contentTypeSniffer` 仍未实现 `http.Flusher`，SSE 必须走 `127.0.0.1:0` 独立 HTTP 服务。
3. **固定 WebView Origin 以保住 `localStorage`**：桌面窗口始终加载 Wails 内建 origin（Windows 生产为 `http://wails.localhost`，macOS/Linux 生产为 `wails://wails`；`wails dev` 会附带端口，如 `http://wails.localhost:<port>`），绝不要让 WebView 直接 `Navigate` 到 `http://127.0.0.1:<随机端口>`。同时必须显式设置可写的 `windows.Options.WebviewUserDataPath`（如 `os.UserConfigDir()/GiveMeMoney/webview2`）。
4. **回环 HTTP 安全基线**：
   - 必须监听 `127.0.0.1:0`（禁用 `:0`，防止暴露局域网与触发防火墙弹窗）。
   - CORS 禁用 `*`，仅精确放行当前平台 Wails origin（开发模式按需放行 `http://wails.localhost:<devPort>` / `http://localhost:5173`）。
   - 每次启动生成随机 Token：普通请求走 `X-App-Token` Header，`EventSource` 走 `?token=` 查询参数。
5. **SQLite（`modernc.org/sqlite`）配置**：
   - DSN 必须显式带 `_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)`，确保连接池每条连接都生效。
   - 默认启用 JSON1（`json_extract` 可用）；写路径建议使用单写连接或读写分离避免 `SQLITE_BUSY`。
6. **外部行情与长桥网络规则**：
   - **自定义 `http.Transport` 务必显式决定代理策略**：Go 自定义 Transport 不会默认读取 `HTTP_PROXY` / `HTTPS_PROXY`。
   - **美股日线（Yahoo）**：优先直连 Yahoo v8 `chart` API（纯 `net/http`、零依赖、`Proxy: http.ProxyFromEnvironment`、Chrome UA；`meta.shortName` 免 crumb，可绕开 v10 `quoteSummary` 401）；如用 `go-yfinance`，必须显式 `config.Get().SetProxy(...)`。保留长桥 `HistoryCandlesticksByDate` 作兜底。
   - **国内 A 股**：默认 `Proxy: nil` + 强制 `tcp4`，并配宽松数字解析（如 `FlexFloat` / `FlexInt`）处理 `"-"` / `""` / `null` / 字符串数字混杂与成交量单位差异。
   - **长桥 `openapi-go`**：默认直连 `openapi.longbridge.com` 可能走 IPv6 被重置，应注入自定义 `cfg.Client`（走环境变量代理，或国内 `Proxy: nil` + `tcp4` + `https://openapi.longbridge.cn`）。只做自选同步或拉日线时设置 `QuoteTransport = "http"`。注意 SDK 结构体字段拼写为 `WatchedGroup.Securites`，且 `config` 包导入时会触发 `godotenv/autoload` 自动读 `cwd/.env`——桌面端必须显式传凭证或从用户配置目录加载。
   - **长桥错误分类**：致命错误（HTTP `401`/`403`/`429`、`CodeGatewayRateLimited=459101`、`oauth.ErrNoToken`/`ErrTokenCleared`/`*RevokeError`、地区限制错误、超时/网络错误）直接中止；单股代码无效等非致命业务错误才允许逐股回退。
7. **API、时间与数值语义**：
   - `PATCH` 区分「未传 / 显式 `null` / 有值」必须使用自定义 `Optional[T]`。
   - `NaN`/`Inf` 清洗为 JSON `null`；空切片初始化为 `[]`（避免 Go `nil` 序列化成 `null`）；CSV 导出带 UTF-8 BOM（`\xef\xbb\xbf`）。
   - 入口包引入 `import _ "time/tzdata"`，确保 Windows / 精简容器具备 `Asia/Shanghai` 与 `America/New_York` 时区数据。
   - 与旧版 Python 计算对拍时留意 `round()`（银行家舍入 half-to-even）与 `W-FRI` 周线聚合/周中折算。
8. **优雅退出与可写目录**：
   - 桌面端不能假设 `cwd` 可写，SQLite 与 `.env`/配置应放 `os.UserConfigDir()/GiveMeMoney`（可选便携模式）。
   - `OnShutdown` 顺序：取消后台任务 `context.Context` → `httpServer.Shutdown` → 关闭 SQLite 刷盘。

## 4. 常用命令与约定

- **一键测试与全端编译（任务完成后必跑）**：在仓库根目录提供 `./Debug.ps1`（日常开发/调试，保留调试符号）与 `./Release.ps1`（正式发布，启用 `-ldflags="-s -w"` 瘦身，文件名带 `-Release` 后缀），两者均调用 `./build.ps1`（`-Mode Debug|Release`）。每次构建前会清空 `output/` 中除数据库（`data/`、`*.db*`、`*.sqlite*`）以外的文件，再在 `CGO_ENABLED=0` 下依次构建前端、运行 `go test -count=1 ./...`、Wails 桌面端打包与 Windows/Linux 服务端编译，最终统一输出到 `output/`。可选参数：`-SkipTest`、`-SkipDesktop`、`-SkipServer`、`-Clean`。
  - **交付红线**：每次完成代码改动（尤其是涉及后端、前端或嵌入资源时）后，**必须**在根目录跑一遍 `./build.ps1` 确认测试与双端编译全部通过后再汇报完成。
- Go 依赖管理与测试（在 `src/` 下执行）：`go mod tidy`、`go test ./...`
- 服务端构建（在 `src/` 下执行）：`go build ./cmd/server`
- 桌面端构建/开发（在 `src/cmd/desktop/` 下执行）：`wails dev` / `wails build`
- 密钥与数据安全：严禁在代码、日志、测试报告或 Git 提交中输出真实 API Key / Secret / Token；严禁提交 `.env`、`*.db*`、编译产物与大型临时下载包。
- Git 提交规范：每次代码提交的 Commit Message 必须使用**中文**，并且写得**详细**（包含清晰的标题和正文说明改动背景、主要变更点及验证情况）。
