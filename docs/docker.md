# 用 Docker 在浏览器中使用 pshell

容器内运行 Linux 原生 pshell，浏览器通过 noVNC 查看和操作同一个桌面。适合在自己的服务器上部署一个长期运行的工作台。SSH、SFTP 和远程桌面连接从容器发起。终端、文件选择器和“本地”目录也都在容器内。这里没有多用户隔离，**一个实例只给一个可信用户使用**。

## 直接使用发布镜像

安装 Docker Engine 28 或更高版本。在私密的 Bash 终端运行以下命令，并将显示的随机密码存入密码管理器。Docker 会按宿主机架构选择 AMD64 或 ARM64 镜像。

```bash
export PSHELL_PASSWORD="$(openssl rand -hex 24)"
printf '%s\n' "$PSHELL_PASSWORD"
docker run -d --name pshell --restart unless-stopped \
  --cap-drop ALL --security-opt no-new-privileges \
  -p 127.0.0.1:8090:8090 -v pshell-data:/data \
  -e PSHELL_PASSWORD ghcr.io/aimdotsh/pshell:v0.5.40
unset PSHELL_PASSWORD
```

打开 [本机工作台](http://127.0.0.1:8090/)，用户名为 `pshell`。使用 `docker stop pshell` 和 `docker start pshell` 停止或启动。升级时先备份，再停止并移除旧容器，使用同一卷和新版镜像重新创建。请勿删除数据卷。默认情况下，下面的 Compose 部署会创建另一份带项目前缀的数据卷，选择一种方式即可。

## 从源码构建

在包含此文件的 pshell 源码根目录执行以下命令。需要 Docker Engine 28 或更新版本及 Docker Compose v2.20+。支持 Linux amd64 和 arm64 容器。首次构建需要联网下载基础镜像、固定版本的 Viva、Go 模块和 Debian 软件包。

```bash
export PSHELL_PASSWORD="$(openssl rand -hex 24)"
printf '%s\n' "$PSHELL_PASSWORD"
docker compose up -d --build
docker compose ps
```

在私密终端操作，将显示的随机密码保存在密码管理器中。打开 [本机工作台](http://127.0.0.1:8090/)，用户名为 `pshell`。也可自行设置 16～72 字节、不含控制字符的独立密码。不要复用 SSH 或配置文件密码。Compose 从环境读取密码，Docker 管理员可以查看它。使用完可执行 `unset PSHELL_PASSWORD`，后续管理前需重新导出同一变量。

默认只发布本机回环端口。端口冲突时，先执行 `export PSHELL_PORT=18090`。如在服务器部署，保留回环绑定，在自己电脑上建立隧道并保持连接，再访问本机工作台。

```bash
ssh -N -L 127.0.0.1:8090:127.0.0.1:8090 user@server
```

**不要将 HTTP 入口直接暴露到公网。** 浏览器登录后可以打开容器内的本地终端，并访问该实例保存的资料和所在网络。将容器置于专用网络，不要挂载 Docker 套接字、宿主机主目录或真实的 SSH 密钥目录。反向代理应启用 HTTPS，保留原始 Host（含非默认端口）和 Origin，并支持 WebSocket 升级。

## 数据与升级

- 关闭网页后桌面继续运行。重新访问可回到同一桌面。关闭 pshell 应用会结束容器，默认重启策略会启动新进程。重启不会恢复正在运行的命令。
- 命名卷 `pshell-data` 挂载至 `/data`，应用目录为 `/data/pshell`，运行用户 UID/GID 为 10001。浏览器密码只控制入口。请为配置文件另设密码，保护好卷和备份，容器环境可能使用同卷中的密钥文件。
- 升级前用应用的加密备份功能导出并妥善保存，停止会话，在相同项目目录使用新版源码再次运行 `docker compose up -d --build`。更换浏览器密码后用 `docker compose up -d --force-recreate` 重建。
- `docker compose down` 保留卷。不要加 `-v`，它会删除卷。排查启动问题可用 `docker compose logs --tail 50 pshell`。不要公开包含凭据或连接信息的日志。
- 浏览器只接收桌面画面并发送输入。文件不会自动在浏览器电脑与容器之间同步。中文输入可使用 noVNC 侧栏的剪贴板。macOS 专属功能在 Linux 容器中不可用。

## Browser deployment

Use the first command block with Docker Engine 28+ for the published image. Alternatively build from this checkout using the Compose commands above with Compose v2.20+. The two examples use separate volumes. Save the generated password privately. Open [localhost](http://127.0.0.1:8090/) as `pshell`. The build compiles the native Linux desktop for amd64 or arm64. For remote access use the SSH tunnel above and keep the HTTP listener private.

Each instance shares one desktop, shell and network access. Use one trusted owner per instance. Docker administrators can inspect the password. Keep the named volume at `/data` private, set a separate profile password and back up before upgrades. Run `docker compose down` without `-v` to retain data. Re-export the password and rebuild in the same project directory to upgrade. Active connections end on restart.
