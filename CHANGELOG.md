# 功能变更记录

## 当前版本

`sdk` 是一个面向 Java、Maven、Maven mvnd、Gradle、Rust、Go 和 Node.js 的开发工具版本管理命令行程序。

## 0.2.3

- `sdk exec` 用当前项目环境运行命令；钉住但未安装的版本不再让整个环境刷新失败。
- shell 初始化优先使用 `PATH` 中的 `sdk`，并支持 fish。
- `sdk install` / `sdk update` 增加 `--default`、`--no-default` 和 `--pre`；`sdk update --prune` 删除旧的托管版本。
- `sdk list`、`sdk current`、`sdk doctor`、`sdk project status` 支持 `--json`。`sdk list` 显示安装目录大小。
- `java 21`、`node 22`、`go 1.26` 这类版本线会解析到该线上最新稳定版。Rust 远程列表包含 stable、beta、nightly。
- `sdk project import` 读取 SDKMAN、nvm、Go toolchain、Gradle Wrapper 和 Maven Wrapper。父子目录的 `.sdk-version` 会合并，`.sdk-version.local` 提供本地覆盖。
- `sdk project lock` 把官方校验和写入项目文件，安装时校验不一致会失败。
- `$SDK_HOME/config.json` 可配置 Go、Node.js、Maven、Gradle、mvnd 和 GitHub 下载镜像。
- Java 增加 Corretto、GraalVM、Liberica、Microsoft Build 和 Semeru。
- MCP 增加 `sdk_install`、`sdk_set_default`、`sdk_uninstall` 和 `sdk_update`，修改操作需要 `confirm: true`。
- 增加 `sdk completion`、`sdk prune` 和 `sdk prompt`。

## 0.2.4

- 在终端中安装或更新时显示带动画的下载进度和校验状态；输出被重定向时仍使用单行文本。

## 未发布

- 下载中断后保留未完成归档；下次安装或更新通过 HTTP Range 从已下载位置续传，完成后仍校验官方 checksum。
- 新增 `sdk project install`，按最近的 `.sdk-version` 安装缺少的工具版本且不修改全局默认。
- 新增 `sdk clean`，清理未完成的工具下载文件。
- 新增 `sdk project status`，检查项目固定版本是否已安装且可运行。
- 支持在 `.sdk-version` 中维护项目环境变量，并通过 shell 集成在设置后、进入项目和离开项目时自动应用或清理。
- 新增 Bash shell 初始化支持：`sdk setup bash`。
- 新增 Windows PowerShell 初始化和环境输出支持，默认切换不再依赖 Windows 目录软链接权限。
- `sdk doctor` 检查所有已登记版本的主程序，不再只检查当前默认版本。
- `sdk remote <tool> --refresh` 强制刷新远程版本列表缓存。
- Windows 默认版本解析不依赖当前版本符号链接，并在 README 标出 shell 与系统支持边界。
- 安装完成后验证工具主执行文件存在且可运行，避免登记无效安装。
- 远程版本列表缓存一小时；网络不可用时回退到已有缓存。
- 新增 `sdk project unset <tool>`，移除当前目录 `.sdk-version` 中指定工具的版本。
- 新增 `sdk project remove`，删除当前目录或最近父目录中的 `.sdk-version` 文件。
- 修复 Adoptium Java 资产接口改为 `binaries[]` 后无法读取下载链接和 checksum 的问题。
- 新增 `sdk mcp serve`，通过官方 Go MCP SDK 以 stdio 提供只读工具和资源。
- MCP 工具、参数、资源和错误提示增加中英文描述，中文 AI 客户端可以直接理解工具用途。
- 新增独立的 `mvnd` 工具，支持 Maven mvnd 的远程版本查询、安装、切换、卸载、更新和项目版本管理。
- 新增独立的 `gradle` 工具，支持 Gradle 官方稳定版本的查询、安装、切换、卸载、更新和项目版本管理。
- 新增 Rust 的 `rustup` 后端：支持自动安装 rustup、安装/切换/卸载 toolchain，以及 `sdk rustup ...` 命令透传。
- 新增 `sdk uninstall rustup`，可删除 rustup、Rust toolchain 及 SDK 中的 Rust 登记。
- Java 支持 Eclipse Temurin（`26.0.2-tem`）和 Azul Zulu（`26.0.2-zulu`）；`fx` 不作为发行版后缀的一部分，不带版本号或不带发行版后缀时默认使用 Temurin。
- 抽取共享只读服务层，供 CLI 与 MCP 查询已安装版本、当前版本、远程版本、路径、项目版本、doctor 和更新检查。
- 新增 MCP 服务协议测试和共享服务测试。

## 已实现功能

### 工具与版本查询

- 支持 Java、Maven、Maven mvnd、Gradle、Rust、Go、Node.js 七种工具。
- `sdk remote <tool>` / `sdk available <tool>`：从官方源列出可用正式版本。
- 自动过滤 Alpha、Beta、RC、Milestone、Snapshot、EA 等预发布版本。
- Java 显示每个功能版本线的最新正式发行版，例如 `25.0.4-tem` 和 `25.0.4.fx-zulu`。
- Java、Node.js 的 LTS 版本附加 `LTS` 标识。
- Java 列表按远程平台资产判断可用性；没有当前平台正式包的版本不会显示。

