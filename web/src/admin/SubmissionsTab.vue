<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <div class="toolbar">
        <n-select :value="filter.school" :options="schoolOptions" style="width: 220px" @update:value="onSchoolChange" />
        <n-select :value="filter.roomId" :options="roomOptions" style="width: 240px" @update:value="onRoomChange" />
        <n-select :value="filter.sessionId" :options="examOptions" style="width: 300px" @update:value="onSessionChange" />
        <n-input v-model:value="filter.q" placeholder="准考证号 / 姓名 / 班级" style="width: 200px" clearable @keyup.enter="onSearchEnter" />
        <n-button @click="reset">重置</n-button>
        <span class="grow"></span>
        <n-button @click="downloadExport('csv')">导出 CSV</n-button>
        <n-button @click="downloadExport('json')">导出 JSON</n-button>
      </div>

      <div v-if="loading" class="empty">加载中…</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th style="width: 56px">序号</th><th>学校</th><th>机房</th><th>考试</th><th>场次</th><th>准考证号</th><th>姓名</th><th>班级</th>
              <th>总分</th><th>版本</th><th class="nowrap">提交时间</th><th class="nowrap">最近上报</th><th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, idx) in items" :key="r.id">
              <td class="muted">{{ (filter.page - 1) * filter.pageSize + idx + 1 }}</td>
              <td>{{ r.school || '—' }}</td>
              <td>{{ r.room_name || r.room_id }}</td>
              <td class="wrap-cell">{{ r.exam_title || r.exam_id }}</td>
              <td>{{ r.session_name || r.session_id || '—' }}</td>
              <td class="mono">{{ r.exam_no }}</td>
              <td>{{ r.name }}</td>
              <td>{{ r.class_name }}</td>
              <td><b>{{ scoreText(r.total_score) }}</b></td>
              <td>{{ r.revision }}</td>
              <td class="nowrap">{{ fmtDateTime(r.submitted_at) }}</td>
              <td class="nowrap">{{ fmtDateTime(r.last_received_at) }}</td>
              <td><n-button size="small" @click="openDetail(r.id)">查看</n-button></td>
            </tr>
            <tr v-if="items.length === 0"><td colspan="13" class="empty">暂无记录</td></tr>
          </tbody>
        </table>
      </div>

      <div class="pagination">
        <span>共 {{ total }} 条，第 {{ filter.page }} / {{ pages }} 页</span>
        <n-button size="small" :disabled="filter.page <= 1" @click="changePage(-1)">上一页</n-button>
        <n-button size="small" :disabled="filter.page >= pages" @click="changePage(1)">下一页</n-button>
      </div>
    </div>

    <n-modal v-model:show="showDetail" preset="card" :title="detailTitle" style="max-width: 980px; width: calc(100% - 32px)">
      <div v-if="detailLoading" class="empty">加载中…</div>
      <template v-else-if="detail">
        <div class="detail-headline">
          <div style="min-width: 0">
            <div class="detail-name">
              {{ detail.name || detail.exam_no }}
              <span class="muted mono detail-exam-no">{{ detail.exam_no }}</span>
            </div>
            <div class="muted detail-sub">
              {{ detail.exam_title || detail.exam_id }}<template v-if="detail.session_name || detail.session_id">（{{ detail.session_name || detail.session_id }}）</template>
            </div>
          </div>
          <div class="detail-total">
            <div class="muted">总分</div>
            <div class="total-num">
              {{ scoreText(detail.total_score) }}<span v-if="overview.hasMax" class="total-max"> / {{ scoreText(overview.maxTotal) }}</span>
            </div>
          </div>
        </div>

        <div class="row overview-chips">
          <span class="badge">共 {{ overview.total }} 题</span>
          <span v-if="overview.correct" class="badge ok">正确 {{ overview.correct }}</span>
          <span v-if="overview.partial" class="badge warn">部分得分 {{ overview.partial }}</span>
          <span v-if="overview.wrong" class="badge err">错误 {{ overview.wrong }}</span>
          <span v-if="overview.empty" class="badge">未作答 {{ overview.empty }}</span>
          <span v-if="overview.pending" class="badge warn">待判分 {{ overview.pending }}</span>
          <span v-if="overview.full" class="badge info">全员给分 {{ overview.full }}</span>
          <span v-if="overview.void" class="badge warn">作废 {{ overview.void }}</span>
        </div>

        <div class="kv compact-kv">
          <div><b>学校：</b>{{ detail.school || '—' }}</div>
          <div><b>机房：</b>{{ detail.room_name || detail.room_id }}</div>
          <div><b>班级：</b>{{ detail.class_name || '—' }}</div>
          <div><b>姓名：</b>{{ detail.name }}</div>
          <div><b>准考证号：</b>{{ detail.exam_no }}</div>
          <div><b>提交时间：</b>{{ fmtDateTime(detail.submitted_at) }}</div>
          <div><b>最近上报：</b>{{ fmtDateTime(detail.last_received_at) }}</div>
        </div>

        <details class="tech-details">
          <summary>上报与设备信息</summary>
          <div class="kv compact-kv" style="margin-top: 8px">
            <div><b>版本：</b>{{ detail.revision }}</div>
            <div><b>更新时间：</b>{{ fmtDateTime(detail.updated_at) }}</div>
            <div><b>首次上报：</b>{{ fmtDateTime(detail.first_received_at) }}</div>
            <div><b>来源 IP：</b>{{ detail.ip || '—' }}</div>
            <div><b>client_uuid：</b>{{ detail.client_uuid }}</div>
            <div><b>最近批次：</b>{{ detail.last_batch_id }}</div>
            <div style="grid-column: 1 / -1"><b>UA：</b>{{ detail.ua || '—' }}</div>
          </div>
        </details>

        <div class="q-toolbar">
          <h3 style="margin: 0; font-size: 15px">各题作答</h3>
          <span class="muted" style="font-size: 13px">共 {{ questionCards.length }} 题</span>
          <span style="flex: 1"></span>
          <n-button size="tiny" @click="expandAllQuestions">展开全部</n-button>
          <n-button size="tiny" @click="collapseAllQuestions">收起全部</n-button>
        </div>

        <n-alert v-if="!hasPaper && questionCards.length" type="info" :bordered="false" style="margin-bottom: 10px">
          该记录上报时未包含题目内容（可能来自旧版教师机或尚未重新上报），以下仅显示各题得分与原始作答。
        </n-alert>
        <div v-if="!questionCards.length" class="form-hint">无题目得分记录</div>

        <div v-for="item in questionCards" :key="item.qid" class="q-review card" :class="{ open: expandedQ.has(item.qid) }">
          <button type="button" class="q-review-head" :aria-expanded="expandedQ.has(item.qid)" @click="toggleQuestion(item.qid)">
            <span class="q-chevron">{{ expandedQ.has(item.qid) ? '▾' : '▸' }}</span>
            <span class="q-no-sm">{{ item.index + 1 }}</span>
            <span class="tag">{{ item.typeLabel }}</span>
            <span v-if="item.brief" class="q-stem-brief" :title="item.brief">{{ item.brief }}</span>
            <span v-else class="muted mono">{{ item.qid }}</span>
            <span style="flex: 1"></span>
            <span class="q-answer-brief muted">作答：{{ item.summary }}</span>
            <span v-if="item.scoreDisplay" class="q-score-text">{{ item.scoreDisplay }}</span>
            <span class="verdict" :class="item.verdict.cls">{{ item.verdict.text }}</span>
          </button>

          <div v-if="expandedQ.has(item.qid)" class="q-review-body">
            <div v-if="item.paper?.stem" class="stem-plain">{{ item.paper.stem }}</div>
            <div v-else class="form-hint" style="margin-bottom: 8px">未包含题干内容</div>

            <!-- 选择 / 判断题 -->
            <div v-if="['single', 'multiple', 'judge'].includes(item.type)" class="answer-box" :class="item.stateClass">
              <div class="answer-line">
                <span class="muted">学生作答：</span>
                <strong>{{ studentDisplay(item) }}</strong>
                <span class="verdict" :class="item.verdict.cls">{{ item.verdict.text }}</span>
              </div>
              <div v-if="correctDisplay(item)" class="answer-correct">
                正确答案：<strong class="ok-text">{{ correctDisplay(item) }}</strong>
                <span v-if="item.type === 'multiple' && hasMultiplePartial" class="muted">（少选得一半分）</span>
              </div>
              <div v-if="optionRows(item).length" class="opt-list">
                <div
                  v-for="opt in optionRows(item)"
                  :key="opt.key"
                  class="opt-row"
                  :class="{ selected: opt.selected, correct: opt.correct, wrong: opt.selected && opt.correct === false }"
                >
                  <span class="opt-key">{{ optionKeyLabel(opt.key) }}</span>
                  <span class="opt-text">{{ opt.text }}</span>
                  <span v-if="opt.selected && opt.correct" class="badge ok">已选 · 正确</span>
                  <span v-else-if="opt.selected" class="badge" :class="{ err: opt.correct === false }">已选</span>
                  <span v-else-if="opt.correct" class="badge ok">正确答案</span>
                </div>
              </div>
            </div>

            <!-- 填空题 -->
            <div v-else-if="item.type === 'blank'" class="answer-box" :class="item.stateClass">
              <div v-if="item.score?.source === 'run_ok'" class="ok-text">运行结果与参考程序一致，按整题给分。</div>
              <template v-if="item.paper?.code_template">
                <div class="muted label-line">代码填空（已填入学生作答）：</div>
                <div class="code-template-review mono">
                  <template v-for="(seg, si) in blankSegments(item)" :key="si">
                    <span v-if="seg.kind === 'text'" v-html="highlightPython(seg.text || '')"></span>
                    <span v-else class="blank-fill" :class="blankClass(item, seg.blank || 0)">{{ rawBlank(item, seg.blank || 0) || '（空）' }}</span>
                  </template>
                </div>
              </template>
              <div v-if="blankRows(item).length" class="blank-list">
                <div v-for="row in blankRows(item)" :key="row.index" class="blank-row">
                  <span class="muted">第{{ row.index + 1 }}空：</span>
                  <strong :class="row.ok === true ? 'ok-text' : row.ok === false ? 'err-text' : ''">{{ row.value || '（空）' }}</strong>
                  <span v-if="row.ok === true" class="verdict ok">✓</span>
                  <span v-else-if="row.ok === false" class="verdict err">✗</span>
                  <span v-if="row.accept.length" class="muted blank-accept">参考答案：<span class="ok-text">{{ row.accept.join(' / ') }}</span></span>
                </div>
              </div>
              <div v-else class="answer-line">
                <span class="muted">学生作答：</span><strong>（未作答）</strong>
                <span class="verdict" :class="item.verdict.cls">{{ item.verdict.text }}</span>
              </div>
            </div>

            <!-- 程序题 -->
            <template v-else-if="item.type === 'program'">
              <div class="muted label-line">学生代码：</div>
              <pre v-if="programCode(item)" class="code-block"><code v-html="highlightPython(programCode(item))"></code></pre>
              <div v-else class="alert warn">未作答（代码为空）</div>
              <div v-if="item.paper?.reference" class="reference-box">
                <div class="muted">参考答案 / 评分要点：</div>
                <div class="reference-text">{{ item.paper.reference }}</div>
              </div>
            </template>

            <!-- 其他未知题型 -->
            <div v-else class="answer-box" :class="item.stateClass">
              <div class="answer-line">
                <span class="muted">学生作答：</span>
                <strong>{{ item.summary }}</strong>
                <span class="verdict" :class="item.verdict.cls">{{ item.verdict.text }}</span>
              </div>
            </div>

            <!-- 运行输出 -->
            <div v-if="hasRunInfo(item)" class="run-box">
              <div class="answer-line">
                <span class="muted">运行结果：</span>
                <span v-if="item.score.run_status" class="badge" :class="runStatusClass(item.score.run_status)">{{ runStatusLabel(item.score.run_status) }}</span>
                <span class="muted" style="font-size: 12px">题目运行输出（供核对）</span>
              </div>
              <template v-if="item.score.stdout">
                <div class="muted out-label">stdout：</div>
                <pre class="out-block">{{ item.score.stdout }}</pre>
              </template>
              <template v-if="item.score.stderr">
                <div class="muted out-label">stderr：</div>
                <pre class="out-block err-out">{{ item.score.stderr }}</pre>
              </template>
            </div>

            <div v-if="item.score?.comment" class="judge-message" :class="{ failed: item.verdict.state === 'pending' && item.verdict.cls === 'err' }">
              {{ item.score.comment }}
            </div>
            <div class="q-meta muted">
              题目编号 <span class="mono">{{ item.qid }}</span> · 判分方式：{{ sourceLabel(item) }}
            </div>
          </div>
        </div>

        <details class="raw-details">
          <summary>原始作答数据（JSON）</summary>
          <pre v-if="answerKeys.length">{{ JSON.stringify(detail.answers, null, 2) }}</pre>
          <div v-else class="form-hint" style="margin-top: 6px">无作答数据</div>
        </details>
      </template>
      <template #footer>
        <div style="display: flex; justify-content: flex-end">
          <n-button @click="showDetail = false">关闭</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { adminApi, fmtDateTime } from '../shared/api'
