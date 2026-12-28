# GiveMeMoney（FaCai）

一个用来做 **A 股和美股选股、盘后复盘** 的小工具，免费开源，打开就能用。

## 怎么用（用户看这里）

不用装任何环境，也不用折腾配置，直接去本仓库的 **Releases** 页面下载就行：

- **桌面版（推荐）**：下载 `GiveMeMoney.exe`（或 `GiveMeMoney-Release.exe`），双击打开就能用。数据会自动保存在你电脑的系统配置目录（`%AppData%\GiveMeMoney\`），关掉软件也不会丢。
- **网页版**：下载 `server.exe`，双击运行后在浏览器里打开 `http://127.0.0.1:8000` 就可以用了。Linux 下也有对应的服务端文件。

> 小提醒：这个工具只用来辅助看盘和复盘学习，**不构成任何投资建议**哦，买啥卖啥自己拿主意。

## 大概有这几个功能

- **一键选股**：内置了几套现成的趋势和形态筛选方案，点一下就能自动帮你把 A 股、美股扫一遍，还能直接点开看日 K、周 K 和导出表格。
- **上榜记录**：自动帮你记着哪些股票最近 30 个交易日经常出现，不用自己拿本子记。
- **题材复盘**：可以把看好的股票按题材归类、打标签，支持表格和思维导图两种看法，也支持直接导入 AI 整理好的内容。
- **周三见**：专门用来跟踪 A 股每周成交额放量异动的小功能。
- **长桥自选同步**：如果你用长桥证券，可以把选出来的股票或题材分组一键同步到自选股里（可选功能，不配也能正常用其他功能）。

如果需要使用长桥同步，或者拉美股行情想走代理，可以参考仓库里的 [`.env.example`](.env.example) 进行配置；**切勿把自己的真实密钥提交到仓库里**。

## 命令行调用（脚本 / 其他软件集成）

如果你不想启动网页服务，只是想在脚本或其他软件里一键拿到全策略选股结果，可以直接给服务端程序加参数运行（`-a` 扫 A 股、`-u` 扫美股，两个参数不能同时传）：

- **纯无状态**：不会启动 HTTP 服务，也不会创建 `data/` 目录或读写数据库。
- **输出约定**：`stdout` 只输出纯净的 UTF-8 单行 JSON（完整 `BatchOutput` 结构），进度日志和错误信息走 `stderr`；成功退出码为 `0`，失败为 `1`（失败时 `stdout` 为空）。
- **调用提醒**：**不要用 `2>&1` 合并输出**（否则日志会破坏 JSON 解析）；全市场扫描通常需要几十秒到几分钟，调用时记得设置合适的超时。美股如需走代理或长桥兜底，通过环境变量（如 `HTTP_PROXY` / `HTTPS_PROXY`、`APP_DATA_DIR`）传入即可。

### Shell

```bash
# Linux 上首次运行先加执行权限
chmod +x server-linux

# A 股一键全策略选股，并保存 JSON 到文件（进度日志显示在终端）
./server-linux -a > ashare.json

# 美股一键全策略选股，用 jq 查看每个策略命中数
./server-linux -u | jq '.runs[] | {strategy, count: (.results | length)}'
```

### Python

```python
import json
import subprocess

res = subprocess.run(
    ["/path/to/server-linux", "-a"],  # 美股改为 "-u"
    capture_output=True,
    text=True,
    encoding="utf-8",
    timeout=300,
)
if res.returncode != 0:
    raise RuntimeError(f"选股失败: {res.stderr.strip()}")

data = json.loads(res.stdout)  # BatchOutput JSON
for run in data["runs"]:
    print(run["strategy"], len(run["results"]))
```

## 给开发者

本项目使用 **Go + React + Wails v2** 编写，具体代码结构和怎么跑，请直接克隆到本地用 AI 看一遍就行。

## 开源协议

[GPL-3.0](LICENSE)
