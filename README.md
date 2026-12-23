# Telegram Launcher · 电报启动器 | 电报多账号启动器

> **电报启动器 | 电报多账号启动器 | Windows 原生 Telegram 多实例与多账号管理工具**
>
> 一款使用 Go 语言重写的 Windows 桌面程序，用于在一个界面中集中扫描、批量启动、恢复窗口并安全管理本机多个独立的 Telegram 账号实例（由早期 PyQt6 版本重写而来）。

![Go](https://img.shields.io/badge/Go-1.26.5-00ADD8?logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/Platform-Windows-0078D4?logo=windows&logoColor=white)
![UI](https://img.shields.io/badge/UI-lxn%2Fwalk-2E8B57)
![Type](https://img.shields.io/badge/Type-Desktop%20App-6C757D)
![Status](https://img.shields.io/badge/Status-Active-brightgreen)

---

## 项目简介

如果你在本机为不同用途登录了多个 Telegram 账号——例如工作沟通、社群运营、客户支持、渠道分发或开发测试——很可能会遇到这样的麻烦：每个账号都需要放在独立的目录里，分别找到对应的 `Telegram.exe` 再双击启动；账号一多，目录层级深、窗口互相遮挡，稍不留神还会重复打开同一个程序，或者误把更新缓存目录中的 `Telegram.exe` 副本当成可用实例启动，导致登录状态混乱、磁盘上出现额外进程。

**Telegram Launcher（电报启动器 / 电报多账号启动器）** 正是为解决这类问题而设计的。它以原生 Windows 窗口呈现，左侧展示从指定根目录递归扫描出的所有可用 Telegram 实例，支持多选后按顺序启动；如果某个 EXE 路径对应的程序已经在运行，则优先复用已有进程并恢复其窗口，而不是再新建一份。右侧列出当前系统中正在运行的 Telegram 进程，支持刷新、打开窗口、标记（普通标记 / 重点标记）以及带保护的进程关闭，方便你在复杂场景下快速辨识"哪些账号正在运行、哪些不能误关"。

程序启动时会按间隔依次拉起所选实例，并可按设定值让窗口逐级级联偏移，避免多个窗口完全重叠而无法定位。所有配置写入 JSON 文件，支持便携模式（与 EXE 同目录）与用户配置模式自动切换；在无控制台窗口的情况下，关键操作与错误会写入文件日志，便于排查。项目采用清晰的分层架构，配套初学者友好的架构讲解文档与自动化测试，适合既想直接使用、又想学习 Windows 桌面程序工程实践的用户。

## 核心特性

- **递归扫描与智能过滤**：自动查找根目录下的 `Telegram.exe`，按完整目录名、不区分大小写跳过 `temp`、`tupdates` 等缓存 / 更新目录及其子目录；`temp-account` 等正常业务目录不受影响。
- **指定文件夹扫描**：既可扫描默认目录，也可按文件夹名称指定扫描范围，两种模式共用同一套过滤规则。
- **多选顺序启动 / 打开**：一次勾选多个账号，按顺序依次启动或打开；同一 EXE 路径已在运行时优先复用，避免重复开进程。
- **窗口恢复而非重建**：对已运行进程右键"打开窗口"，只恢复并激活已有窗口；即便恢复失败也绝不会退化为新建进程。
- **窗口级联与启动间隔**：可配置启动延迟（秒）与窗口偏移量（像素），多窗口自动错开排列。
- **系统级进程管理**：枚举、刷新和关闭系统中的 Telegram 进程；右侧进程列表覆盖系统范围，不局限于扫描根目录。
- **标记与关闭保护**：支持普通标记、重点标记与进程关闭保护，防止批量操作时误关重要账号。
- **双配置模式**：EXE 同目录存在 `config.json` 时使用便携配置，否则自动保存在 Windows 用户配置目录的 `TelegramLauncher` 文件夹。
- **无控制台文件日志**：发布版以无控制台方式运行，关键操作和异常信息落盘记录，方便定位问题。
- **Go 原生实现**：基于 `lxn/walk` 与 `golang.org/x/sys`，单文件分发，无需 Python 运行时或额外依赖环境。

## 快速开始

### 环境要求

| 项目 | 要求 |
| --- | --- |
| 操作系统 | Windows（依赖 Win32 API 与窗口管理） |
| Go 工具链 | 与 `go.mod` 声明一致的 Go 版本（1.26.5） |
| Telegram | 本机已安装 portable / 独立目录形式的 Telegram 桌面版 |

### 从源码构建

```powershell
# 拉取依赖
go mod tidy

# 调试构建（保留控制台，便于查看输出）
go build -o telegram-launcher-debug.exe ./cmd/telegram-launcher

# 发布构建（隐藏控制台窗口）
go build -ldflags="-H=windowsgui" -o telegram-launcher.exe ./cmd/telegram-launcher
```

构建完成后，将 `telegram-launcher.exe` 放到任意目录运行即可。若希望使用便携配置，把 `config.example.json` 复制为同目录下的 `config.json` 并按需要修改。

### 配置说明

配置文件为 JSON 格式，字段与默认值如下（可参考 [config.example.json](config.example.json)）：

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `default_tg_folder` | `"E:/TG Private chat"` | 默认扫描的 Telegram 根目录，建议填写你自己存放多账号的文件夹 |
| `auto_refresh_interval` | `0` | 仅保留配置兼容，**当前尚未实现定时刷新** |
| `launch_delay` | `1.0` | 连续启动多个实例时的间隔，单位秒 |
| `window_offset` | `50` | 窗口级联偏移，单位像素；设为 `0` 表示不移动窗口，而非不打开窗口 |

配置写入采用临时文件 + 原子替换方式，降低异常中断导致配置损坏的风险。修改 `default_tg_folder` 后重新启动程序即可生效。

## 使用与注意事项

1. **目录组织**：推荐为每个 Telegram 账号建立独立子目录，目录内各放一份 `Telegram.exe` 及其数据，便于扫描结果与账号一一对应。程序以"规范化后的完整 EXE 路径"区分实例，不同目录下的同名文件夹不会被错误合并。
2. **缓存目录自动排除**：`temp`、`tupdates` 等完整目录名会被忽略，避免误启动更新残留副本；过滤规则不区分大小写，且普通扫描与指定扫描一致。
3. **右侧进程列表是系统范围的**：它显示的是当前系统中全部 Telegram 进程，不限于左侧扫描根目录。因此"关闭全部"会尝试处理系统中未受保护的 Telegram 进程，请务必先确认标记状态，谨慎操作。
4. **窗口恢复的边界**：进程在运行但缩到托盘时，主窗口可能暂时不可见，"打开窗口"会尝试恢复并激活它；该操作失败不会创建替代进程。托盘恢复与前台激活等真实桌面行为建议按测试文档进行人工验收。
5. **重新构建后再验证**：修改源码后必须重新构建并运行新的 EXE，已经在运行的旧程序不会自动更新。`assets/app.manifest` 需要额外编译为 Windows 资源后嵌入，普通 `go build` 不会自动处理该文件。
6. **合规使用**：本工具仅用于管理本机合法授权的多个 Telegram 账号，请遵守 Telegram 服务条款及所在地区的适用法律法规。

## 测试与验收

需要 Windows 环境与 `go.mod` 声明版本的 Go 工具链：

```powershell
go test -count=1 ./...
go test -count=1 -cover ./...
go vet ./...
```

自动化测试全部通过，并不等同于真实桌面上的托盘恢复、前台激活等交互全部正常，请结合 [TESTING.md](TESTING.md) 中列出的手工验收场景逐项确认。

## 项目结构

```text
.
├── cmd/telegram-launcher/          # 程序入口与依赖组装
├── internal/
│   ├── application/                # 业务用例：启动、标记、终止等应用服务
│   ├── domain/                     # 领域模型：实例、进程、启动结果等
│   └── infrastructure/
│       ├── config/                 # 配置读写与原子替换
│       ├── logging/                # 文件日志
│       ├── process/                # Windows 进程枚举与操作
│       ├── scanner/                # 文件系统递归扫描与过滤
│       └── window/                 # Windows 窗口查找、移动与激活
│   └── ui/                         # 主窗口、指定扫描对话框与表格模型
├── assets/app.manifest             # Windows 清单文件（需单独编译为资源）
├── config.example.json             # 配置示例              # 
```

## 延伸阅读

- [config.example.json](config.example.json)：配置文件模板。

## 已知限制

- `auto_refresh_interval` 目前仅用于配置兼容，尚未实现定时自动刷新进程列表。
- 当前复用规则假设"一条 EXE 路径对应一个常用实例"；若手工使用同一 EXE 配合不同工作目录运行多个账号，模型尚不能完整区分。
- 托盘图标恢复、前台窗口激活等依赖真实桌面环境的行为仍需人工验收，不保证对所有 Telegram 版本完全一致。

## 参与贡献

欢迎通过 Issue 反馈使用中遇到的问题、兼容性情况或功能建议，也欢迎提交 Pull Request。提交代码前请运行 `go test -count=1 ./...` 与 `go vet ./...`，并在涉及界面或窗口行为的改动中说明手工验收结果。
