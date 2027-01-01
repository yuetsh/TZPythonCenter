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

    <n-modal v-model:show="showDetail" preset="card" :title="detailTitle" style="max-width: 920px; width: calc(100% - 32px)">
      <div v-if="detailLoading" class="empty">加载中…</div>
      <template v-else-if="detail">
        <div class="kv">
          <div><b>学校：</b>{{ detail.school || '—' }}</div>
          <div><b>机房：</b>{{ detail.room_name || detail.room_id }}</div>
          <div><b>教师：</b>{{ detail.teacher_name || '—' }}</div>
          <div><b>考试：</b>{{ (detail.exam_title || '') + (detail.exam_id ? '（' + detail.exam_id + '）' : '') }}</div>
          <div><b>场次：</b>{{ (detail.session_name || '—') + (detail.session_id ? '（' + detail.session_id + '）' : '') }}</div>
          <div><b>准考证号：</b>{{ detail.exam_no }}</div>
          <div><b>姓名：</b>{{ detail.name }}</div>
          <div><b>班级：</b>{{ detail.class_name || '—' }}</div>
          <div><b>总分：</b>{{ scoreText(detail.total_score) }}</div>
          <div><b>版本：</b>{{ detail.revision }}</div>
          <div><b>提交时间：</b>{{ fmtDateTime(detail.submitted_at) }}</div>
          <div><b>更新时间：</b>{{ fmtDateTime(detail.updated_at) }}</div>
          <div><b>首次上报：</b>{{ fmtDateTime(detail.first_received_at) }}</div>
          <div><b>最近上报：</b>{{ fmtDateTime(detail.last_received_at) }}</div>
          <div><b>来源 IP：</b>{{ detail.ip || '—' }}</div>
          <div><b>client_uuid：</b>{{ detail.client_uuid }}</div>
          <div><b>最近批次：</b>{{ detail.last_batch_id }}</div>
          <div><b>UA：</b>{{ detail.ua || '—' }}</div>
        </div>

        <h3>各题得分</h3>
        <div v-if="!detail.scores || !detail.scores.length" class="form-hint">无题目得分记录</div>
        <div v-for="(s, i) in detail.scores || []" :key="i" class="score-block">
          <div class="head">
            <b>{{ s.question_id }}</b>
            <span class="muted">题型：{{ s.qtype }}</span>
            <span v-if="s.source === 'void'" class="badge warn">作废</span>
            <template v-else>
              <span>得分：<b>{{ scoreText(s.score) }}</b> / {{ scoreText(s.max_score) }}</span>
              <span v-if="s.source === 'full_credit'" class="badge info">全员给分</span>
              <span v-else class="muted">来源：{{ s.source || '—' }}</span>
            </template>
            <span v-if="s.run_status" class="muted">运行：{{ s.run_status }}</span>
          </div>
          <div v-if="s.comment" style="margin-bottom: 6px">判分说明：{{ s.comment }}</div>
          <template v-if="s.stdout">
            <div class="muted">stdout</div>
            <pre>{{ s.stdout }}</pre>
          </template>
          <template v-if="s.stderr">
            <div class="muted">stderr</div>
            <pre>{{ s.stderr }}</pre>
          </template>
        </div>

        <h3>作答明细</h3>
        <div v-if="answerKeys.length === 0" class="form-hint">无作答内容</div>
        <div v-for="qid in answerKeys" :key="qid" class="answer-block">
          <div class="q">{{ qid }}</div>
          <pre>{{ JSON.stringify(detail.answers[qid], null, 2) }}</pre>
        </div>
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
