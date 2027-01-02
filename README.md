# zpythoncenter

接收各机房教师机端（tzpython）上报的考试成绩数据，集中存储、去重汇总，并通过内嵌 Web 管理台查询与导出。

- 单文件 Go + SQLite（纯 Go 驱动，无 CGO），可运行在 Windows / Linux
- 内嵌管理界面（Vue 3 + Vite + Naive UI 构建后内嵌，运行时无外网依赖）
- 与 `tzpython/docs/api.md §4 数据上报契约` 保持一致
- 服务器不要求兼容 Win7，使用 Go 1.27.5 构建（`go.mod` 声明 `go 1.27.5`）

## 快速开始

```bash
# 构建（需要 bun 构建前端、Go 1.27.5 构建后端）
./build.sh

# 仅重新构建后端（跳过前端，需已有 web/dist）
SKIP_WEB=1 ./build.sh

# 直接运行（Linux 示例）
./dist/tzpythoncenter-local --data-dir ./data --listen :9000
```

首次启动会创建管理员 `admin`：

- 指定初始密码：`--admin-password 你的密码`
- 不指定则自动生成 `TA`+4 位数字密码（不区分大小写），打印在控制台并写入数据目录下 `initial_admin_password.txt`

启动后浏览器打开 `http://服务器IP:9000/`，用 `admin` 和初始密码登录（用户名、密码均不区分大小写）。登录后建议先在「系统设置」修改密码。

常用参数：

```
tzpythoncenter --data-dir D:\centerdata   # 数据目录（默认 %LOCALAPPDATA%\tzpythoncenter 或 ~/.cache/tzpythoncenter）
tzpythoncenter --listen :9000             # 监听地址，默认 :9000
tzpythoncenter --admin-password 初始密码  # 仅首次启动（无管理员时）生效
tzpythoncenter --reset-admin              # 重置 admin 为 TA+4 位数字密码并退出（写入 initial_admin_password.txt）
tzpythoncenter --version
```

## Docker / Docker Compose 部署

仓库提供 `Dockerfile`、`docker-compose.yml` 与 `.env.example`，多阶段构建出基于 Alpine 的非 root 运行镜像（纯静态二进制，无需 CGO）。

```bash
# 0. 确保外部代理网络存在（Nginx Proxy Manager 也接在这个网络里）
docker network create npm_proxy

# 1. 可选：配置首次启动的管理员初始密码
cp .env.example .env
# 编辑 .env 中的 ADMIN_PASSWORD（留空则自动生成 TA+4 位数字密码）

# 2. 构建并启动
docker compose up -d --build

# 3. 查看日志（初始密码会打印在日志里）
docker compose logs -f tzpythoncenter

# 4. 验证（容器内自检；容器未映射宿主机端口，外部请走 NPM 代理域名）
docker compose exec tzpythoncenter wget -qO- http://127.0.0.1:9000/api/health
```

- 管理台：`http://<NPM 中配置的域名>/`，管理员 `admin`
- 教师机上报地址：`http://<NPM 中配置的域名>/api/report`
- 容器只 `expose` 9000，不映射宿主机端口。在 Nginx Proxy Manager 中新建 Proxy Host：Forward Hostname 填 `tzpythoncenter`，Forward Port 填 `9000`，并接入同一 `npm_proxy` 网络（`docker network create npm_proxy` 已提前创建）
- 如需在本机绕过 NPM 直接调试，取消 `docker-compose.yml` 中 `ports` 的注释即可（默认只绑定 `127.0.0.1:${PORT:-9000}`）
- 数据持久化在命名卷 `tzpythoncenter-data`（容器内 `/data`：`center.db`、`logs/`、备份、`initial_admin_password.txt`）
- `ADMIN_PASSWORD` 只在首次启动（数据卷为空、尚无管理员）时生效；之后修改密码请登录管理台「系统设置」
- 更新镜像：`docker compose up -d --build`；升级前建议在管理台备份数据库
- 若想改用宿主机目录挂载，把 volumes 改为 `./data:/data`，并确保该目录属主为容器用户 UID/GID `10001:10001`

停止 / 删除：