import { scoreText } from '../shared/csv'
import { highlightPython } from '../shared/highlight'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const rooms = ref<any[]>([])
const exams = ref<any[]>([])
const items = ref<any[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref('')
const filter = reactive({ school: '', roomId: '', sessionId: '', q: '', page: 1, pageSize: 50 })

const showDetail = ref(false)
const detail = ref<any>(null)
const detailLoading = ref(false)
const expandedQ = reactive(new Set<string>())

function roomName(r: any) {
  return (r && (r.room_name || r.room_id)) || ''
}
function roomLabel(r: any) {
  const school = (r && r.school) || ''
  const room = roomName(r)
  if (school && room) return school + ' / ' + room
  return room || school || '—'
}

const schoolOptions = computed(() => {
  const set = new Set<string>()
  for (const r of rooms.value) {
    if (r && r.school) set.add(r.school)
  }
  const list = [...set].sort((a, b) => a.localeCompare(b, 'zh-CN'))
  return [{ label: '全部学校', value: '' }, ...list.map((s) => ({ label: s, value: s }))]
})

const roomOptions = computed(() => {
  const list = rooms.value
    .filter((r) => !filter.school || (r.school || '') === filter.school)
    .map((r) => ({
      label: `${filter.school ? roomName(r) : roomLabel(r)}（${r.submission_count}）`,
      value: r.room_id,
    }))
  return [{ label: '全部机房', value: '' }, ...list]
})

const examOptions = computed(() => {
  const seen = new Set<string>()
  const opts: { label: string; value: string }[] = []
  for (const e of exams.value) {
    const sid = e.session_id || e.exam_id
    if (seen.has(sid)) continue
    seen.add(sid)
    let label = e.exam_title ? `${e.exam_title}（${e.exam_id}）` : e.exam_id
    if (e.session_name) label += ' · ' + e.session_name
    else if (sid !== e.exam_id) label += ' · ' + sid
    if (!filter.roomId && e.room_id) {
      label = (filter.school ? roomName(e) : roomLabel(e)) + ' / ' + label
    }
    opts.push({ label: `${label}（${e.submission_count}）`, value: sid })
  }
  return [{ label: '全部考试', value: '' }, ...opts]
})

const pages = computed(() => Math.max(1, Math.ceil(total.value / filter.pageSize)))
const detailTitle = computed(() => '提交详情 · ' + (detail.value ? detail.value.name || detail.value.exam_no : ''))
const answerKeys = computed(() => (detail.value && detail.value.answers ? Object.keys(detail.value.answers) : []))
const hasPaper = computed(() => !!(detail.value?.paper?.questions?.length))
const hasMultiplePartial = computed(() => !!detail.value?.paper?.multiple_partial)

type QItem = {
  qid: string
  paper: any | null
  score: any | null
  rawAnswer: any
  type: string
  maxScore: number
}
type Verdict = { state: string; text: string; cls: string }
type QCard = QItem & {
  index: number
  typeLabel: string
  brief: string
  summary: string
  verdict: Verdict
  scoreDisplay: string
  stateClass: string
}

function parseRaw(raw: any): any {
  if (typeof raw === 'string') {
    try {
      return JSON.parse(raw)
    } catch {
      return raw
    }
  }
  return raw
}

function zeroOf(v: any): boolean {
  if (v === null || v === undefined || v === '') return true
  const n = Number(v)
  return !isNaN(n) && Math.abs(n) < 1e-9
}

function qTypeLabel(t: string): string {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '填空题', program: '程序题' }
  return m[t] || t || '题目'
}

