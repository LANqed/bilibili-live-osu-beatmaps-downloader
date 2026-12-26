# Bilibili 直播 osu! 点图助手

直连 B 站直播间弹幕的 **osu! 自动点图与谱面下载工具**。单文件开箱即用，内置 Web 控制台、OBS 透明排队悬浮窗与 tosu 游玩状态联动。

## 主要功能

- **直连 B 站弹幕**：填入房间号即可监听普通弹幕与醒目留言（自动过滤红包/抽奖弹幕），支持断线重连。
- **多源自动下载**：依次通过 **Sayobot → Nerinyan → osu.direct** 解析并下载 `.osz`，支持冷却防刷屏与无视频版本（No-Video）。
- **精准导入 osu!**：自动识别当前运行的是 **Stable** 还是 **lazer** 并定向导入；游戏未运行时自动放入 Stable `Songs` 目录。
- **OBS 排队悬浮窗 + tosu 联动**：提供透明背景浏览器源，实时显示排队列表与点图观众；配合本地 **tosu** 自动标记「正在游玩」并在打完或换歌后移出队列。
- **Web 控制台 & 自动更新**：浏览器实时管理队列、测试点图、热修改配置，并自动追踪 GitHub 最新 Release。

## 支持的点图格式

观众发送以下任意格式（支持普通弹幕与醒目留言）即可自动下载：

```text
osu 4274117
!osu 4274117
osu114514
!osu114514
osu.ppy.sh/b/4274117
osu.ppy.sh/s/2041750
https://osu.ppy.sh/beatmapsets/2041750#osu/4274117
```

## 快速上手

### 1. 下载并运行

前往 [Releases](https://github.com/LANqed/bilibili-live-osu-beatmaps-downloader/releases) 下载 `bilibili-osu-downloader-windows-amd64.exe`（或 `.zip`）并直接运行，程序会自动打开控制台：

```text
http://127.0.0.1:9697
```

### 2. 配置直播间

点击控制台右上角 **设置** 图标，填写你的 B 站直播间 **房间号（`ROOM_ID`）** 并保存即可开始监听。

> 留空 Cookie 可游客直连；填写 B 站 Cookie 或 `SESSDATA` 后可显示完整观众昵称并减少触发风控。

### 3. 添加 OBS 排队悬浮窗（可选）

1. 在 OBS 中新增 **浏览器（Browser）** 来源。
2. 地址填入 `http://127.0.0.1:9697/overlay`（可在控制台顶部栏点击 **OBS 悬浮窗** 图标自定义标题、显示条数、空队列自动隐藏后一键复制）。
3. 建议尺寸设为宽 `420` × 高 `600`（背景已默认透明）。
4. 若本地同时运行 **tosu**（默认 `http://127.0.0.1:24050/json`），排队状态会自动随当前游玩进度推进；也可在控制台手动勾选移出排队。

## 常用配置

所有配置均可直接在 Web 控制台修改（自动保存到同目录 `.env`），也可参考 [.env.example](.env.example) 手动配置：

| 配置项 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `ROOM_ID` | *(空)* | B 站直播间房间号（支持短号与长号） |
| `BILI_COOKIE` | *(空)* | 可选，B 站 Cookie 或 `SESSDATA` |
| `DOWNLOAD_DIR` | `./downloads` | `.osz` 谱面保存目录 |
| `OSU_SONGS_DIR` | *(自动检测)* | osu! 未运行时自动放入的 Stable `Songs` 目录 |
| `TOSU_URL` | `http://127.0.0.1:24050/json` | tosu 状态接口（留空关闭自动切歌判断） |
| `AUTO_OPEN` | `true` | 下载完成后自动导入当前运行的 osu! |
| `NO_VIDEO` | `false` | 优先下载无背景视频（No-Video）版本 |
| `COOLDOWN_MS` | `10000` | 同谱面集冷却时间（毫秒） |
| `LISTEN_SUPERCHAT` | `true` | 是否同时识别醒目留言（SC）点图 |
| `WEB_PORT` | `9697` | 本地 Web 控制台与悬浮窗端口 |

## 从源码构建

需要 [Go](https://go.dev/) 1.23+ 与 [Bun](https://bun.sh/)：

```powershell
# 首次构建安装前端依赖
cd web; bun install; cd ..

# 编译前端与 dist/bilibili-osu-downloader.exe
.\build.ps1

# 运行单元测试
go test ./...
```

## 致谢

谱面镜像与元数据接口感谢 [Sayobot](https://osu.sayobot.cn/)、[Nerinyan](https://nerinyan.moe/) 与 [osu.direct](https://osu.direct/)。
