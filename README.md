# Aether NAS

在 Windows 上自托管个人私有云。React 工作台与原生 Android 客户端共用 Go API、SQLite 索引和可恢复分块协议。

![Aether NAS 工作台](docs/overview.png)

## 在本机打开

将 Windows 便携包解压到可写目录，或按下节从源码构建。在解压目录或项目根目录运行以下命令，启动器会打开本机工作台。

```powershell
.\scripts\Open-Aether.ps1
```

首次启动时，在本机终端设置管理员用户名和密码，再用该账号登录网页或安卓。用户名留空会使用 `admin`。已有安装直接使用原账号。可在「设置 → 修改密码」更新密码，当前设备保持登录，其他设备需用新密码登录。登录后在「存储空间 → 添加目录」中输入本机绝对路径。新安装的托管列表为空。[打开本机工作台](http://127.0.0.1:8787/)

无人值守安装可以在首次启动进程的环境中提供 `AETHER_INITIAL_USERNAME` 和 `AETHER_INITIAL_PASSWORD`。已有账号时会忽略这些值。

服务默认监听回环地址。项目的 `.aether` 保存密码哈希、会话、目录授权、传输记录、归档日志和搜索数据库。每个托管目录下的 `Aether` 保存属于它的上传文件和工作数据。备份时请同时保存服务端状态和托管目录，并限制状态目录的 Windows 访问权限。

## 构建与开发

准备 Node.js 22.12+ 和 Go 1.25+。本机项目也会识别 `.tools/go` 下的便携 Go 工具链。

```powershell
npm ci
npm run build
npm start
```

开发模式运行 `npm run dev`。Vite 使用 5173 端口，将 API 和 WebSocket 转发到 8787。已有服务在 8787 上运行时，使用 `npm run dev:web` 启动前端即可。

构建产物为 `dist/aether-nas.exe` 和 `web/dist`。在 Windows 上运行 `.\scripts\Package-Windows.ps1` 可以将运行所需文件打成便携包。

## 文件、归档与恢复

以 `D:\projects` 为例，添加后会形成以下结构。

```text
projects/
├── 原有文件和子目录
└── Aether/
    ├── Data/             上传归档，含 Images、Videos、Documents、Audio、Archives、Code、Other
    ├── Uploads/          正在传输的分块
    ├── Cache/            文件夹容量统计和缩略图
    ├── Trash/            此目录的回收站文件
    └── workspace.json    重新托管时识别该目录
```

在网页「文件管理」打开某个托管目录后，上传会使用该目录的归档。从网页概览或上传页发起时，有多个目标就选择一个。Android 的「概览」和「传输」页默认使用第一个可写目录，点「上传到」可以切换并记住目标。在「文件库」浏览某个托管目录时，上传写入该目录的归档。照片自动备份记住启用时的目标。任务在暂停、刷新和续传后仍写入原来的归档。

取消托管后，原文件和整个 `Aether` 文件夹都保留在磁盘上。重新添加同一目录即可继续使用。升级时，含文件或上传记录的旧版独立 Data 仍可访问。空的旧版默认 Data 会从托管列表移除。

- 在「存储空间」授权目录或外接磁盘后，可以立即浏览。打开哪一层，Aether 就读取哪一层的目录条目。筛选框按当前目录的名称过滤。后台只读取文件系统记录的长度，按文件夹缓存合计大小和文件数。变动时重新汇总受影响的目录，定期校准。重启后可以继续展示已缓存的大小。
- 托管目录中的普通文件按路径直接访问。浏览和容量统计均不计算文件哈希，也不为这些文件生成 AI 索引。在 Data 内保存的文件继续支持归档、分块校验与可选的图片搜索。
- **只有上传完成操作会进行自动归档。** 客户端先提交带 SHA-256 的分块。服务端重新校验分块、生成完整文件哈希，再将成品发布到 Data。已有 SSD 文件和资源管理器复制进来的文件保留原路径。
- 分类结合文件内容、MIME 和扩展名。设置中可以开启年月子目录，或选择同名时重命名、跳过、等待处理。
- 「自动归档」保留上传记录。撤销操作将该文件移入 `Data/Inbox`。浏览器中删除文件需要确认，可从回收站恢复到原位置。文件详情可以查看同目录、同原名并保留下来的上传版本。
- 「文件管理」支持目录面包屑、列表与网格、搜索、多选、右键操作、拖放上传及浏览器支持的拖出下载。照片可缩放并查看 EXIF，音视频支持预览，视频通过 HTTP Range 播放。
- 本次 Windows 便携包自带 ImageMagick，照片缩略图会按照 EXIF 方向校正。源码构建可使用 PATH 中的 `magick`，或把官方 Windows 便携版解压至 `.tools/imagemagick` 后重新打包。基础图片格式另有 Go 解码器。安装可从 PATH 调用的 FFmpeg 后可生成视频封面。[ImageMagick 下载](https://imagemagick.org/download/)

## 传输协议

初始配置为 3 个文件同时传输、每文件 4 个分块、8 条总连接、8 MiB 分块。Web 在 IndexedDB 保存任务、可用的源文件和下载分块。浏览器可用空间不足时，重新打开后会提示重选源文件。已完成任务可清理以释放浏览器空间。

服务端合并前验证每块的长度和校验值，接受可选的整文件预期 SHA-256。提交完成可重试，归档发布记录在进程重启后可恢复。服务端根据吞吐、同步写入耗时、失败率和 CPU 使用情况调整接纳的并发数，繁忙时返回 `429` 和重试时间。客户端通过限流、退避与单块重传继续。

下载使用稳定文件 ID、ETag 和 `Range`。两个客户端均在本地调度多文件及分块下载，并在已知文件哈希时核验最终结果。各设备共用服务端文件索引。下载分块与目标保存位置属于发起任务的设备。

## Android 与 Tailscale

调试安装包位于 `android/app/build/outputs/apk/debug/app-debug.apk`。从源码构建需要 JDK 17、Android SDK 35 与 Build Tools 35.0.0。

```powershell
cd android
.\gradlew.bat :app:assembleDebug
```

让服务器与手机加入同一 tailnet，并在网页「存储空间」添加手机可以上传到的托管目录。下方示例从本机 Tailscale CLI 获取监听地址。

```powershell
$tailIP = (& tailscale ip -4 | Select-Object -First 1).Trim()
.\dist\aether-nas.exe -listen "$($tailIP):8787" -home .aether -web web/dist
```

网页在「传输管理 → 网络测速」、Android 在「传输 → 测速」测量 NAS 到当前设备的下载速度。单连接和四并发每轮分别读取 6 MiB，合计约 13 MB，同时显示 Mbps 和 MB/s。可随时取消。

在 Android「设置」输入服务端地址、用户名和密码，点「登录」。点「相册上传」直接选择照片或视频，点「文件上传」进入系统文件选择器，两种入口都支持多选。也可以在手机相册或文件管理器里点「分享 → Aether NAS」，选择上传目标后确认。WorkManager 保存后台任务并在网络恢复后继续传输。Android 10 及以上自动将下载保存到系统「下载 / Aether」，Android 8–9 使用应用专属下载目录。可在「传输 → 下载」打开完成的文件。同名下载分别保留，移除完成任务后仍可使用已保存的文件。开启照片自动备份时单独选择一次要备份的目录。

ColorOS 设置页提供电池优化与通知状态，并尝试打开厂商的自启动、后台运行入口。系统入口随设备版本变化，应用详情页可作为备用入口。

## 本地与远程图片搜索

**启用 AI 后，会索引各个已托管归档内的图片。** 服务端在入队、读取图片、写入向量和返回搜索结果时检查文件范围与状态。Data 内其他子目录的真实图片也能索引。文件移出后通过增量索引清除关联向量。

本地适配器支持 Transformers 的 CLIP、Chinese-CLIP 和 SigLIP 接口，可选择 CPU 或 CUDA。模型和依赖位于本机。准备好 CLIP ViT-B/32 权重和 Python 环境后，可运行以下命令启动模型服务。

```powershell
.\scripts\Start-LocalModel.ps1
```

在 Web「设置」启用 AI 索引，选择本地模式，地址填写 `http://127.0.0.1:8790/embed`，测试模型的向量维度为 512。更换模型后应使用与权重一致的维度和模型名称，然后重建索引。可在「AI 搜索」暂停、恢复、重建索引，或从照片预览搜索相似图片。

从源码建立其他本地环境时，安装 `models/requirements.txt`，下载兼容权重到本机，再运行 `python models/provider.py --model <权重目录> --device cpu`。模型服务仅绑定回环地址。打包的 Windows 发行文件不包含模型权重。

远程模式支持自定义 HTTPS Endpoint、密钥、模型名、维度、超时及重试。启用前须确认将 Data 内图片发送至所选第三方。请求为 `{"model":"…","image":"<base64>"}` 或 `{"model":"…","text":"…"}`，响应支持 `{"embedding":[…]}` 或 `{"data":[{"embedding":[…]}]}`。密钥保存在服务端。向量保存在 SQLite 中，通过注册的余弦相似度函数执行精确检索。

## 验证

```powershell
npm test
npm run build
npm run test:web
```

Web 验收脚本创建独立的临时服务和 Data，结束后清理。默认使用本机 Chrome 或 Edge，可通过 `AETHER_CHROME` 指定 Chromium。Android 仪器测试位于 `android/app/src/androidTest`，需要运行中的测试用服务端、模拟器或测试设备，并通过 instrumentation 参数 `server`、`username`、`password` 指定临时服务及账号。

本次交付遵循 V1 单用户决策。多账户与分用户权限隔离保留为后续阶段。实测项目和硬件验收范围见[验收记录](docs/verification.md)。接口细节见 [OpenAPI 规范](shared/openapi/aether.json)，设计参考与图片生成提示见[视觉说明](docs/visuals.md)。