function stemBrief(q: any): string {
  const text = String(q?.stem || '')
    .replace(/\s+/g, ' ')
    .trim()
  return text.length > 60 ? text.slice(0, 60) + '…' : text
}

function rawAnswer(item: QItem): any {
  return parseRaw(item.rawAnswer)
}

function rawAnswerEmpty(item: QItem): boolean {
  const raw = rawAnswer(item)
  if (raw === null || raw === undefined) return true
  switch (item.type) {
    case 'single':
      return !raw.choice
    case 'multiple':
      return !Array.isArray(raw.choices) || raw.choices.filter((x: any) => String(x ?? '') !== '').length === 0
    case 'judge':
      return typeof raw.bool !== 'boolean'
    case 'blank': {
      const arr = Array.isArray(raw.blanks) ? raw.blanks : []
      return arr.every((x: any) => !String(x ?? '').trim())
    }
    case 'program':
      return !(typeof raw.code === 'string' ? raw.code : '').trim()
    default:
      if (typeof raw === 'object') return Object.keys(raw).length === 0
      return !String(raw).trim()
  }
}

function rawBlank(item: QItem, bi: number): string {
  const raw = rawAnswer(item)
  const arr = raw && Array.isArray(raw.blanks) ? raw.blanks : []
  const v = arr[bi]
  return typeof v === 'string' ? v : v === null || v === undefined ? '' : String(v)
}