```bash
docker compose down          # 停止并删除容器，保留数据卷
docker compose down -v       # 连同数据卷一起删除（⚠️ 会清空所有数据）
```

重置管理员密码（在数据卷中写入新的 TA+4 位数字密码）：

```bash
docker compose run --rm tzpythoncenter --reset-admin   # 新密码会打印在命令输出中
```

## 与教师机对接

1. 先在中心管理台「学校与机房」添加学校，并在学校下添加机房（可提前把各校机房建好）。
2. 教师机首次初始化管理员（用户名填写教师真实姓名）后，必须从数据中心拉取的学校、机房列表中选择并完成机房绑定：机房空闲时立即绑定成功并取得机房令牌，绑定后不可更改上报地址或重新绑定；若机房已被其他教师机绑定则拒绝，需数据中心管理员在「学校与机房」中解除该机房绑定后再试。绑定长期有效，退出登录不解绑；教师删除所有数据时会尝试解除绑定。机房令牌由绑定流程自动下发与携带，无需人工填写。
   - 上报地址默认为 `https://tzpython.xuyue.cc/api/report`，绑定后界面只读不可修改
   - 绑定后，该教师机的成绩上报、拉取试卷/名单与考后取答案都会自动携带机房令牌；管理员解除绑定或教师删除所有数据会使原教师机令牌失效；退出登录不解绑
   - 考后取答案（`/api/papers/{id}/answers`）使用同一机房令牌；且管理员需在「试卷库」打开该试卷的「答案发布」开关，未发布时接口返回 403
3. 教师机在「数据中心上报」页手动点击“立即上报”，每次 POST 一批 JSON；教师机会核对中心回执的批次号、收件数和重复记录数，再确认同步。后台没有定时自动上报任务。
4. 试卷共享：中心管理台「试卷库」可新建试卷或上传 `.json` / `.zip` 试卷文件，新建/上传后均为草稿，可继续编辑和删除；确认无误后发布，发布后内容锁定、不能编辑，默认允许教师机拉取，并保留「允许拉取」与「答案发布」两个开关。教师机在「试卷与考试 → 从数据中心拉取」中拉取已发布且允许拉取的试卷并一键下载导入本机（无需手动拷贝文件）。发布后试卷只有在教师机尚未拉取过时才允许删除。
5. 名单共享：中心管理台维护 `.csv` / `.json` / `.xlsx` 名单文件（名单通常不含机房信息；各学校任课老师也参加考试，班级为「教师」）。学生名单按学校归属，教师名单库全局共享、不按学校分存（可上传多份，教师机导入时按「学校」列只保留本校教师）；教师机按机房令牌所属学校拉取名单并导入（需先完成机房绑定；未绑定时无法拉取）。

### 上报接口

```
POST /api/report
Content-Type: application/json
Authorization: Bearer <token>                       （必须；机房绑定后由教师机自动携带）
X-Room-Id: <room_id>
X-Signature: <hex(HMAC-SHA256(token, 原始请求体))>   （携带时校验）
```

鉴权规则：

- 必须携带有效机房令牌 `Authorization: Bearer <token>`，且令牌必须存在已批准的机房绑定；中心按令牌绑定的机房识别，请求体和上报记录里的学校/机房字段不覆盖令牌绑定信息（学校始终使用令牌学校）；缺少令牌、令牌无效（如已被重新绑定/解除绑定）或令牌尚未绑定时返回 401。
- 机房绑定接口（公开，供教师机一次性绑定）：
  - `POST /api/rooms/bind`：`{school, room_name, room_id?, client_name?, remark?}`，机房需已在中心登记；`remark` 为申请人（教师机管理员姓名）。机房空闲时直接绑定：轮换令牌并返回 `{status:"approved", school, room_name, room_id, token}`；机房已被绑定时返回 409 拒绝（提示当前绑定人，需管理员先解除绑定）。中心在反向代理后时按 `X-Forwarded-For` / `X-Real-IP` 记录真实来源 IP。
  - `POST /api/rooms/unbind`：`{room_id, token}`，教师机删除所有数据时凭当前机房令牌解除绑定；中心在同一事务内校验 `room_id`+`token` 并轮换令牌、作废绑定记录，校验失败不改动绑定。
  - 管理端（需管理员会话）：`POST /api/admin/tokens/{id}/unbind`（解除绑定并轮换令牌；原教师机需删除所有数据后重新绑定）。
