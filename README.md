# 售后服务系统 / After-sales service system

给有多个维修中心、维修多个厂家产品的公司使用。后端是 Go，管理后台是 Vue 3，数据库是 PostgreSQL。

*A service system for companies that run several repair centers and repair products of several makers. Go server, Vue 3 admin site, PostgreSQL. The admin site is in Chinese and English.*

## 已完成

- 登录、首次登录改密码、连续输错后锁定
- 组织架构：层级不限，可以移动；权限向下生效
- 账号和角色：公司人员按组织范围授权；厂家账号分“只查询”和“查询和新增退货”
- 厂家隔离：厂家只能看到自己产品的记录，看不到客户资料和报价，由后端和数据库行级权限共同保证
- 工单：上门和邮寄两种流程，自动判断保修，派单、报价、维修、质检、寄回；质检人不能是维修人
- 故障和维修记录、维修前后照片，自动去掉照片里的定位信息
- 退货单：提交、审批、寄出、收货，可以直接建立维修工单
- 维修案例库：完工后自动生成，审核通过才标为可用于训练
- 配件和耗料：一个配件可适用多个产品，各中心和仓库分别计数，低于最低库存时提醒
- 库存变动：入库、工单领料和退料、耗料领用、盘点。每次变动都有记录，不能直接改数字；盘点差异要由其他人审核
- 拆除配件：每换一个配件都要登记旧件，交回中心、客户留下或没有旧件，没登记不能送检。仓管决定修复再用、退供应商或报废，翻新件单独计数
- 报废：库存配件、旧件和客户产品都可以申请，附照片和损失金额，由其他人审批后才扣减库存，最后登记处置方式。目前只有一级审批
- Excel 导入：配件资料、期初库存、客户和机器。先检查再写入，有一行出错就全部不写入
- 两步验证：公司人员登录要用密码加验证器 app 的验证码，厂家账号可自行开启；丢了手机可用备用码，或由上级重置
- 数据看板
- 手机 app（Flutter，给维修人员）：查看自己的工单、打电话和导航、填写维修记录、拍照、领料、登记旧件、报价和送检。网页版用手机浏览器打开 `/app/`，另有安卓测试版

## 还没做

报废分级审批和损失统计、工具、中心之间调拨、考勤、出差、报销、手机 app 的离线使用、消息推送、扫码、客户签字和到店打卡、应用商店发布、物流追踪、包年套餐、账单、收款、厂家对账单。

## 在本机运行

需要 Go 1.27、Node.js 24、PostgreSQL 16（或用 Docker 运行 `docker compose up -d db`）。

```sh
# 1. 编译管理后台
cd web && npm ci && npm run build

# 2. 准备配置文件，填入数据库地址和用 openssl rand -base64 32 生成的 secret_key
cd ../server && cp config.example.json config.json

# 3. 建立总部和第一个管理员，屏幕上会显示一次临时密码
go run ./cmd/server init

# 4. 启动，然后打开 http://localhost:8080
go run ./cmd/server
```

用 `compose.yaml` 里的数据库时，`database_url` 填 `postgres://dev:dev@localhost:5432/aftersales`。

第一次使用请按这个顺序设置：组织架构，厂家，产品，故障代码，账号，配件资料，期初库存，然后新建工单。配件、库存和老客户可以在“Excel 导入”里下载模板批量导入。

开发界面时，在 `web` 目录另开 `npm run dev`，它会把 `/api` 转到 8080 端口。

最高管理员丢了手机和备用码时，在服务器上运行 `go run ./cmd/server reset-two-step 登录名`。

## 手机 app

代码在 `app` 目录，需要 Flutter 3.50。

- 网页版：在 `app` 目录运行 `tool/build_web.sh`，再启动后端，用手机打开 `https://你的地址/app/`。所需字体由自己的服务器提供，不依赖谷歌的服务器。
- 安卓测试版：每次推送代码，GitHub 会自动编译，在 Actions 的运行结果里下载 `android-test-app`。首次打开时填写服务器地址，必须是 https。测试版没有固定签名，更新前要先卸载旧版。
- iPhone：安装版需要苹果开发者账号和 Mac 编译，目前请用网页版。
- 登录有效期：浏览器 12 小时，安装的 app 30 天。停用账号、重设密码或重置两步验证后立即失效。

界面文字和管理后台共用一份，改完 `web/src/locales` 后要复制到 `app/assets/texts`，否则测试不通过。

## 配置和密钥

| 字段 | 说明 |
|---|---|
| `database_url` | 数据库地址，含密码。该数据库用户要有 `CREATEROLE` 权限，首次启动时会建立一个受限角色 `aftersales_app`。正式环境请在地址里加 `sslmode=verify-full` |
| `secret_key` | 加密两步验证密钥用的随机密钥，用 `openssl rand -base64 32` 生成。请另外妥善备份：丢失或更换后，所有人都要重置并重新绑定验证器 |
| `require_two_step` | 公司人员是否必须开启两步验证，正式环境保持 `true`；本机调试可改为 `false` |
| `addr` | 监听地址 |
| `file_dir` | 照片原件的保存位置，要和数据库一起备份 |
| `web_dir` | 编译好的管理后台，留空则只提供接口 |
| `app_dir` | 编译好的手机网页版，留空则不提供 `/app/` |
| `cookie_secure` | 正式环境保持 `true` 并使用 HTTPS；本机用 HTTP 且无法登录时改为 `false` |

`config.json` 已被 `.gitignore` 排除，不要提交。仓库里只放 `config.example.json`。客户资料、价格等业务数据只存在数据库里，不要写进代码、测试或截图。

## 测试

```sh
cd server && TEST_DATABASE_URL='postgres://dev:dev@localhost:5432/aftersales' go test ./...
cd web && npm test
```

后端测试会自己建立临时数据库，用完删除。没有设置 `TEST_DATABASE_URL` 时会跳过需要数据库的测试。

## 许可证

[Apache-2.0](LICENSE)
