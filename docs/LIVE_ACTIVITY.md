# Live Activity（锁屏实时活动 / 灵动岛）推送

本 fork 在原生 Bark 推送之外新增了 iOS **Live Activity** 推送能力：服务端保存设备的
push-to-start token 与 activity update token，并通过 APNs 的 `liveactivity` 推送类型
启动 / 更新 / 结束 Live Activity。App 端（`Finb/Bark` fork）内置 4 种样式：
`progress`、`timer`、`text`、`countdown`。

> 所有接口都只作用于本地 fork，不会影响线上 `bark.ch3n4y.com`。

## 1. 新增接口一览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/register/live` | 上报 push-to-start token 和/或 activity update token |
| POST | `/live/start` | 启动一个 Live Activity（APNs `event=start`，iOS 17.2+ push-to-start） |
| POST | `/live/update` | 更新 Live Activity 内容（APNs `event=update`） |
| POST | `/live/end` | 结束 Live Activity（APNs `event=end`） |

实现位置：

- 路由与业务：`live.go`
- APNs payload / 请求头：`apns/live_activity.go`
- token 存储：`database/database.go`、`database/bbolt.go`、`database/mysql.go`、`database/membase.go`、`database/envbase.go`
- 测试：`live_test.go`、`apns/live_activity_test.go`、`database/live_token_test.go`

## 2. APNs 配置

### 2.1 需要准备的东西

1. **Bundle ID**：主 App 的 Bundle ID（上游默认 `me.fin.bark`，自建需换成自己的，例如 `com.example.bark`）。
2. **APNs Auth Key（.p8 文件）**：Apple Developer → Certificates, Identifiers & Profiles → Keys → 新建一个 Key，勾选 **Apple Push Notifications service (APNs)**，下载得到 `AuthKey_<KEYID>.p8`（只能下载一次）。
3. **Key ID**：即 `AuthKey_<KEYID>.p8` 文件名里的 `<KEYID>`。
4. **Team ID**：Apple Developer → Membership details 里的 Team ID。

### 2.2 在 bark-server 里配置

bark-server 上游把 Finb 的 APNs 凭据写死在代码常量里，自建使用自己的 App 时必须替换：

| 配置项 | 位置 | 默认值 | 说明 |
| --- | --- | --- | --- |
| APNs 私钥 (.p8) | `apns/apns_certs.go` 里的 `apnsPrivateKey` 常量 | Finb 的 Bark 私钥 | 把整个 PEM 文本（`-----BEGIN PRIVATE KEY-----` … `-----END PRIVATE KEY-----`）替换成你的 `.p8` 文件内容 |
| Key ID | `apns/apns.go` 里的 `keyID` 常量 | `LH4T9V5U4R` | 换成你的 Key ID |
| Team ID | `apns/apns.go` 里的 `teamID` 常量 | `5U8LBRXG3A` | 换成你的 Team ID |
| 普通推送 topic | `apns/apns.go` 里的 `topic` 常量 | `me.fin.bark` | 换成你的主 App Bundle ID |
| Live Activity Bundle ID | 启动参数 `--live-bundle-id` 或环境变量 `BARK_LIVE_BUNDLE_ID` | `me.fin.bark` | 换成你的主 App Bundle ID；APNs topic 为 `<bundleID>.push-type.liveactivity` |
| Live Activity Attributes 类型名 | 启动参数 `--live-attributes-type` 或环境变量 `BARK_LIVE_ATTRIBUTES_TYPE` | `LiveActivityAttributes` | 必须与 App 端 `struct LiveActivityAttributes` 的类名一致 |

示例启动命令：

```sh
go run . --addr 127.0.0.1:8080 --data ./bark-data \
  --live-bundle-id me.fin.bark \
  --live-attributes-type LiveActivityAttributes
```

等价的环境变量写法：

```sh
BARK_LIVE_BUNDLE_ID=me.fin.bark \
BARK_LIVE_ATTRIBUTES_TYPE=LiveActivityAttributes \
go run . --addr 127.0.0.1:8080 --data ./bark-data
```

### 2.3 APNs 请求头（服务端自动带上）

`apns/live_activity.go` 发出的 Live Activity 推送固定使用：