- 按当前产品约定，机房目录与绑定接口保持公开，不提供绑定码或管理员审批；绑定请求会记录申请人、机器名与来源 IP，管理台可查看并解除。

请求体（与教师机 `ReportBatch` 一致）：

```json
{
  "room_id": "room-1",
  "school": "台州市第一职业技术学校",
  "room_name": "1号机房",
  "session_id": "s_xxx",
  "session_name": "上午场",
  "exam_id": "e_xxx",
  "batch_id": "uuid",
  "multiple_partial": true,
  "questions": [
    {"id": "q1", "type": "single", "stem": "纯文本题干", "score": 5,
     "options": [{"key": "A", "text": "..."}], "answer": ["B"]},
    {"id": "q5", "type": "program", "stem": "...", "score": 30, "reference": "参考答案/评分要点"}
  ],
  "records": [
    {
      "client_uuid": "uuid",
      "revision": 1,
      "score_version": 2,
      "exam_no": "20260001",
      "name": "张三",
      "class_name": "计算机1班",
      "room_id": "room-1",
      "session_id": "s_xxx",
      "session_name": "上午场",
      "exam_id": "e_xxx",
      "exam_title": "第一次模拟测试",
      "submitted_at": "2026-12-30T02:00:00Z",
      "updated_at": "2026-12-30T02:05:00Z",
      "ip": "192.168.1.20",
      "ua": "...",
      "answers": {"q1": {"choice": "B"}, "q5": {"code": "..."}},
      "scores": [
        {"question_id": "q1", "qtype": "single", "max_score": 5, "score": 5, "source": "objective"},
        {"question_id": "q5", "qtype": "program", "max_score": 30, "score": 25, "source": "run_partial",
         "run_status": "wrong_answer", "stdout": "42\n", "stderr": "", "comment": "..."}
      ],
      "total_score": 30
    }
  ]
}
```

`questions`（含可选的 `multiple_partial`）是教师机附带的题目快照，按 `(room_id, session_id, exam_id)` 保存在 `submission_papers` 表，供管理台「提交详情」按题展示题干、选项、学生作答、正确答案、代码、运行结果与判分说明；快照仅在批次中有新增或更新的提交时更新。

成功响应（HTTP 200）：

```json
{"code":0,"message":"ok","data":{"batch_id":"...","received":1,"inserted":1,"updated":0,"ignored":0,"duplicates":0}}
```

错误响应示例：`401` 令牌缺失/无效/未绑定/签名错误，`400` 请求格式或字段错误，`413` 请求体超过 32 MB（单批最多 5000 条），`429` 上报请求过于频繁。

### 去重 / upsert 规则

- 唯一键：`(room_id, session_id, exam_no)`
- 先比较 `revision`，相同时比较 `score_version`，较大的版本覆盖旧记录。
- `ignored` 包括过期、冲突和重复记录。`duplicates` 只统计身份、版本、成绩、作答和快照均匹配的重复记录。若两者不同，新教师机会保留未同步状态。
- 每条提交独立关联不可变的题目快照。同场次的迟到批次不会改写其他考生的题干与标准答案。
- 教师机重试同一批次是安全的
- 被拒绝的请求也会写入批次日志（`status=rejected`），便于排查
- `/api/report` 先校验令牌与已批准绑定，再读取最多 32 MB 的请求体；鉴权失败或限流请求不会读取请求体。上报入口全局限流 1200 次/分钟，超限返回 `429/42900`；上报批次日志（成功与拒绝）只保留最近 5000 条。

### 手工测试

```bash
# 假设令牌为 <TOKEN>，示例数据见 examples/sample-report.json
BODY=$(cat examples/sample-report.json)
SIG=$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac "<TOKEN>" | awk '{print $2}')
curl -sS -X POST http://127.0.0.1:9000/api/report \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer <TOKEN>" \
  -H "X-Room-Id: room-1" \
  -H "X-Signature: $SIG" \
  --data-binary "$BODY"
```

