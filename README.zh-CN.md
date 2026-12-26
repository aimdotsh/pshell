<div align="center">
  <p><a href="README.md">English</a> | 简体中文</p>
  <p>
    <img src="assets/readme-hero.svg" width="100%" alt="pshell — GPU 原生 SSH、SFTP、端口转发、远程桌面与多模态 AI 工作台" />
  </p>
</div>

[官网](https://pshell.app/) · [文档](https://pshell.app/zh/docs/) · [下载](https://pshell.app/zh/download/) · [更新日志](https://pshell.app/zh/changelog/) · [Docker](docs/docker.md)

**pshell** 是一款基于 GPU 原生渲染、离线隐私优先的跨平台桌面终端与远程运维工作台（支持 macOS、Windows、Linux）。在一个轻量原生窗口内集成 SSH/Mosh 终端、SFTP 文件管理、端口转发隧道、VNC/RDP 图形远程桌面以及多模态 AI 助手，不依赖 Electron 或内嵌浏览器运行时。

## 核心特性

- **原生终端与加密凭据库**：支持真彩色、字体连字、Kitty 键盘协议、Mosh 漫游重连、跳板机链路编排，主机密码与私钥口令采用 AES-256-GCM 加密并由系统钥匙串保护密钥。
- **SFTP 与可视化端口转发**：同屏 SFTP 双栏传输中心，内置本地、远程、SOCKS5 与 HTTP CONNECT 隧道管理。
- **RDP / VNC 远程桌面增强**：纯 Go 实现的 RDP 与 VNC 客户端，支持 SSH 隧道穿透、动态分辨率跟随、双向剪贴板同步（针对禁用剪贴板通道的受限服务端支持自动回退为键盘扫描码/Unicode 输入），以及实时切换客户端本地 **显示色阶范围**（`0–255` 全色阶、`10–242` 柔和对比、`16–235` 标准视频色阶、`28–218` 高对比度）。
- **AI 助手与远程桌面操控**。内置助手支持终端排障和操作 RDP 或 VNC 桌面（含堡垒机嵌套 `mstsc` 双跳会话输入法防干扰与快捷键防串台）。macOS 版用 Vision、Windows 版用 `Windows.Media.Ocr` 在本机离线识别桌面文字。需要时可批准共享文字或截图。远端免装组件。参见 [OCR 使用说明](https://pshell.app/zh/docs/#desktop-ocr)和[更新日志](https://pshell.app/zh/changelog/)。
- **SSH 会话日志**。按主机开启自动日志。每次连接成功后，终端文本写入本机文件，在“会话日志”中可以打开日志目录。参见 [SSH 日志设置](https://pshell.app/zh/docs/#ssh-logs)。
- **本地保存**。主机配置、凭据和笔记保存在本机。设置中的“备份”可导出或恢复加密备份文件。应用关闭了设置云同步、自动更新和外部词库下载。

## 从源码构建

环境要求：
- Go `1.26+`
- 系统原生编译工具链（macOS 需安装 Xcode Command Line Tools）
- [`viva`](https://github.com/vivaui/viva) 打包工具

```sh
# 克隆 pshell，再检出 CI 固定的 Viva 提交
git clone https://github.com/aimdotsh/pshell.git
cd pshell
bash scripts/bootstrap.sh

# 运行单元测试
go test ./...

# 构建可执行程序
viva build .

# 打包平台原生安装包（如 macOS 下的 pshell.app 与 .dmg 镜像）
viva package --format app,dmg
```

构建带版本号的安装包和核对校验清单，见[发布指南](docs/release.md)。

## 导入会话

在左侧「主机」栏点击 **导入**，即可在纯本地离线环境下直接解析并迁移来自 OpenSSH (`~/.ssh/config`)、Xshell、SecureCRT、FinalShell、Termius、Royal TSX、WindTerm、Tabby、MobaXterm、Devolutions Remote Desktop Manager JSON 导出（仅 SSH Shell 与 RDP 会话）或标准 `.rdp` 配置文件的主机连接配置。

## 免责声明

本项目依据 Apache License 2.0 按 **“原样（AS IS）”** 提供，不附带任何明示或暗示担保。启用 AI 助手及远程桌面视觉自动化操作（Computer Use）时，请妥善配置风险审批范围，自动化鼠键指令将直接作用于目标远程会话。

## 开源协议与致谢

pshell 基于 [Apache License, Version 2.0](LICENSE) 开源发布：

- 本项目衍生自开源项目 [t8y2/motty](https://github.com/t8y2/motty)（Apache License 2.0），未使用原项目的名称与商标图标。
- 基于 GPU 原生桌面框架 [Viva](https://github.com/vivaui/viva)（Apache License 2.0）构建。
- `internal/rdpcore/` 修改自 [gopher-rdp](https://github.com/bouncyball-git/gopher-rdp)（MIT License）。
- 完整版权声明与第三方组件许可详见 [NOTICE](NOTICE) 与 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