| APNs Header | 值 |
| --- | --- |
| `apns-push-type` | `liveactivity` |
| `apns-topic` | `<live-bundle-id>.push-type.liveactivity`（默认 `me.fin.bark.push-type.liveactivity`） |
| `apns-priority` | `10` |
| `apns-expiration` | 当前时间 + 1 小时 |

> ⚠️ APNs 环境目前固定为生产环境（`apns2.HostProduction`）。用 Xcode 开发描述文件安装的
> Debug 包拿到的是 sandbox token，会返回 `BadDeviceToken`；请用真机 Release / TestFlight /
> App Store 包测试，或临时把 `apns/apns.go` 里的 `Host` 改成 `apns2.HostDevelopment`。

### 2.4 App 端需要配合的设置

- `Info.plist` 中声明 `NSSupportsLiveActivities = true`（本 fork 已加，同时声明了 `NSSupportsLiveActivitiesFrequentUpdates`）。
- App 与 Widget 扩展的 Bundle ID 必须与 `--live-bundle-id` 一致（主 App Bundle ID）。
- App 启动后会监听 `Activity<LiveActivityAttributes>.pushToStartTokenUpdates`（iOS 17.2+）与每个 Activity 的 `pushTokenUpdates`，并自动 `POST /register/live` 上报。

## 3. 通用响应格式与鉴权

所有接口返回统一的 `CommonResp`：

```json
{
  "code": 200,
  "message": "success",
  "timestamp": 1766900000
}
```

失败时 HTTP 状态码与 `code` 一致，`message` 为错误原因，例如：

```json
{
  "code": 400,
  "message": "style is required",
  "timestamp": 1766900000
}
```

**鉴权**：如果服务端开启了 Basic Auth（`--user` / `--password` 或 `BARK_SERVER_BASIC_AUTH_*`），
`/live/*` 需要带 `Authorization: Basic ...`；`/register/live` 与 `/register` 同属免鉴权前缀，
App 可以直接上报 token。未开启 Basic Auth 时无需任何鉴权头。

## 4. POST /register/live — 上报 Live Activity token

App 端在拿到 push-to-start token 或某个 Activity 的 update token 后调用。

### 请求字段

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `device_key` | string | 是 | 已通过 `/register` 注册的设备 key |
| `push_to_start_token` | string | 二选一 | APNs push-to-start token（iOS 17.2+），8–160 位十六进制字符串 |
| `activity_token` | string | 二选一 | 某个正在运行的 Live Activity 的 update token，8–160 位十六进制字符串 |
| `activity_id` | string | 否 | App 端 Activity 的 id（仅记录用） |

- `push_to_start_token` 与 `activity_token` 至少提供一个；两个都给会同时保存。
- 每台设备只保留**最新一个** `push_to_start_token`（新值覆盖旧值）。
- 每台设备最多保留 **8 个** `activity_token`，超出时按更新时间淘汰最旧的。

### 请求示例

```sh
# 上报 push-to-start token
curl -X POST http://127.0.0.1:8080/register/live \
  -H 'Content-Type: application/json' \
  -d '{
    "device_key": "ynJ5Ft4atkMkWeo2PAvFhF",
    "push_to_start_token": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2"
  }'

# 上报 activity update token（activity 启动后拿到）
curl -X POST http://127.0.0.1:8080/register/live \
  -H 'Content-Type: application/json' \
  -d '{
    "device_key": "ynJ5Ft4atkMkWeo2PAvFhF",
    "activity_token": "f0e1d2c3b4a5968778695a4b3c2d1e0ff0e1d2c3b4a5968778695a4b3c2d1e0f",
    "activity_id": "9F1C2E3D-4A5B-6C7D-8E9F-0A1B2C3D4E5F"
  }'
```

### 响应示例

```json
{
  "code": 200,
  "message": "success",
  "data": {
    "device_key": "ynJ5Ft4atkMkWeo2PAvFhF",
    "activity_tokens": [
      "f0e1d2c3b4a5968778695a4b3c2d1e0ff0e1d2c3b4a5968778695a4b3c2d1e0f"
    ]
  },
  "timestamp": 1766900000
}
```

`data.activity_tokens` 返回该设备当前保存的全部 activity token。