function hasIndividualVerdict(item: QItem) {
  return !['void', 'full_credit', 'run_ok'].includes(item.score?.source) &&
    !['void', 'full_credit'].includes(item.paper?.scoring) && item.score?.score != null
}

function blankOk(item: QItem, b: any, v: string): boolean | null {
  if (!hasIndividualVerdict(item)) return null
  if (!b || !Array.isArray(b.accept) || b.accept.length === 0) return null
  const trim = b.trim !== false
  const val = trim ? String(v || '').trim() : String(v || '')
  for (const acc of b.accept) {
    const a = trim ? String(acc).trim() : String(acc)
    if (b.ignore_case ? val.toLowerCase() === a.toLowerCase() : val === a) return true
  }
  return false
}

function blankRows(item: QItem): { index: number; value: string; accept: string[]; ok: boolean | null }[] {
  const raw = rawAnswer(item)
  const rawBlanks = raw && Array.isArray(raw.blanks) ? raw.blanks : []
  const specs = item.paper && Array.isArray(item.paper.blanks) ? item.paper.blanks : []
  const n = Math.max(specs.length, rawBlanks.length)
  const out: { index: number; value: string; accept: string[]; ok: boolean | null }[] = []
  for (let i = 0; i < n; i++) {
    const spec = specs[i] || null
    const value = rawBlank(item, i)
    const accept = spec && Array.isArray(spec.accept) ? spec.accept.map((x: any) => String(x)) : []
    out.push({ index: i, value, accept, ok: spec ? blankOk(item, spec, value) : null })
  }
  return out
}

function blankClass(item: QItem, bi: number): string {
  const specs = item.paper && Array.isArray(item.paper.blanks) ? item.paper.blanks : []
  const spec = specs[bi]
  if (!spec) return ''
  const ok = blankOk(item, spec, rawBlank(item, bi))
  return ok === true ? 'ok' : ok === false ? 'err' : ''
}

function blankSegments(item: QItem): { kind: 'text' | 'blank'; text?: string; blank?: number }[] {
  const tpl: string = item.paper?.code_template || ''
  const specs = item.paper && Array.isArray(item.paper.blanks) ? item.paper.blanks : []
  const raw = rawAnswer(item)
  const rawBlanks = raw && Array.isArray(raw.blanks) ? raw.blanks : []
  const count = Math.max(specs.length, rawBlanks.length, 1)
  const out: { kind: 'text' | 'blank'; text?: string; blank?: number }[] = []
  const re = /\{\{\s*(\d+)\s*\}\}/g
  let last = 0
  let m: RegExpExecArray | null
  while ((m = re.exec(tpl)) !== null) {
    if (m.index > last) out.push({ kind: 'text', text: tpl.slice(last, m.index) })
    const n = Number(m[1])
    out.push({ kind: 'blank', blank: Math.min(Math.max(n - 1, 0), count - 1) })
    last = re.lastIndex
  }
  if (last < tpl.length) out.push({ kind: 'text', text: tpl.slice(last) })
  return out
}

