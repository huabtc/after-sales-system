# 退货包裹扫描台 / Returned parcel station

装在 Linux 收货设备上的程序：摄像头扫描快递单号，查退货预报，打印异常件标签，开箱核对并确认收货。用 C++ 和 Qt 编写，通过接口连接售后系统的后端。

*A program for the receiving desk: it reads shipping labels with a camera, looks up the forecast, prints a label for parcels without one, and guides the check of opened boxes. Set `language` to `en` for English.*

## 流程

1. 把快递单对准摄像头。面单上有几个条码时，程序自动挑出快递单号。认不出快递公司的单号会先问一句，再决定是否登记。
2. **有预报**（退货单，或寄来的维修工单）：开箱核对。把机器序列号的条码对准摄像头会自动比对。一致就确认收货；不一致就登记收货异常，等主管在后台处理。
3. **没有预报**：自动编号（如 `EX-000123`）、存入数据库并打印标签，贴到包裹上。所有厂家登录后台都能看到并认领，由仓管确认。
4. **寄错中心**：提示应该转寄到哪个中心。

同一个包裹重复扫描不会重复登记。标签没打印成功时，再扫一次会重新打印。

## 安装

以 Ubuntu 24.04 为例，设备要有桌面环境：

```sh
sudo apt install g++ cmake ninja-build qt6-base-dev qt6-multimedia-dev libzxing-dev \
  gstreamer1.0-plugins-base gstreamer1.0-plugins-good fonts-noto-cjk
cmake -S . -B build -G Ninja && cmake --build build
ctest --test-dir build
cp station.example.json station.json && chmod 600 station.json
./build/aftersales-station
```

在后台“系统设置 → 扫描台”新增一台，把显示的密钥填进 `station.json`。设备丢失时在同一页停用。

用 USB 直连打印机时，运行程序的账号要在 `lp` 组里：`sudo usermod -aG lp 用户名`，然后重新登录。

## 设置

| 字段 | 说明 |
|---|---|
| `server` | 后端地址，必须是 https；只有本机可以用 http |
| `token` | 扫描台密钥，不要提交到代码库 |
| `language` | `zh` 或 `en` |
| `camera` | 摄像头名称的一部分，留空用第一个。填 `images:文件夹` 可以用图片代替摄像头试用 |
| `printer.language` | 打印机指令：`zpl`（斑马及兼容机型）或 `tspl`（TSC 及很多国产机型） |
| `printer.device` / `address` / `queue` | 三选一：USB 设备（`/dev/usb/lp0`）、网络打印机（`192.168.1.50:9100`）、CUPS 队列名。都填时依次优先用队列、网络、USB |
| `printer.width_mm` / `height_mm` / `dpi` | 标签尺寸和打印精度 |

`--window` 用窗口打开，不占满屏幕。`--label 文件.png` 把一张样例标签存成图片，不打印。

## 许可证

本程序是 Apache-2.0。它动态链接 Qt 6（LGPL-3.0）和 ZXing-C++（Apache-2.0）。如果把 Qt 一起打包分发，请遵守 LGPL。
