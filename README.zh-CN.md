# ThingsPanel 三菱 MC / SLMP 连接器

本连接器通过 TCP 连接 PLC，支持 MC 1E（二进制 00/01）及 MC/SLMP 3E/4E（二进制 0401）批量读取命令。它只读取连续的 D 字软元件和 M 位软元件，不写 PLC、不扫描地址，也不尝试自动发现 PLC。设备发现结果来自接入点里声明的读取组，因此不会在用户选设备时产生 PLC 读操作。

## 配置

`sample-config.json` 是接入点配置示例。将 `host` 改为 PLC 地址，并按 PLC 工程配置 TCP 端口、网络号、PC 号、目标模块 I/O 号及站号。默认端口为 5000。每个 `groups` 项声明一个连续读取组。软元件地址按十进制填写。D 组值按无符号 16 位整数上报，M 组每个点按布尔值上报。每组最多 960 点。选择 `frame` 为 `1E`、`3E` 或 `4E`；未配置时保持原来的 3E 格式。1E 每组 D 最多 64 字、M 最多 256 位；仅 PC 号参与路由，network/io/station 保持默认值。4E 逐个发送请求并校验响应序列号。

`source_id` 由平台运行时加入连接器配置，应对同一接入点保持固定，并在不同接入点之间使用不同值。稳定的远端设备 ID 根据组名、类型、起始地址和点数生成。修改其中任一项会形成新的组 ID。

## 本地运行

在本目录执行以下命令进行检查和编译。

```sh
GOMAXPROCS=1 go test -p 1 ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/mc-slmp-connector .
```

集成测试在本机 loopback 上启动临时 TCP 服务端，读取连接器发出的实际 1E/3E/4E 请求，并返回离线响应样本。测试会覆盖 Discover、D/M Collect、帧字段、非法配置和 PLC 错误结束码，不需要 PLC 或网络访问。

启动完整 SDK 运行时需要先提供 SDK 所需的 ThingsPanel 环境变量，最小方式如下。

```sh
CONNECTOR_SERVICE_IDENTIFIER=mc-slmp \
CONNECTOR_INSTANCE_ID=mc-slmp-local \
go run .
```

此命令启动 ThingsPanel HTTP 回调服务。实际采集需要平台绑定流程为设备提供 MQTT token，运行时按已绑定的接入点每 10 秒采集一次并向平台 MQTT 上报。PLC 连接参数在平台接入点表单填写，不从命令行传入。

## 协议和依赖

- Mitsubishi Electric [SLMP Reference Manual SH-080956ENG](https://www.mitsubishielectric.com/dl/fa/document/manual/plc/sh080956eng/sh080956engl.pdf)，使用 3E binary frame、0401 Device Read (Batch)、D 的 00/A8 与 M 的 00/90 设备码。M 位数据以每字节两个 0/1 nibble 解码（首位在高半字节）。
- Mitsubishi Electric [MELSEC Communication Protocol Reference Manual SH-080008](https://dl.mitsubishielectric.com/dl/fa/document/manual/plc/sh080008/sh080008ab.pdf)，第 18 章 1E 帧（00、01 命令及地址编码）、第 5 章 4E 帧。1E/4E 使用相同的高半字节优先位数据顺序；原 3E 实现的位顺序也依据手册修正，升级后应核对 M 点位。
- Mitsubishi Electric [MELSEC iQ-F SLMP 用户手册](https://www.mitsubishielectric.com/dl/fa/document/manual/plcf/jy997d56001/jy997d56001k.pdf)，用于核对 3E 帧命令和兼容性上下文。
- 驱动协议层只依赖 Go 标准库。运行时直接依赖 `github.com/thingspanel/device-connector-sdk-go v1.1.0` 和 `github.com/eclipse/paho.mqtt.golang v1.5.0`。Paho 模块包含 EPL-2.0 LICENSE。SDK v1.1.0 下载模块目录未包含 LICENSE 文件，因此此处无法从已锁定模块确认其许可，发布前应向 SDK 上游确认。
- 具体 PLC 型号、固件、通信参数和软元件地址范围由设备手册及 PLC 工程决定。实现没有在真实 PLC 或外部设备上验证，当前测试证明本地报文编码和解析行为。

## 已知范围

当前仅提供 TCP、1E/3E/4E 二进制批量读取、连续 D/M 组。没有 ASCII、UDP、随机/非连续读取、写入、浮点/32 位转换、位读写其他软元件、密码握手或自动型号探测。由于 MC/SLMP 的可用地址与参数因 PLC 型号和配置而异，投产前需用目标设备手册及只读现场验证确认兼容性。

## Source and validation scope

This is an independent source repository. It includes implementation code and development test fixtures; it does not include platform acceptance records, device/tenant data, deployed services, release binaries or signed installation artifacts. Hardware, production platform and container deployment acceptance are not claimed. See [source provenance](PROVENANCE.md).

## License

The ThingsPanel-owned code and build files explicitly listed in [LICENSE_SCOPE.json](LICENSE_SCOPE.json) use [Apache-2.0](LICENSE). Third-party libraries, schemas, models, generated bindings and their copyright/NOTICE files retain their original licenses; see [LICENSE_SCOPE.md](LICENSE_SCOPE.md) and third_party/. No third-party ownership is inferred from repository hosting.

The maintainers have confirmed that the ThingsPanel SDK is their own component and have selected Apache-2.0 for it; the SDK licensing commit is maintained separately. The pinned v1.1.0 module archive did not contain a LICENSE file. This repository does not rewrite that tag/archive or claim the historic archive contained a file it did not contain. See the [official SDK repository](https://github.com/ThingsPanel/device-connector-sdk-go). Paid support or hosted services do not change the source license.