### 错误

| HTTP | message 示例 | 原因 |
| --- | --- | --- |
| 400 | `request bind failed: ...` | 请求体不是合法 JSON |
| 400 | `device key is empty` | 缺少 `device_key` |
| 400 | `device not found: ...` | `device_key` 未通过 `/register` 注册 |
| 400 | `token is empty` | 两个 token 都没给 |
| 400 | `invalid token` | token 不是 8–160 位十六进制字符串 |
| 500 | `failed to save ... token: ...` | 存储写入失败 |

## 5. POST /live/start — 启动 Live Activity

使用设备保存的 **push-to-start token** 发一条 APNs `event=start` 推送，由系统在锁屏/灵动岛
拉起 Live Activity（iOS 17.2+）。

### 请求字段

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `device_key` | string | 是 | 设备 key，必须已注册过 `push_to_start_token` |
| `style` | string | 是 | 样式：`progress` / `timer` / `text` / `countdown`，启动后不可更改 |
| `title` | string | 否 | 标题（一行加粗，过长由 App 截断） |
| `subtitle` | string | 否 | 副标题（一行灰色，缺省不占行） |
| `progress` | number | 否 | 进度 `0`–`1`，缺省按 `0`，用于 `progress` 样式 |
| `startAt` | integer | 否 | 开始时间（Unix 秒），用于 `timer` |
| `endAt` | integer | 否 | 结束时间（Unix 秒），`timer` / `countdown` 使用 |
| `emoji` | string | 否 | 表情符号，`text` 样式显示 |

约束：

- `countdown` 必须带 `endAt`（且 > 0）。
- `timer` 至少要带 `startAt` 或 `endAt` 之一：
  - 只有 `startAt` → 正计时；
  - 只有 `endAt` → 倒计时；
  - 两者都有 → 从 `startAt` 走到 `endAt` 的区间计时。
- `progress` 必须在 `0`–`1` 之间；`startAt` / `endAt` 不能为负。

### 请求示例

```sh
curl -X POST http://127.0.0.1:8080/live/start \
  -H 'Content-Type: application/json' \
  -d '{
    "device_key": "ynJ5Ft4atkMkWeo2PAvFhF",
    "style": "progress",
    "title": "文件上传中",
    "subtitle": "3 / 10 个文件",
    "progress": 0.3
  }'
```

### 响应示例

```json
{
  "code": 200,
  "message": "success",
  "timestamp": 1766900000
}
```

成功即表示 APNs 已接受推送；App 收到后会在锁屏和灵动岛显示 Live Activity，并把新生成的
activity token 通过 `POST /register/live` 上报回来，之后的 `update` / `end` 会推给它。

### 错误

| HTTP | message 示例 | 原因 |
| --- | --- | --- |
| 400 | `style is required` / `invalid style: xxx` | `style` 缺失或不在 4 种之内 |
| 400 | `progress must be between 0 and 1` | `progress` 越界 |
| 400 | `startAt must not be negative` / `endAt must not be negative` | 时间戳为负 |
| 400 | `endAt is required for countdown style` | `countdown` 缺少 `endAt` |
| 400 | `startAt or endAt is required for timer style` | `timer` 两个时间都没给 |
| 404 | `push-to-start token not found` | 设备还没上报 push-to-start token |
| 400 / 410 | `<APNs 原因>`（如 `BadDeviceToken`） | token 无效（`BadDeviceToken` / `Unregistered` / `DeviceTokenNotForTopic` 或 APNs 返回 410），服务端已删除该 token |
| 500 | `push failed: ...` | APNs 返回其他错误 |

## 6. POST /live/update — 更新 Live Activity

用 **activity update token** 发 `event=update` 推送，刷新锁屏/灵动岛内容。

### 请求字段

除 `style` 外与 `/live/start` 相同（`style` 在 start 时固定，update 时传了也会被忽略）：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `device_key` | string | 是 | 设备 key |
| `activity_token` | string | 否 | 指定只更新某一个 activity；不传则推给该设备所有已注册的 activity token |
| `title` / `subtitle` / `progress` / `startAt` / `endAt` / `emoji` | — | 否 | 新内容，含义同 `/live/start` |

### 请求示例