### 公开目录接口

`GET /api/directory` 无需鉴权，返回数据中心已登记的学校（即使该校尚未添加机房）与已登记机房，供教师机首次初始化管理员后选择并绑定本机学校和机房：

```json
{"code":0,"message":"ok","data":{"schools":["台州市第一职业技术学校"],"rooms":[{"room_id":"room-1","school":"台州市第一职业技术学校","room_name":"1号机房"}]}}
```

### 试卷库接口

三个接口都要求有效且已有已批准绑定的机房令牌 `Authorization: Bearer <token>`。未授权或尚未绑定返回 401。

```
GET /api/papers                      # 仅列出已发布且允许拉取的试卷
GET /api/papers/{id}/download        # 教师机版文件，不含答案、参考答案、测试用例和 run_input
GET /api/papers/{id}/answers         # 当前试卷的答案与判题数据
```

答案包括题号、题型、选择或判断答案、填空答案及运行输入、程序题参考答案及测试用例。草稿不会出现在教师机列表中，也不能被下载或获取答案。

请在考试间隙备份两端数据库，先升级中心，再升级教师机并刷新学生页面。试卷发布后内容不可修改；如需调整内容，请新建试卷。删除草稿或未被拉取的已发布试卷会同时删除试卷图片和答案；已被教师机拉取的已发布试卷不能删除。

「允许拉取」控制已发布试卷是否出现在列表和能否下载。「答案发布」控制该卷的答案，关闭时返回 403。中心不掌握各机房实际结束时间，管理员确认该卷所有场次均已收卷后再发布。

### 计分与答案发布

所有题目均按原作答、标准答案或测试用例正常判分，不支持作废题或全员给分。教师机在本机全部场次结束后获取答案，判分完成后需点击「数据中心上报 → 立即上报」。

`GET /api/papers` 响应示例：

```json
{"code":0,"message":"ok","data":{"papers":[{"id":"<id>","title":"模拟卷（一）","filename":"模拟卷（一）.zip","size":123456,"created_at":"2026-12-31T02:00:00Z","updated_at":"2026-12-31T02:00:00Z"}]}}
```

管理端接口（需管理员 Cookie 会话）：「试卷库」页面使用的 `GET/POST /api/admin/papers`、`GET /api/admin/papers/{id}`（结构化试卷详情，用于预览和编辑草稿）、`POST /api/admin/papers/save`（新建或保存草稿；已发布试卷传入 `id` 返回 403）、`POST /api/admin/papers/{id}/publish`（发布草稿，发布后默认允许拉取）、`PUT /api/admin/papers/{id}/public`（设置是否允许教师机拉取，仅已发布可用）、`PUT /api/admin/papers/{id}/answers-release`（设置是否发布答案，仅已发布可用，请求体 `{"released":true|false}`）、`POST /api/admin/uploads`（富文本题干图片上传，返回 data URI）、`GET /api/admin/papers/{id}/images/{name}`、`GET /api/admin/papers/{id}/download`（管理端下载含答案）、`DELETE /api/admin/papers/{id}`（草稿可删；已发布试卷仅未被教师机拉取时可删）。上传仅接受 `.json` 或 `.zip`（单个 ≤ 60 MB，zip 内含 1 个 JSON 与图片），标题自动取试卷 JSON 的 `title`，缺失时取文件名。管理台支持直接新建、编辑草稿、预览试卷（含题干图片）；保存后自动生成教师机可导入的文件（无图片为 `.json`，有图片为含 `images/` 的 `.zip`）。程序题必须配置 1–20 个测试用例（`test_cases`：`input` + `output`，导入/保存时校验），代码填空题可配置运行输入 `run_input` 与运行时限 `time_limit_ms`；答案发布后供教师机考后按试卷获取。

### 名单库接口（需机房令牌）

教师机使用机房令牌拉取「学生名单库」/「教师名单库」中的名单，学生名单仅限令牌所属学校：

```
GET /api/rosters?school=<学校>&kind=student|teacher  # 必须带 Authorization: Bearer <机房令牌>；学生名单只返回令牌所属学校的名单，教师名单为全局共享（不带 kind 返回本校学生名单及全部教师名单；不含文件内容）
GET /api/rosters/{id}/download                       # 必须带 Authorization: Bearer <机房令牌>；下载名单原始文件（.csv / .json / .xlsx，attachment）
```