function programCode(item: QItem): string {
  const raw = rawAnswer(item)
  return raw && typeof raw.code === 'string' ? raw.code : ''
}

function rawQuestionAnswer(q: any): any {
  if (!q) return null
  return parseRaw(q.answer)
}

function correctChoiceKeys(q: any): string[] {
  const a = rawQuestionAnswer(q)
  if (Array.isArray(a)) return a.map((x: any) => String(x)).filter(Boolean)
  if (typeof a === 'string' && a) return [a]
  return []
}

function correctJudge(q: any): boolean | null {
  const a = rawQuestionAnswer(q)
  if (typeof a === 'boolean') return a
  if (a === 'true') return true
  if (a === 'false') return false
  return null
}

function studentChoiceKeys(item: QItem): string[] {
  const raw = rawAnswer(item)
  if (!raw) return []
  if (item.type === 'single') return raw.choice ? [String(raw.choice)] : []
  if (item.type === 'multiple') {
    return Array.isArray(raw.choices) ? raw.choices.map((x: any) => String(x)).filter((x: string) => x !== '') : []
  }
  return []
}

function studentJudge(item: QItem): boolean | null {
  const raw = rawAnswer(item)
  return raw && typeof raw.bool === 'boolean' ? raw.bool : null
}

function optionText(item: QItem, key: string): string {
  const opts = item.paper && Array.isArray(item.paper.options) ? item.paper.options : []
  const o = opts.find((x: any) => String(x.key) === String(key))
  return o && o.text ? String(o.text) : ''
}

function formatChoiceKeys(item: QItem, keys: string[]): string {
  return keys
    .map((k) => {
      const t = optionText(item, k)
      return t ? `${k}. ${t}` : k
    })
    .join('；')
}

function studentDisplay(item: QItem): string {
  if (item.type === 'single' || item.type === 'multiple') {
    const keys = studentChoiceKeys(item)
    return keys.length ? formatChoiceKeys(item, keys) : '（未作答）'
  }
  if (item.type === 'judge') {
    const b = studentJudge(item)
    return b === null ? '（未作答）' : b ? '正确' : '错误'
  }
  return ''
}

function correctDisplay(item: QItem): string {
  if (!item.paper) return ''
  if (item.type === 'single' || item.type === 'multiple') {
    const keys = correctChoiceKeys(item.paper)
    return keys.length ? formatChoiceKeys(item, keys) : ''
  }
  if (item.type === 'judge') {
    const b = correctJudge(item.paper)
    return b === null ? '' : b ? '正确' : '错误'
  }
  return ''
}

function studentOptionKeys(item: QItem): string[] {
  if (item.type === 'judge') {
    const b = studentJudge(item)
    return b === null ? [] : [b ? 'true' : 'false']
  }
  return studentChoiceKeys(item)
}

function correctOptionKeys(item: QItem): string[] {
  if (item.type === 'judge') {
    const b = correctJudge(item.paper)
    return b === null ? [] : [b ? 'true' : 'false']
  }
  return correctChoiceKeys(item.paper)
}

function optionRows(item: QItem): { key: string; text: string; selected: boolean; correct: boolean | null }[] {
  let options: any[] = []
  if (item.type === 'judge') {
    options = item.paper?.options?.length ? item.paper.options : [{ key: 'true', text: '正确' }, { key: 'false', text: '错误' }]
  } else {
    options = item.paper && Array.isArray(item.paper.options) ? item.paper.options : []
  }
  if (!options.length) return []
  const selected = new Set(studentOptionKeys(item))
  const correct = new Set(correctOptionKeys(item))
  return options.map((o) => {
    const key = String(o?.key ?? '')
    return {
      key,
      text: String(o?.text ?? ''),
      selected: selected.has(key),
      correct: correct.size && hasIndividualVerdict(item) ? correct.has(key) : null,
    }
  })
}

function optionKeyLabel(key: string): string {
  if (key === 'true') return '✓'
  if (key === 'false') return '✗'
  return key
}

function answerSummary(item: QItem): string {
  const raw = rawAnswer(item)
  switch (item.type) {
    case 'single':
      return raw?.choice ? String(raw.choice) : '未作答'
    case 'multiple':
      return Array.isArray(raw?.choices) && raw.choices.length ? raw.choices.join('、') : '未作答'
    case 'judge': {
      const b = studentJudge(item)
      return b === null ? '未作答' : b ? '正确' : '错误'
    }
    case 'blank': {
      const vals = blankRows(item)
        .map((r) => r.value)
        .filter((v) => String(v).trim() !== '')
      return vals.length ? vals.join(' / ') : '未作答'
    }
    case 'program': {
      const code = programCode(item)
      if (!code.trim()) return '未作答'
      return `代码 ${code.split(/\r?\n/).length} 行`
    }
    default:
      if (rawAnswerEmpty(item)) return '未作答'
      try {
        const s = JSON.stringify(raw)
        return s.length > 28 ? s.slice(0, 28) + '…' : s
      } catch {
        return ''
      }
  }
}