```sh
curl -X POST http://127.0.0.1:8080/live/update \
  -H 'Content-Type: application/json' \
  -d '{
    "device_key": "ynJ5Ft4atkMkWeo2PAvFhF",
    "title": "文件上传中",
    "subtitle": "7 / 10 个文件",
    "progress": 0.7
  }'
```

### 响应示例

```json
{
  "code": 200,
  "message": "success",
  "timestamp": 1766900000
}
```

- 多 token 时只要有一个推送成功就返回 200；失败的无效 token 会被自动删除。
- 没有可用的 activity token 时返回 `404` + `activity not found`（App 已被用户划掉或活动已结束时，调用方按正常结束处理，不要重试）。

### 错误

| HTTP | message 示例 | 原因 |
| --- | --- | --- |
| 400 | `device key is empty` / 字段校验错误 | 同 `/live/start` 的字段约束 |
| 404 | `activity not found` | 该设备没有已注册的 activity token（或全部已失效） |
| 500 | `push failed: ...` | APNs 返回临时错误 |

## 7. POST /live/end — 结束 Live Activity

发 `event=end` 推送结束 Live Activity，并在推送成功（或 token 已失效）后删除对应的
activity token。

### 请求字段

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `device_key` | string | 是 | 设备 key |
| `activity_token` | string | 否 | 指定只结束某一个 activity；不传则结束该设备所有 activity |
| `dismissalDate` | integer | 否 | 锁屏卡片保留到该时间（Unix 秒）；不传或 `0` 表示结束后立即从锁屏移除 |
| `title` / `subtitle` / `progress` / `startAt` / `endAt` / `emoji` | — | 否 | 结束前最后一次展示的内容 |

### 请求示例

```sh
curl -X POST http://127.0.0.1:8080/live/end \
  -H 'Content-Type: application/json' \
  -d '{
    "device_key": "ynJ5Ft4atkMkWeo2PAvFhF",
    "title": "上传完成",
    "subtitle": "10 / 10 个文件",
    "progress": 1
  }'
```

### 响应示例

```json
{
  "code": 200,
  "message": "success",
  "timestamp": 1766900000
}
```

- 幂等：该设备没有已注册的 activity token 时也返回 `200`。
- `dismissalDate` 不能为负。

## 8. 四种 style 字段说明

`style` 在 `/live/start` 时指定，之后不可切换。所有时间字段都是 **Unix 秒**。

| style | 必填字段 | 锁屏 / 灵动岛展示 | 字段说明 |
| --- | --- | --- | --- |
| `progress` | `style` | 标题 + 副标题 + 6pt 圆角进度条 + 百分比；灵动岛 compact 显示百分比、minimal 环形进度、expanded 标题+进度条 | `progress` 取值 `0`–`1`，缺省 `0`；App 端会 clamp 并四舍五入成百分比（`0.45` → `45%`） |
| `timer` | `style` + (`startAt` 或 `endAt`) | 标题 + 大号等宽计时器（锁屏 32pt），由系统 `Text(timerInterval:)` 自动刷新 | 只有 `startAt`：正计时（已过时长）；只有 `endAt`：倒计时；两者都有：`startAt`→`endAt` 区间计时 |
| `text` | `style` | emoji + 两行文字（`title` / `subtitle`）；灵动岛 compact leading 放 emoji | `emoji` 可选；`subtitle` 缺省不占行 |
| `countdown` | `style` + `endAt` | 标题 + 副标题 + 大号剩余时间（`03:20` 或 `1小时20分`）；到 0 显示「已结束」，剩余不足 5 分钟数字换强调色 | 必带 `endAt`；剩余时间由服务端 `endAt` 与当前时间算出，App 不写死时长 |

通用字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `title` | string | 标题，一行加粗 15pt，过长由 App 截断 |
| `subtitle` | string | 副标题，一行灰色 13pt，缺省不占行 |
| `emoji` | string | 可选，`text` 样式显示在标题左侧 |
| `progress` | number | `0`–`1`，`progress` 样式使用，缺省 `0` |
| `startAt` | integer | Unix 秒，`timer` 使用 |
| `endAt` | integer | Unix 秒，`timer` / `countdown` 使用 |