缺少或无效令牌返回 401；教师机令牌未绑定学校或查询的学生名单不属于令牌所属学校返回 403；`school` 参数必须与令牌所属学校一致（缺省时按令牌所属学校查询）。`GET /api/rosters?school=椒江二职` 响应示例：

```json
{"code":0,"message":"ok","data":{"rosters":[{"id":"<id>","school":"椒江二职","kind":"student","title":"全校学生名单","filename":"全校学生名单.csv","size":1234,"created_at":"2026-12-31T02:00:00Z","updated_at":"2026-12-31T02:00:00Z"}]}}
```

管理端接口：「学生名单库」/「教师名单库」页面使用的 `GET/POST /api/admin/rosters`、`GET /api/admin/rosters/{id}/download`（管理员不受学校范围限制）、`DELETE /api/admin/rosters/{id}`。上传仅接受 `.csv`、`.json` 或 `.xlsx`（单个 ≤ 10 MB），`kind` 表单字段为 `student`（默认）或 `teacher`，名称自动取文件名（去扩展名）。学生名单必须通过 `school` 字段指定所属学校（必须已存在）；教师名单库全局共享、不按学校分存（无需传 `school`，即使传也会忽略），可上传多份并存，教师机拉取全部教师名单后在导入时按「学校」列只保留本校教师。上传时完整解析并逐行校验：姓名与考号必填，学生行学校留空时取名单学校、填写时必须与名单学校一致，教师行必须有学校，同一名单内考号不能重复；解析或校验失败直接返回 400 且不入库。名单通常不含机房信息，教师在教师机导入后由场次考生名单决定参加哪场考试；教师名单导入后未填班级的考生归入「教师」班级。学校改名会同步更新学生名单的学校名称；学校下有机房已被教师机绑定时禁止改名，需先解除绑定；学校下还有学生名单时不能删除学校。

学生在教师机提供的登录页点选班级与姓名，输入准考证号。教师机按本地名单校验，数据中心只负责提供名单，不参与学生登录。

### 名单条目

名单文件会解析为条目（`roster_entries`）供管理台按学校/关键字筛选、单条新增/编辑/删除及勾选批量删除；每次修改会自动重写对应名单文件内容（JSON 保持 JSON，CSV/XLSX 重写为带表头 CSV，原文件名同步改为 `.csv`）。学生条目必须有准考证号且所属学校存在；同一名单内考号不能重复；教师条目无考号时按学校+姓名生成 `TA`+4 位稳定考号。

## 管理台功能

- **概览**：记录数、机房/考试数、最近上报时间、各机房汇总、最近批次、学生上报情况对比（按学校/班级/个人，用学生名单条目与上报记录按 `(school, exam_no)` 匹配，多场次去重）
- **成绩查询**：按机房、考试/场次、准考证号/姓名/班级筛选；提交详情按题展示作答：题干、选项正误标记、学生作答与正确答案、程序代码、运行输出、判分说明及得分；分页；导出 CSV（UTF-8 BOM，带每题得分列与场次列）或 JSON（`records` 结构与上报一致）
- **上报批次**：最近 100 条上报/拒绝记录
- **学校与机房**：先添加学校，再选择学校添加机房；同校同名机房与 `room_id` 必须唯一，重复创建或改名返回 400；机房被教师机绑定后可在管理台查看绑定人、机器名与来源 IP，并可解除绑定（解除会轮换令牌，使原教师机失效）；学校可编辑/删除（下有机房、名单或已有上报数据时不能删除），机房可编辑/删除。学校下存在已批准的教师机绑定、或令牌存在已批准绑定时，禁止修改学校名，或修改机房名称、所属学校，需先解除绑定
- **试卷库**：新建 / 上传 / 编辑草稿 / 发布 / 预览 / 下载 / 删除共享试卷（支持单选、多选、判断、代码填空、程序题，富文本题干与图片，代码编辑器）；草稿可编辑和删除，发布后内容不可修改，默认允许拉取并可切换「允许拉取」「答案发布」开关；已发布试卷仅在未被教师机拉取时可删除，程序题必须配置测试用例（输入 + 期望输出）
- **学生名单库 / 教师名单库**：学生名单按学校上传/下载/删除，教师名单全局共享（可多份）；支持 `.csv` / `.json` / `.xlsx`，教师机按本机学校拉取导入；页面支持名单条目筛选、单条增删改与批量删除，修改自动重写名单文件
- **系统设置**：修改管理员密码、数据库备份（`VACUUM INTO`）、清空所有数据（需输入确认口令 `DELETE_ALL`，删除成绩/批次/学校机房/试卷/名单及名单条目等，保留管理员与备份文件）

