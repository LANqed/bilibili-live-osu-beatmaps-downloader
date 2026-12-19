# Bilibili 直播 osu! 点图助手

直连 **Bilibili 直播间弹幕 WebSocket** 的 **osu! 自动点图与铺面下载工具**，无需额外桥接服务（不再依赖 LAPLACE），使用 **Go** 单文件编译，内置 **Material Design 2** 风格 Web 控制台。

## 主要功能

- **直连 B 站直播间弹幕服务器**：
  - 自动将短房间号解析为真实房间号，自动获取 `buvid3` 并执行 **WBI 签名**请求 `getDanmuInfo`。
  - 原生支持 B 站二进制 WebSocket 协议（认证握手、30 秒定时心跳保活、**Zlib / Brotli** 递归解压与自动指数退避重连）。
  - 留空 `BILI_COOKIE` 可游客直连；填写 Cookie 或 `SESSDATA` 后可显示完整观众用户名并减少触发风控概率。
- **多格式弹幕识别**（普通弹幕 `DANMU_MSG` 与醒目留言 `SUPER_CHAT_MESSAGE`，自动过滤红包/抽奖等非普通弹幕）：
  - `osu 4274117` / `!osu 4274117` / `osu114514` / `!osu114514`（支持不输入空格直接跟谱面 ID）
  - `osu.ppy.sh/b/4274117` / `https://osu.ppy.sh/beatmaps/4274117`
  - `osu.ppy.sh/s/2041750`
  - `osu.ppy.sh/beatmapsets/2041750#osu/4274117`
- **多镜像源自动解析与回退下载**：
  - 自动将单图 ID（`beatmapId`）解析为铺面集 ID（`beatmapsetId`），依次尝试 **Sayobot → osu.direct**。
  - 按 **Sayobot → Nerinyan → osu.direct** 顺序下载 `.osz`，校验 ZIP 文件头（`PK\x03\x04`）后原子落盘；所有临时下载文件（`.tmp`）统一保存在当前目录的 `./downloads`。
  - 支持同铺面集冷却去重、无视频版本（`NO_VIDEO`）与本地已存在铺面复用。
- **自动检测 osu! 版本并定向导入（Windows）**：
  - 实时检测当前运行的 osu! 是 **Stable** 还是 **lazer**，直接调用当前运行版本的 `osu!.exe` 导入 `.osz`，**不使用系统默认文件关联**（避免在玩 lazer 时误拉起 Stable）。
  - 检测到 **osu! 未运行**时，不会强行启动游戏，而是自动将 `.osz` 放入 osu! Stable 的 `Songs` 目录（支持 `OSU_SONGS_DIR` 指定或自动探测）。
- **Material Design 2 Web UI（实时响应）**：
  - 默认监听 `http://127.0.0.1:9697`，通过 WebSocket 实时推送直播间连接状态、当前 osu! 版本、点图队列与下载结果。
  - 支持手动输入弹幕格式测试下载、一键导入已下载 `.osz`、打开下载目录、清空历史记录。
  - 在 Web UI 中修改房间号、Cookie 等设置会实时写入 `.env` 并立即热重连直播间。
- **OBS 透明排队悬浮窗（浏览器源）+ tosu 自动联动**：
  - 内置 `http://127.0.0.1:9697/overlay` 透明背景悬浮窗页面，可在 OBS Studio 中作为「浏览器」来源直接添加。
  - 默认轮询本地 **tosu**（`http://127.0.0.1:24050/json`）自动识别当前正在游玩的铺面：匹配队列中的点图时自动置顶显示「正在游玩」；进入结算界面或游玩后切换其他铺面时自动标记已玩并移出排队（同铺面切回选歌换 Mod 不会误删）。
  - 在控制台也支持手动一键标记“已游玩并移出排队”或“清空排队”，悬浮窗通过 WebSocket 即时同步更新。
- **点图历史持久化**：
  - 点图记录自动原子保存至 `./history.json`（默认保留最近 500 条），重启后自动恢复。