function questionState(item: QItem): Verdict {
  const s = item.score
  const q = item.paper
  const type = item.type
  if (s?.source === 'void' || q?.scoring === 'void') return { state: 'void', text: '作废', cls: 'warn' }
  if (s?.source === 'full_credit' || q?.scoring === 'full_credit') return { state: 'full_credit', text: '全员给分', cls: 'info' }
  if (!s) {
    return rawAnswerEmpty(item)
      ? { state: 'empty', text: '未作答', cls: 'muted' }
      : { state: 'pending', text: '未评分', cls: 'warn' }
  }
  if (s.score === null || s.score === undefined) {
    if (s.run_status === 'error') return { state: 'pending', text: '判题异常', cls: 'err' }
    return { state: 'pending', text: '待判分', cls: 'warn' }
  }
  const earned = Number(s.score)
  const max = Number(s.max_score ?? q?.score ?? 0)
  if (rawAnswerEmpty(item) && earned <= 0) return { state: 'empty', text: '未作答', cls: 'muted' }
  if (max > 0 && earned >= max - 1e-6) {
    return { state: 'correct', text: type === 'program' ? '✓ 全部通过' : '✓ 答对', cls: 'ok' }
  }
  if (earned > 0) {
    return { state: 'partial', text: type === 'program' ? '◐ 部分通过' : '◐ 部分得分', cls: 'warn' }
  }
  return { state: 'wrong', text: type === 'program' ? '✗ 未通过' : '✗ 答错', cls: 'err' }
}

function stateBoxClass(state: string): string {
  if (state === 'correct') return 'ans-ok'
  if (state === 'partial') return 'ans-warn'
  if (state === 'wrong') return 'ans-err'
  return ''
}

function scoreDisplay(item: QItem): string {
  const q = item.paper
  const s = item.score
  if (q?.scoring === 'void' || s?.source === 'void') {
    const orig = Number(q?.score ?? 0)
    return orig > 0 ? `原 ${scoreText(orig)} 分` : ''
  }
  if (!s) {
    const max = Number(q?.score ?? 0)
    return max > 0 ? `— / ${scoreText(max)} 分` : '—'
  }
  const max = Number(s.max_score ?? q?.score ?? 0)
  const left = s.score === null || s.score === undefined ? '—' : scoreText(s.score)
  return `${left} / ${scoreText(max)} 分`
}

function sourceLabel(item: QItem): string {
  const s = item.score
  if (!s) return '未评分'
  const m: Record<string, string> = {
    objective: '自动判分',
    void: '作废',
    full_credit: '全员给分',
    run_ok: '运行全部通过',
    run_partial: '运行部分通过',
    run_fail: '运行未通过',
  }
  if (m[s.source]) return m[s.source]
  if (s.run_status) return runStatusLabel(s.run_status)
  return '—'
}

function runStatusLabel(s: string): string {
  const m: Record<string, string> = {
    success: '运行成功',
    failed: '运行失败',
    timeout: '运行超时',
    error: '运行错误',
    wrong_answer: '输出不一致',
  }
  return m[s] || s
}

function runStatusClass(s: string): string {
  if (s === 'success') return 'ok'
  if (s === 'timeout' || s === 'wrong_answer') return 'warn'
  return 'err'
}

function hasRunInfo(item: QItem): boolean {
  const s = item.score
  return !!(s && (s.run_status || s.stdout || s.stderr))
}

function buildItem(qid: string, paper: any | null, score: any | null, rawAnswerVal: any): QItem {
  const type = String(paper?.type || score?.qtype || '')
  const maxScore = score && score.max_score !== undefined && score.max_score !== null
    ? Number(score.max_score)
    : Number(paper?.score ?? 0)
  return { qid, paper, score, rawAnswer: rawAnswerVal, type, maxScore }
}

function decorate(base: QItem, index: number): QCard {
  const verdict = questionState(base)
  return {
    ...base,
    index,
    typeLabel: qTypeLabel(base.type),
    brief: stemBrief(base.paper),
    summary: answerSummary(base),
    verdict,
    scoreDisplay: scoreDisplay(base),
    stateClass: stateBoxClass(verdict.state),
  }
}

const questionCards = computed<QCard[]>(() => {
  const d = detail.value
  if (!d) return []
  const questions = Array.isArray(d.paper?.questions) ? d.paper.questions : []
  const scores = Array.isArray(d.scores) ? d.scores : []
  const answers = d.answers || {}
  const scoreMap = new Map<string, any>()
  for (const s of scores) {
    if (s && s.question_id) scoreMap.set(String(s.question_id), s)
  }
  const seen = new Set<string>()
  const base: QItem[] = []
  for (const q of questions) {
    if (!q || !q.id) continue
    const qid = String(q.id)
    if (seen.has(qid)) continue
    seen.add(qid)
    base.push(buildItem(qid, q, scoreMap.get(qid) || null, answers[qid]))
  }
  for (const s of scores) {
    if (!s || !s.question_id) continue
    const qid = String(s.question_id)
    if (seen.has(qid)) continue
    seen.add(qid)
    base.push(buildItem(qid, null, s, answers[qid]))
  }
  for (const qid of Object.keys(answers)) {
    if (seen.has(qid)) continue
    seen.add(qid)
    base.push(buildItem(qid, null, scoreMap.get(qid) || null, answers[qid]))
  }
  return base.map((item, i) => decorate(item, i))
})