### 安装与版本切换

- `sdk install <tool> [version]`：下载、解压并安装指定版本。
- 未指定版本时，Java 和 Node.js 优先安装最新 LTS；Maven 和 Go 安装最新正式版本。
- `sdk install <tool> <version> --path <directory>`：登记已有的本地安装目录。
- `sdk default <tool> <version>` / `sdk use <tool> <version>`：设置默认版本。
- `sdk current [tool]`：显示全部已下载工具的当前版本，或显示单个工具的当前版本。
- `sdk list [tool]`：查看已管理版本并标记默认版本。
- `sdk uninstall <tool> <version>`：卸载版本；如果卸载的是默认版本，同时清除默认设置和 `current` 链接。
- Java 在 macOS 上安装后会规整目录，使版本目录本身就是 `JAVA_HOME`，例如 `~/.sdk/tools/java/25.0.4/bin/java`。
- 下载完成后强制校验官方摘要：Java、Go、Node.js 使用 SHA-256；Maven 使用 SHA-512。校验失败的包不会解压或安装。

### 环境变量与 Shell 集成

- 每个工具都有 `~/.sdk/tools/<tool>/current` 软链接，指向当前默认版本。
- `sdk env` 输出 `JAVA_HOME`、`MAVEN_HOME`、`M2_HOME`、`GOROOT`、`NODE_HOME` 和对应的 `PATH`。
- `sdk doctor`：检查安装目录、`current` 软链接、当前二进制及环境变量配置。
- `sdk path <tool>`：输出当前工具目录；`sdk which <tool>`：输出当前工具实际二进制路径。
- 项目级 `.sdk-version`：`sdk project init` 根据全局默认版本创建文件，`sdk project set <tool> <version>` 设置项目版本，`sdk env --project` 使用最近项目文件覆盖全局版本；zsh 初始化后切换目录会自动刷新环境。
- `sdk setup zsh` 会在 `$SDK_HOME/init.zsh` 创建 Shell 函数和目录切换钩子，并以幂等方式在 `~/.zshrc` 中引入该脚本。
- 初始化后的 `sdk()` shell 函数会在 `default`、`use`、`install`、`update` 成功后自动刷新当前终端的环境变量，无需手动 `source ~/.zshrc`。

### 更新与下载可靠性

- `sdk update [tool]`：更新全部已管理工具，或仅更新指定工具。
- `sdk update [tool] --check`：仅检查可用更新，不下载、不切换版本或删除旧版本。
- `sdk update nodejs`：升级后自动迁移旧默认 Node.js 中第三方 `npm -g` 包到新版本；跳过 npm 与 corepack 自带组件。
- `sdk update maven`：迁移旧 Maven 版本中的 `conf/settings.xml` 和 `conf/toolchains.xml`，并保留新版本默认配置备份。
- Go 的 `go env -w` 配置位于用户目录，本来就是跨 Go 版本共享；Java 新版本的 `cacerts` 不会被旧文件覆盖。
- `sdk env` 会将 `GOBIN` 或 `GOPATH/bin` 加入 PATH，确保 `go install` 安装的命令行工具可以直接执行。
- 更新后会询问是否将新版本设为默认版本。
- 更新后会询问是否删除旧的 SDK 管理版本；手工通过 `--path` 登记的目录不会删除，当前默认版本也不会删除。
- 下载过程显示进度，包括百分比、已下载大小和总大小。
- 下载遇到临时网络错误、408、429、5xx 或中断时，自动进行最多 3 次指数退避重试。
- TAR 解压会安全保留归档内的相对软链接，确保 Node.js 安装同时包含 `npm`、`npx` 和 `corepack`。

### SDK 自身更新

- `sdk selfupdate [version]`：从 GitHub Release 下载当前系统匹配的 SDK 发布包，并原子替换自身二进制。
- 不传版本时更新到最新 Release；传入版本时更新到指定 Release。
- 通过 Homebrew 安装时应使用 `brew upgrade sdk`，而不是自身更新。

### 发布打包

- `scripts/package-release.sh <version>`：构建 macOS、Linux、Windows 的预编译发布包和 SHA-256 清单。
- 预编译包可直接上传 GitHub Release，供 `sdk selfupdate` 和 Homebrew Formula 下载，无需在用户电脑上编译 Go。

## 存储位置

默认根目录为 `~/.sdk`，可通过 `SDK_HOME` 环境变量覆盖。

```text
~/.sdk/
├── state.json
└── tools/
    ├── java/<version>/
    ├── maven/<version>/
    ├── mvnd/<version>/
    ├── gradle/<version>/
    ├── rust/<version>/  # 记录 rustup toolchain 路径
    ├── go/<version>/
    └── nodejs/<version>/
```

## 后续建议

- Windows CMD 的 shell 集成。
- 通过 MCP 迁移 Node.js 全局包和 Maven 配置。
- 在 `PATH` 中放置 shim，使未加载 shell 钩子的进程也能解析项目版本。
