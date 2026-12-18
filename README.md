# NetSplit — Windows 11 双网智能分流桌面端 (`NetSplit.exe`)

纯 Go (`CGO_ENABLED=0`) + 按需 Edge WebView2 UI + 原生 Win32 系统托盘打造的单文件双网智能分流助手。
关掉主界面自动释放 WebView2 内存，后台纯 Go 守护进程常驻仅约 30 MB 内存、零驱动、零管理员权限。

---

## 一、快速使用

1. 前往 [GitHub Releases](https://github.com/yang12993/netsplit-desktop/releases) 下载 `NetSplit-Portable-win64.zip` 解压，或直接运行 `NetSplit.exe`：
   - 自动在 `127.0.0.1:17890` 开启双出口智能分流代理（支持 HTTP/HTTPS 与 SOCKS5）；
   - 右下角系统托盘显示状态图标（绿=正常运行，橙=等待外网连接，灰=代理已停）；
   - 点窗口右上角 `×` 缩入托盘（自动释放 WebView2 内存），左键单击托盘随时秒开主界面，右键可一键切 Wi-Fi / 启停代理 / 启动软件 / 退出。
2. 配置文件 `config.json` 与 `NetSplit.exe` 同级存放，请在界面「总览控制」中将热点 SSID 与公司 Wi-Fi / 有线网卡名改为你自己的环境。

---

## 二、支持 3 种物理连接场景

在「总览控制 → 外网 VPN 出口」中可一键切换：
1. **Wi-Fi 热点**：`电脑网线(公司) + 手机 Wi-Fi 热点`（自带 8 秒 `WLAN` 断连自动重连看门狗）。
2. **USB 共享网卡**：`电脑网线或公司 Wi-Fi + 手机 USB 网络共享(RNDIS)`（支持自动识别 RNDIS 并实时检测网卡 Metric 冲突提示）。
3. **上游代理端口**：`电脑网线或公司 Wi-Fi + adb forward / 手机局域网代理端口`（支持 HTTP `CONNECT` / SOCKS5 级联转发，零 Metric 冲突）。

---

## 三、开发、测试、打包与分享

### 1. 环境准备
需要 **Go 1.24+**（纯 Go `CGO_ENABLED=0` 编译，无需 GCC/MSVC；Windows 11 已自带 Edge WebView2 Runtime）。

### 2. 本地调试与测试
```powershell
$env:CGO_ENABLED = "0"
go vet ./...
go test -v ./...
go run ./cmd/netsplit --config .\config.json
```

### 3. 一键打包
```powershell
# 常规编译打包到 dist\NetSplit.exe（若运行中则加 -RestartRunning 自动热重启）
powershell -NoProfile -ExecutionPolicy Bypass -File .\build.ps1 -RestartRunning

# 生成脱敏便携压缩包 dist\NetSplit-Portable-win64.zip
powershell -NoProfile -ExecutionPolicy Bypass -File .\build.ps1 -PackageShare
```