const overview = computed(() => {
  const stats = { total: 0, correct: 0, partial: 0, wrong: 0, empty: 0, pending: 0, void: 0, full: 0, maxTotal: 0, hasMax: false }
  for (const item of questionCards.value) {
    stats.total++
    const st = item.verdict.state
    if (st === 'correct') stats.correct++
    else if (st === 'partial') stats.partial++
    else if (st === 'wrong') stats.wrong++
    else if (st === 'empty') stats.empty++
    else if (st === 'pending') stats.pending++
    else if (st === 'void') stats.void++
    else if (st === 'full_credit') stats.full++
    if (st !== 'void') {
      const m = Number(item.score?.max_score ?? item.paper?.score ?? 0)
      if (m > 0) {
        stats.maxTotal += m
        stats.hasMax = true
      }
    }
  }
  return stats
})

function toggleQuestion(qid: string) {
  if (expandedQ.has(qid)) expandedQ.delete(qid)
  else expandedQ.add(qid)
}
function expandAllQuestions() {
  for (const item of questionCards.value) expandedQ.add(item.qid)
}
function collapseAllQuestions() {
  expandedQ.clear()
}

async function loadRooms() {
  try {
    rooms.value = (await adminApi<any[]>('GET', '/api/admin/rooms')) || []
  } catch (e) {
    /* ignore */
  }
}

async function loadExams() {
  try {
    const params = new URLSearchParams()
    if (filter.school) params.set('school', filter.school)
    if (filter.roomId) params.set('room_id', filter.roomId)
    const url = '/api/admin/exams' + (params.toString() ? '?' + params.toString() : '')
    exams.value = (await adminApi<any[]>('GET', url)) || []
  } catch (e) {
    exams.value = []
  }
}

let listSeq = 0
let qTimer: any = null
async function fetchList() {
  const seq = ++listSeq
  loading.value = true
  try {
    const params = new URLSearchParams()
    if (filter.school) params.set('school', filter.school)
    if (filter.roomId) params.set('room_id', filter.roomId)
    if (filter.sessionId) params.set('session_id', filter.sessionId)
    const kw = (filter.q || '').trim()
    if (kw) params.set('q', kw)
    params.set('page', String(filter.page))
    params.set('page_size', String(filter.pageSize))
    const data = await adminApi<any>('GET', '/api/admin/submissions?' + params.toString())
    if (seq !== listSeq) return
    items.value = data.items || []
    total.value = data.total || 0
    error.value = ''
  } catch (e: any) {
    if (seq !== listSeq) return
    error.value = e.message || '加载失败'
    items.value = []
    total.value = 0
  } finally {
    if (seq === listSeq) loading.value = false
  }
}

async function onSchoolChange(v: string) {
  filter.school = v || ''
  filter.roomId = ''
  filter.sessionId = ''
  filter.page = 1
  await loadExams()
  await fetchList()
}

async function onRoomChange(v: string) {
  filter.roomId = v || ''
  filter.sessionId = ''
  filter.page = 1
  await loadExams()
  await fetchList()
}

async function onSessionChange(v: string) {
  filter.sessionId = v || ''
  filter.page = 1
  await fetchList()
}

async function query() {
  filter.page = 1
  await loadExams()
  await fetchList()
}

watch(
  () => filter.q,
  () => {
    clearTimeout(qTimer)
    qTimer = setTimeout(() => {
      filter.page = 1
      fetchList()
    }, 300)
  },
)

function onSearchEnter() {
  clearTimeout(qTimer)
  query()
}

async function reset() {
  filter.school = ''
  filter.roomId = ''
  filter.sessionId = ''
  filter.q = ''
  filter.page = 1
  await loadRooms()
  await loadExams()
  await fetchList()
}

function changePage(delta: number) {
  const next = filter.page + delta
  if (next < 1 || next > pages.value) return
  filter.page = next
  fetchList()
}

function downloadExport(kind: 'csv' | 'json') {
  const params = new URLSearchParams()
  if (filter.school) params.set('school', filter.school)
  if (filter.roomId) params.set('room_id', filter.roomId)
  if (filter.sessionId) params.set('session_id', filter.sessionId)
  if (filter.q) params.set('q', filter.q.trim())
  const url = `/api/admin/export/submissions.${kind}?` + params.toString()
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.appendChild(a)
  a.click()
  a.remove()
}

async function openDetail(id: number) {
  detail.value = null
  showDetail.value = true
  detailLoading.value = true
  expandedQ.clear()
  try {
    detail.value = await adminApi<any>('GET', `/api/admin/submissions/${id}`)
  } catch (e: any) {
    showDetail.value = false
    fb.error(e.message || '加载详情失败')
  } finally {
    detailLoading.value = false
  }
}

onMounted(async () => {
  await loadRooms()
  await loadExams()
  await fetchList()
})

onBeforeUnmount(() => clearTimeout(qTimer))
</script>

<style scoped>
.detail-headline { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; margin-bottom: 10px; }
.detail-name { font-size: 17px; font-weight: 700; line-height: 1.4; word-break: break-word; }
.detail-exam-no { font-size: 13px; font-weight: 400; margin-left: 6px; }
.detail-sub { font-size: 13px; margin-top: 2px; }
.detail-total { text-align: right; flex: none; }
.total-num { font-size: 24px; font-weight: 700; color: var(--primary); line-height: 1.2; white-space: nowrap; }
.total-max { font-size: 14px; font-weight: 500; color: var(--muted); }
.overview-chips { margin-bottom: 14px; }
.compact-kv { gap: 6px 18px; margin-bottom: 10px; }
.tech-details { margin-bottom: 14px; font-size: 13px; }
.tech-details summary { cursor: pointer; color: var(--muted); user-select: none; }
.tech-details summary:hover { color: var(--text); }