过期态（stale）：`staleDate` 取 `endAt + 60s`，没有 `endAt` 时取最后一次 update 后 15 分钟，
系统进入过期态时文案为「内容已过期」。

## 9. APNs payload 示例

服务端自动生成，调用方无需自己拼装，仅供参考：

`/live/start`（`event=start`，发往 push-to-start token）：

```json
{
  "aps": {
    "timestamp": 1766900000,
    "event": "start",
    "content-state": {
      "title": "文件上传中",
      "subtitle": "3 / 10 个文件",
      "progress": 0.3,
      "startAt": 0,
      "endAt": 0,
      "emoji": ""
    },
    "attributes-type": "LiveActivityAttributes",
    "attributes": { "style": "progress" },
    "alert": { "title": "文件上传中", "body": "3 / 10 个文件" }
  }
}
```

`/live/update`（`event=update`，发往 activity token）：

```json
{
  "aps": {
    "timestamp": 1766900005,
    "event": "update",
    "content-state": {
      "title": "文件上传中",
      "subtitle": "7 / 10 个文件",
      "progress": 0.7,
      "startAt": 0,
      "endAt": 0,
      "emoji": ""
    }
  }
}
```

`/live/end`（`event=end`，可带 `dismissal-date`）：

```json
{
  "aps": {
    "timestamp": 1766900010,
    "event": "end",
    "content-state": {
      "title": "上传完成",
      "subtitle": "10 / 10 个文件",
      "progress": 1,
      "startAt": 0,
      "endAt": 0,
      "emoji": ""
    },
    "dismissal-date": 1766900610
  }
}
```

> `content-state` 始终包含全部 6 个 key（缺省值也带），保证 App 端 `ContentState` 解码不会缺键。

## 10. 完整调用流程示例

```sh
BASE=http://127.0.0.1:8080
KEY=ynJ5Ft4atkMkWeo2PAvFhF   # 先通过 POST /register 注册设备拿到的 device_key

# 1) 启动：progress 样式
curl -X POST $BASE/live/start -H 'Content-Type: application/json' -d "{
  \"device_key\": \"$KEY\",
  \"style\": \"progress\",
  \"title\": \"文件上传中\",
  \"subtitle\": \"0 / 10 个文件\",
  \"progress\": 0
}"

# 2) 更新进度
curl -X POST $BASE/live/update -H 'Content-Type: application/json' -d "{
  \"device_key\": \"$KEY\",
  \"title\": \"文件上传中\",
  \"subtitle\": \"6 / 10 个文件\",
  \"progress\": 0.6
}"

# 3) 结束并保留 60 秒
curl -X POST $BASE/live/end -H 'Content-Type: application/json' -d "{
  \"device_key\": \"$KEY\",
  \"title\": \"上传完成\",
  \"subtitle\": \"10 / 10 个文件\",
  \"progress\": 1,
  \"dismissalDate\": $(( $(date +%s) + 60 ))
}"
```

`countdown` 示例：

```sh
curl -X POST $BASE/live/start -H 'Content-Type: application/json' -d "{
  \"device_key\": \"$KEY\",
  \"style\": \"countdown\",
  \"title\": \"外卖预计送达\",
  \"subtitle\": \"还剩 20 分钟\",
  \"endAt\": $(( $(date +%s) + 1200 ))
}"
```

`timer` 示例（正计时 / 倒计时）：

```sh
# 正计时
curl -X POST $BASE/live/start -H 'Content-Type: application/json' -d "{
  \"device_key\": \"$KEY\",
  \"style\": \"timer\",
  \"title\": \"运动计时\",
  \"startAt\": $(date +%s)
}"

# 倒计时
curl -X POST $BASE/live/start -H 'Content-Type: application/json' -d "{
  \"device_key\": \"$KEY\",
  \"style\": \"timer\",
  \"title\": \"泡面倒计时\",
  \"endAt\": $(( $(date +%s) + 180 ))
}"
```

`text` 示例：

```sh
curl -X POST $BASE/live/start -H 'Content-Type: application/json' -d "{
  \"device_key\": \"$KEY\",
  \"style\": \"text\",
  \"emoji\": \"🚀\",
  \"title\": \"发布完成\",
  \"subtitle\": \"v1.2.3 已上线\"
}"
```