- **GitHub Release 自动更新追踪**：
  - 自动追踪 [LANqed/bilibili-live-osu-beatmaps-downloader](https://github.com/LANqed/bilibili-live-osu-beatmaps-downloader) 最新 Release，启动时及每 30 分钟自动检查更新，也在 Web 控制台顶部栏支持一键手动检查、查看完整 Release 更新说明与直链下载。

## 快速开始

### 1. 运行本程序

```powershell
.\dist\bilibili-osu-downloader.exe
```

启动后会自动打开浏览器访问 `http://127.0.0.1:9697`。

### 2. 配置直播间房间号

- **方式 A（推荐）**：在 Web UI 右上角点击“设置”图标（或首页提示栏的“配置房间号”），输入你的 B 站直播间房间号（支持短号或长号）并保存，程序将立即连接弹幕服务器。
- **方式 B**：复制 [.env.example](.env.example) 为 `.env`，填写 `ROOM_ID`（及可选的 `BILI_COOKIE`）后启动程序。

### 3. 在 OBS Studio 中使用排队悬浮窗（可选）

1. 在 OBS 中新增一个 **浏览器（Browser）** 来源。
2. URL 填写 `http://127.0.0.1:9697/overlay`（也可以在 Web UI 顶部栏点击 **OBS 悬浮窗** 图标自定义主题/条数/标题后一键复制地址）。
3. 建议宽度 `420`、高度 `600`，页面背景已自动透明，无需额外配置自定义 CSS。
4. 支持的可选 URL 参数：`mode=queue|downloading|recent`、`theme=dark|light`、`max=8`、`title=自定义标题`、`hideEmpty=1`。

## 配置说明（`.env`）

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `ROOM_ID` | *(空 / 0)* | B 站直播间房间号（支持短号与真实房间号） |
| `BILI_COOKIE` | *(空)* | 可选：B 站完整 Cookie 或单个 `SESSDATA` 值（留空可游客直连，填写可显示完整用户名并减少风控） |
| `DOWNLOAD_DIR` | `./downloads` | 铺面保存目录（临时 `.tmp` 文件也固定下载在 `./downloads`） |
| `OSU_SONGS_DIR` | *(自动检测)* | osu! Stable 的 `Songs` 目录，当 osu! 未运行时自动将 `.osz` 放入此处 |
| `TOSU_URL` | `http://127.0.0.1:24050/json` | tosu 实时状态接口地址，用于识别当前游玩铺面并自动推进排队（留空关闭） |
| `HISTORY_FILE` | `./history.json` | 点图记录持久化文件路径 |
| `AUTO_OPEN` | `true` | 当 osu! 运行中时，下载完成后是否自动定向导入到当前打开的 osu! 版本 |
| `NO_VIDEO` | `false` | 优先下载无背景视频（No-Video）版本 |
| `COOLDOWN_MS` | `10000` | 同一个铺面集 ID 的冷却时间（毫秒） |
| `LISTEN_SUPERCHAT` | `true` | 是否同时解析醒目留言（Super Chat）中的点图 |
| `WEB_PORT` | `9697` | 本地 Web UI 监听端口 |
| `OPEN_WEB_UI` | `true` | 启动时自动在浏览器中打开 Web UI |

## 从源码构建与测试

### 环境要求

- [Go](https://go.dev/) 1.23+
- [Bun](https://bun.sh/)（用于构建 `web/` 目录下的 React + MUI 前端）

### 一键构建

```powershell
# 首次构建前安装前端依赖
cd web
bun install
cd ..

# 构建 Web UI 及 dist/bilibili-osu-downloader.exe
.\build.ps1
```

### 运行测试

```powershell
go test -v ./...
```

## 项目结构

```text
.
├── cmd/bilibili-osu-downloader/  # 主程序入口与任务队列协调
├── internal/
│   ├── biliclient/               # Bilibili 直播间弹幕直连客户端（WBI/Brotli/Zlib/心跳重连）
│   ├── config/                   # .env 与环境变量配置加载/保存
│   ├── downloader/               # Sayobot / Nerinyan / osu.direct 解析、下载与定向导入
│   ├── osudetect/                # Windows osu! Stable/lazer 进程检测与 Songs 目录探测
│   ├── parser/                   # 弹幕铺面命令与链接解析
│   └── webui/                    # HTTP/WebSocket API、历史记录持久化与 go:embed 前端产物
├── web/                          # React + TypeScript + MUI v5 (MD2) 前端源码
├── build.ps1                     # 一键构建脚本
└── .env.example                  # 配置示例
```

## 致谢

- 铺面镜像与元数据接口感谢 [Sayobot](https://osu.sayobot.cn/)、[Nerinyan](https://nerinyan.moe/) 与 [osu.direct](https://osu.direct/)。