管理端接口（`/api/admin/*`）需 Cookie 会话，写请求需 `X-CSRF-Token`；登录失败 5 次/5 分钟锁定。学校与机房相关接口：`GET/POST /api/admin/schools`、`PUT/DELETE /api/admin/schools/{name}`、`GET/POST /api/admin/tokens`、`PUT/DELETE /api/admin/tokens/{id}`（创建机房时学校必须已存在；同校同名机房或相同 `room_id` 重复时返回 400；存在已批准绑定时学校改名和令牌的学校/机房改名返回 400，需先解除绑定）。学生/教师名单条目接口：`GET/POST /api/admin/roster-entries`（`kind=student|teacher`，支持 `school`、`q` 筛选）、`PUT/DELETE /api/admin/roster-entries/{id}`、`POST /api/admin/roster-entries/batch-delete`（请求体 `{"ids":[1,2]}`，返回 `{"deleted":2}`），修改后自动重写对应名单文件。

## 数据目录

- `center.db`：SQLite 数据库（WAL）
- `logs/app.log`：运行日志
- `initial_admin_password.txt`：初始/重置密码（登录后请删除或尽快改密）
- `backup-*.db`：管理台备份文件

主要表：

- `submissions`：汇总的学生提交（唯一键 `room_id, session_id, exam_no`，含场次 ID/名称）
- `submission_papers`：随上报批次保存的试卷题目快照（唯一键 `room_id, session_id, exam_id`，用于提交详情展示）
- `report_batches`：上报批次日志（成功/拒绝，保留最近 5000 条）
- `schools`：学校列表（先添加学校，再在学校下添加机房）
- `report_tokens`：机房档案与机房令牌（`(school, room_name)` 唯一；非空 `room_id` 唯一）
- `room_bindings`：机房绑定记录（已通过/已吊销，含绑定人姓名、机器名与来源 IP）
- `papers` / `paper_images`：试卷库（结构化内容存于 `paper_json`；`status` 区分草稿 `draft` / 已发布 `published`，`public` 控制是否允许教师机拉取，`pulled_at` 记录首次被教师机拉取的时间）与题干图片
- `rosters` / `roster_entries`：名单库（`school` 归属学校、`kind` 区分 `student` 学生名单 / `teacher` 教师名单，名单原始文件内容存于 `content` BLOB；教师名单为全局共享，`school` 为空）与解析后的可编辑条目
- `admins` / `sessions`：管理员与会话

## 目录结构

```
cmd/tzpythoncenter/      程序入口
embed.go                 内嵌迁移与 web/dist 前端构建产物
internal/config/         配置与默认路径
internal/store/          SQLite 打开与迁移
internal/auth/           bcrypt、随机令牌、CSRF、UUID
internal/model/          上报数据结构
internal/service/        上报校验/落库、机房绑定、管理员、查询、导出、备份
internal/httpapi/        HTTP 路由与处理器、测试
migrations/              数据库迁移脚本（0001–0028，含试卷库、名单库、机房绑定等）
web/                     Vue 3 + Vite + Naive UI 前端（src/admin 管理台、src/shared 公共模块）
examples/sample-report.json 上报示例
build.sh                 构建脚本
Dockerfile               容器镜像构建文件
docker-compose.yml       Docker Compose 部署配置
docker-entrypoint.sh     容器入口脚本（环境变量 → 启动参数）
.env.example             部署环境变量示例
```

## 测试

```bash
go test ./...
```