## 11. iOS 17.2+ 限制与已知限制

- **系统版本**：Live Activity 本身需要 iOS 16.1+；本方案依赖 APNs **push-to-start**，需要 **iOS 17.2+**。iOS 16.1–17.1 的设备无法由服务端远程拉起活动，只能先在 App 内启动（`bark://live/start?...`）再接受 `update` / `end`。
- **设备**：灵动岛仅 iPhone 14 Pro / Pro Max 及之后的机型；其他机型只显示锁屏卡片。
- **必须先上报 token**：push-to-start token 只有在 iOS 17.2+ 设备至少打开过一次本 fork App 后才会产生，并由 App 自动 `POST /register/live`。未上报时 `/live/start` 返回 `404 push-to-start token not found`。
- **activity token 由系统生成**：`/live/start` 之后 App 收到活动并上报 `activity_token` 后，`/live/update` 和 `/live/end` 才能生效；如果活动还没启动完成就立刻 update，会得到 `404 activity not found`，稍后重试即可。
- **token 会轮换**：push-to-start token 和 activity token 都可能变化，App 端会持续监听并重新上报；服务端 `push_to_start_token` 只保留最新一个，`activity_token` 最多保留 8 个。
- **用户关闭实时活动**：用户在 设置 → 本 App → 实时活动 中关闭，或手动划掉卡片后，活动结束，后续 update/end 返回 `404 activity not found`；服务端会自动清理无效 token（APNs 返回 `BadDeviceToken` / `Unregistered` / `DeviceTokenNotForTopic` 或 `410`）。
- **只读展示**：Live Activity 不能放按钮或响应点击，只做展示。
- **更新频率**：APNs 对 Live Activity 推送是尽力投递、不保证顺序；高频更新需要 App 声明 `NSSupportsLiveActivitiesFrequentUpdates`（本 fork 已声明），建议更新间隔不低于 1 秒，避免被系统限流。
- **APNs 环境**：服务端固定使用生产 APNs；sandbox token（Xcode Debug 安装）会失败，见 2.3 的说明。
- **payload 大小**：APNs 负载上限 4KB，`content-state` 里的文字请保持简短。
- **App 被删除 / 重装**：token 失效，需重新注册设备并上报新的 push-to-start token。

## 12. 本地 fork 的构建与测试

### 12.1 环境要求

- Go 1.26+（`go.mod` 中声明 `go 1.26.0`；本机验证使用 go1.27.1）
- 可选：`go-task`（仅 `task` 交叉编译脚本需要，直接 `go build` 不需要）

### 12.2 构建

```sh
cd ~/code/bark-server
go build ./...
# 或产出可执行文件
go build -o bark-server .
```

### 12.3 测试

```sh
cd ~/code/bark-server
go test ./...

# 只看 Live Activity 相关测试
go test ./... -run 'Live|Register' -v
```

测试完全离线：APNs 发送通过 `sendLiveActivity` / `sendPush` 变量 stub，不会真的向苹果发请求；
覆盖的用例包括：

- `live_test.go`：`/register/live` 参数校验与存储、`/live/start`、`/live/update`、`/live/end` 的成功/错误路径
- `apns/live_activity_test.go`：`start` / `update` / `end` 的 payload、topic、push-type、priority
- `database/live_token_test.go`：token 在 MemBase / Bbolt 的读写与淘汰

### 12.4 本地运行

```sh
cd ~/code/bark-server
go run . --addr 127.0.0.1:8080 --data ./bark-data
curl http://127.0.0.1:8080/ping
```

本地冒烟时可以验证参数校验与 404 分支（未配置真机 token 时不会真正推送）：

```sh
curl -s -X POST http://127.0.0.1:8080/register/live \
  -H 'Content-Type: application/json' -d '{"device_key":"x"}'
# → {"code":400,"message":"device not found: ..."}

curl -s -X POST http://127.0.0.1:8080/live/start \
  -H 'Content-Type: application/json' -d '{"device_key":"x","style":"bad"}'
# → {"code":400,"message":"invalid style: bad"}
```

测试产生的临时数据目录（如 `./bark-data`）用完请删除，不要提交到仓库。