.q-toolbar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin: 4px 0 10px; }
.q-review { padding: 0; margin-bottom: 10px; overflow: hidden; }
.q-review-head { appearance: none; width: 100%; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; padding: 11px 14px; border: none; background: transparent; font-family: inherit; font-size: 14px; color: var(--text); text-align: left; cursor: pointer; }
.q-review-head:hover { background: #f8fafc; }
.q-review.open .q-review-head { background: #f8fafc; }
.q-chevron { width: 14px; color: var(--muted); font-size: 14px; flex: none; }
.q-stem-brief { min-width: 0; max-width: 46%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: #475569; font-size: 13px; }
.q-answer-brief { font-size: 12px; max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.q-score-text { font-size: 13px; white-space: nowrap; color: #475569; }
.q-review-body { padding: 12px 16px 14px; border-top: 1px solid var(--line); }
.q-no-sm { width: 22px; height: 22px; border-radius: 50%; background: var(--primary); color: #fff; font-size: 12px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; flex: none; }
.stem-plain { white-space: pre-wrap; word-break: break-word; line-height: 1.75; color: var(--text); margin-bottom: 10px; }
.answer-box { background: #f8fafc; border: 1px solid var(--line); border-radius: 8px; padding: 10px 12px; margin-top: 8px; }
.answer-box.ans-ok { background: #f0fdf4; border-color: #86efac; }
.answer-box.ans-warn { background: #fffbeb; border-color: #fcd34d; }
.answer-box.ans-err { background: #fef2f2; border-color: #fca5a5; }
.answer-line { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.answer-correct { margin-top: 4px; font-size: 13px; color: #475569; }
.ok-text { color: #15803d; }
.err-text { color: #b91c1c; }
.verdict { font-size: 12px; font-weight: 700; padding: 1px 8px; border-radius: 999px; white-space: nowrap; }
.verdict.ok { color: #15803d; background: #dcfce7; }
.verdict.warn { color: #b45309; background: #fef3c7; }
.verdict.err { color: #b91c1c; background: #fee2e2; }
.verdict.muted { color: #6b7280; background: #e5e7eb; }
.verdict.info { color: #1e40af; background: #dbeafe; }
.opt-list { margin-top: 10px; display: flex; flex-direction: column; gap: 6px; }
.opt-row { display: flex; align-items: flex-start; gap: 8px; padding: 7px 10px; border: 1px solid var(--line); border-radius: 8px; background: #fff; }
.opt-row.selected { border-color: #93c5fd; background: #eff6ff; }
.opt-row.correct { border-color: #86efac; background: #f0fdf4; }
.opt-row.wrong { border-color: #fca5a5; background: #fef2f2; }
.opt-key { flex: none; min-width: 22px; height: 22px; padding: 0 4px; border-radius: 6px; background: #e5e7eb; color: #374151; font-weight: 700; font-size: 12px; display: inline-flex; align-items: center; justify-content: center; }
.opt-text { flex: 1; min-width: 0; word-break: break-word; line-height: 1.6; }
.opt-row .badge { flex: none; margin-top: 2px; }
.label-line { margin-top: 10px; font-size: 13px; }
.code-template-review { white-space: pre-wrap; margin: 6px 0; line-height: 1.9; font-size: 15px; }
.blank-fill { display: inline-block; padding: 0 4px; margin: 0; border-radius: 4px; font-weight: 700; font-size: 15px; line-height: 1.5; vertical-align: baseline; background: #e0e7ff; color: #3730a3; border: 1px solid #c7d2fe; }
.blank-fill.ok { color: #15803d; background: #dcfce7; border-color: #86efac; }
.blank-fill.err { color: #b91c1c; background: #fee2e2; border-color: #fca5a5; }
.blank-list { display: flex; flex-direction: column; gap: 6px; margin-top: 6px; }
.blank-row { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.blank-accept { font-size: 13px; }
.reference-box { margin-top: 8px; padding: 8px 10px; border: 1px dashed var(--line); border-radius: 8px; background: #f8fafc; font-size: 13px; }
.reference-text { margin-top: 4px; white-space: pre-wrap; word-break: break-word; line-height: 1.7; }
.run-box { margin-top: 10px; padding: 8px 10px; border: 1px solid var(--line); border-radius: 8px; background: #f8fafc; }
.out-label { font-size: 12px; margin-top: 6px; }
.out-block { margin: 4px 0 0; max-height: 220px; }
.err-out { color: #fecaca; }
.judge-message { margin-top: 10px; color: var(--muted); overflow-wrap: anywhere; font-size: 13px; }
.judge-message.failed { color: var(--err); }
.q-meta { margin-top: 8px; font-size: 12px; }
.raw-details { margin-top: 14px; }
.raw-details summary { cursor: pointer; color: var(--muted); font-size: 13px; user-select: none; }
.raw-details summary:hover { color: var(--text); }
.raw-details pre { margin-top: 8px; }
</style>
