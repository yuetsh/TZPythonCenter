<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="grid-stats" v-if="info">
      <div class="stat-card">
        <div class="num">{{ info.schools }}<span class="num-sub"> / {{ info.classes }}</span></div>
        <div class="lbl">学校数 / 班级数</div>
      </div>
      <div class="stat-card"><div class="num">{{ info.students }}</div><div class="lbl">学生数</div></div>
      <div class="stat-card"><div class="num">{{ info.teachers }}</div><div class="lbl">教师数</div></div>
      <div class="stat-card">
        <div class="num">{{ info.reported_students }}<span class="num-sub"> / {{ info.students }}</span></div>
        <div class="lbl">已上报 / 学生总数 · 上报率 {{ pct(info.reported_students, info.students) }} · 未上报 {{ info.students - info.reported_students }}</div>
      </div>
      <div class="stat-card">
        <div class="num">{{ info.submissions }}</div>
        <div class="lbl">上报记录数 · 考试 {{ info.exams }} 场 · 批次 {{ info.batches }} 次</div>
      </div>
      <div class="stat-card"><div class="num">{{ info.rooms }}</div><div class="lbl">机房数</div></div>
      <div class="stat-card"><div class="num small">{{ fmtDateTime(info.last_report_at) || '—' }}</div><div class="lbl">最近上报时间</div></div>
    </div>

    <div class="panel" v-if="info">
      <div class="panel-title-row">
        <div>
          <h3>各学校学生上报情况</h3>
          <div class="form-hint" style="margin-top: 2px">点击“查看详情”可查看该校各班级及每名学生的上报情况。</div>
        </div>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="loading && statusRows.length === 0" class="empty">加载中…</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th style="width: 56px">序号</th><th>学校</th><th>班级数</th><th>学生数</th><th>已上报</th><th>未上报</th><th>上报率</th><th>操作</th></tr>
          </thead>
          <tbody>
            <tr v-for="(s, idx) in schoolStats" :key="s.school">
              <td class="muted">{{ idx + 1 }}</td>
              <td><b>{{ schoolLabel(s.school) }}</b></td>
              <td>{{ classCountBySchool.get(s.school) || 0 }}</td>
              <td>{{ s.students }}</td>
              <td>{{ s.reported }}</td>
              <td>{{ s.unreported }}</td>
              <td>{{ pct(s.reported, s.students) }}</td>
              <td class="nowrap">
                <n-button size="small" @click="openDetail(s.school)">查看详情</n-button>
              </td>
            </tr>
            <tr v-if="schoolStats.length === 0"><td colspan="8" class="empty">暂无名单数据</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <h3>各学校机房汇总</h3>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th style="width: 56px">序号</th><th>学校</th><th>机房</th><th>提交记录数</th><th>考试数</th><th>最近上报时间</th></tr>
          </thead>
          <tbody>
            <template v-for="(g, gi) in groups" :key="g.school">
              <tr v-for="(r, idx) in g.rooms" :key="r.room_id">
                <td class="muted">{{ roomRowNo(gi, idx) }}</td>
                <td v-if="idx === 0" class="school-cell" :rowspan="g.rooms.length"><b>{{ g.school }}</b></td>
                <td>{{ roomName(r) || '—' }}</td>
                <td>{{ r.submission_count }}</td>
                <td>{{ r.exam_count }}</td>
                <td>{{ fmtDateTime(r.last_received_at) }}</td>
              </tr>
            </template>
            <tr v-if="groups.length === 0"><td colspan="6" class="empty">暂无上报数据</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="panel" v-if="info">
      <h3>最近上报批次</h3>
      <BatchesTable :list="info.recent_batches || []" />
    </div>

    <n-modal
      v-model:show="showDetail"
      preset="card"
      :title="schoolLabel(detailSchool) + ' · 学生上报详情'"
      style="max-width: 1080px; width: calc(100% - 32px)"
    >
      <div class="panel-title-row" style="margin-bottom: 10px">
        <div class="row" style="gap: 8px; align-items: center; flex-wrap: wrap">
          <span class="badge info">{{ detailRows.length }} 人 · {{ detailReportedCount }} 人已上报</span>
          <span class="badge" :class="detailRows.length && detailReportedCount < detailRows.length ? 'warn' : 'ok'">
            上报率 {{ pct(detailReportedCount, detailRows.length) }}
          </span>
        </div>
      </div>

      <h4 style="margin: 0 0 8px">班级上报情况</h4>
      <div v-if="classGroups.length === 0" class="empty">暂无学生名单</div>
      <div v-else class="table-wrap" style="margin-bottom: 16px">
        <table>
          <thead>
            <tr><th style="width: 56px">序号</th><th>班级</th><th>学生数</th><th>已上报</th><th>未上报</th><th>上报率</th></tr>
          </thead>
          <tbody>
            <tr
              v-for="(c, idx) in classGroups"
              :key="c.className"
              :style="{ cursor: 'pointer', background: detailClass === c.className ? '#f0f9f4' : '' }"
              title="点击筛选下方学生明细"
              @click="detailClass = detailClass === c.className ? ALL : c.className"
            >
              <td class="muted">{{ idx + 1 }}</td>
              <td><b>{{ c.className || '未分班' }}</b></td>
              <td>{{ c.students }}</td>
              <td>{{ c.reported }}</td>
              <td>{{ c.students - c.reported }}</td>
              <td>{{ pct(c.reported, c.students) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="panel-title-row" style="margin-bottom: 8px">
        <h4 style="margin: 0">学生上报明细</h4>
        <div class="row" style="gap: 8px; align-items: center">
          <span class="badge info">{{ filteredStudents.length }} 人 · 已上报 {{ filteredReportedCount }}</span>
        </div>
      </div>
      <div class="form-hint" style="margin-bottom: 10px">按准考证号匹配上报记录，多场次考试只标记为已上报一次。</div>
      <div class="toolbar">
        <n-select v-model:value="detailClass" :options="classOptions" style="width: 160px" />
        <n-select v-model:value="detailState" :options="stateOptions" style="width: 130px" />
        <n-input v-model:value="detailQuery" placeholder="姓名 / 准考证号" clearable style="width: 200px" />
      </div>
      <div v-if="detailRows.length === 0" class="empty">暂无学生名单</div>
      <div v-else-if="filteredStudents.length === 0" class="empty">没有符合条件的学生</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th style="width: 56px">序号</th><th>班级</th><th>姓名</th><th>准考证号</th><th>状态</th><th>最近上报时间</th></tr>
          </thead>
          <tbody>
            <tr v-for="(r, idx) in pagedStudents" :key="idx">
              <td class="muted">{{ (page - 1) * PAGE_SIZE + idx + 1 }}</td>
              <td>{{ r.class_name || '—' }}</td>
              <td>{{ r.name || '—' }}</td>
              <td class="mono">{{ r.exam_no || '—' }}</td>
              <td>
                <span v-if="r.reported" class="badge ok">已上报</span>
                <span v-else class="badge warn">未上报</span>
              </td>
              <td>{{ fmtDateTime(r.last_reported_at) || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="filteredStudents.length > 0" class="pagination">
        <span>共 {{ filteredStudents.length }} 人，第 {{ page }} / {{ pages }} 页</span>
        <n-button size="small" :disabled="page <= 1" @click="page--">上一页</n-button>
        <n-button size="small" :disabled="page >= pages" @click="page++">下一页</n-button>
      </div>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, onMounted } from 'vue'
import { adminApi, fmtDateTime } from '../shared/api'
import BatchesTable from './BatchesTable.vue'

const ALL = '__all__'
const PAGE_SIZE = 50

const info = ref<any>(null)
const rooms = ref<any[]>([])
const statusRows = ref<any[]>([])
const error = ref('')
const loading = ref(false)

const showDetail = ref(false)
const detailSchool = ref('')
const detailClass = ref<string>(ALL)
const detailState = ref('all')
const detailQuery = ref('')
const page = ref(1)

const stateOptions = [
  { label: '全部状态', value: 'all' },
  { label: '已上报', value: 'reported' },
  { label: '未上报', value: 'unreported' },
]

function roomName(r: any) {
  return (r && (r.room_name || r.room_id)) || ''
}

function roomRowNo(groupIndex: number, rowIndex: number) {
  let n = 0
  for (let i = 0; i < groupIndex; i++) n += (groups.value[i]?.rooms?.length || 0)
  return n + rowIndex + 1
}

function schoolLabel(school: string) {
  return school || '未归属学校'
}

function pct(reported: number, total: number) {
  if (!total) return '—'
  return (Math.round((reported / total) * 1000) / 10).toFixed(1) + '%'
}

const schoolStats = computed<any[]>(() => {
  const list = [...(info.value?.school_student_stats || [])]
  list.sort((a, b) => String(a.school || '').localeCompare(String(b.school || ''), 'zh-CN'))
  return list
})

const classCountBySchool = computed(() => {
  const map = new Map<string, Set<string>>()
  for (const r of statusRows.value) {
    if (!r.class_name) continue
    const sch = r.school || ''
    let set = map.get(sch)
    if (!set) {
      set = new Set()
      map.set(sch, set)
    }
    set.add(r.class_name)
  }
  const out = new Map<string, number>()
  for (const [sch, set] of map) out.set(sch, set.size)
  return out
})

const detailRows = computed(() =>
  statusRows.value.filter((r) => (r.school || '') === (detailSchool.value || '')),
)

const detailReportedCount = computed(() => detailRows.value.filter((r) => r.reported).length)

const classOptions = computed(() => {
  const names = new Set<string>()
  for (const r of detailRows.value) names.add(r.class_name || '')
  const sorted = [...names].sort((a, b) => a.localeCompare(b, 'zh-CN', { numeric: true }))
  return [
    { label: '全部班级', value: ALL },
    ...sorted.map((name) => ({ label: name || '未分班', value: name })),
  ]
})

const classGroups = computed(() => {
  const map = new Map<string, { className: string; students: number; reported: number }>()
  for (const r of detailRows.value) {
    const className = r.class_name || ''
    let g = map.get(className)
    if (!g) {
      g = { className, students: 0, reported: 0 }
      map.set(className, g)
    }
    g.students++
    if (r.reported) g.reported++
  }
  const out = [...map.values()]
  out.sort((a, b) => a.className.localeCompare(b.className, 'zh-CN', { numeric: true }))
  return out
})

const filteredStudents = computed(() => {
  const q = detailQuery.value.trim().toLowerCase()
  return detailRows.value
    .filter((r) => detailClass.value === ALL || (r.class_name || '') === detailClass.value)
    .filter((r) => {
      if (detailState.value === 'reported') return !!r.reported
      if (detailState.value === 'unreported') return !r.reported
      return true
    })
    .filter((r) => {
      if (!q) return true
      return [r.name, r.exam_no, r.class_name].some((v) => String(v || '').toLowerCase().includes(q))
    })
})

const filteredReportedCount = computed(() => filteredStudents.value.filter((r) => r.reported).length)
const pages = computed(() => Math.max(1, Math.ceil(filteredStudents.value.length / PAGE_SIZE)))
const pagedStudents = computed(() => filteredStudents.value.slice((page.value - 1) * PAGE_SIZE, page.value * PAGE_SIZE))

function openDetail(school: string) {
  detailSchool.value = school || ''
  detailClass.value = ALL
  detailState.value = 'all'
  detailQuery.value = ''
  page.value = 1
  showDetail.value = true
}

watch([detailClass, detailState, detailQuery], () => {
  page.value = 1
})
watch(pages, (p) => {
  if (page.value > p) page.value = p
})

const groups = computed(() => {
  const map = new Map<string, { school: string; rooms: any[] }>()
  for (const r of rooms.value) {
    const sch = (r && r.school) || '未填写学校'
    let g = map.get(sch)
    if (!g) {
      g = { school: sch, rooms: [] }
      map.set(sch, g)
    }
    g.rooms.push(r)
  }
  const out = [...map.values()]
  out.sort((a, b) => a.school.localeCompare(b.school, 'zh-CN'))
  for (const g of out) {
    g.rooms.sort((a, b) => roomName(a).localeCompare(roomName(b), 'zh-CN'))
  }
  return out
})

async function load() {
  loading.value = true
  try {
    const [inf, rs, st] = await Promise.all([
      adminApi<any>('GET', '/api/admin/info'),
      adminApi<any[]>('GET', '/api/admin/rooms'),
      adminApi<any[]>('GET', '/api/admin/student-report-status'),
    ])
    info.value = inf
    rooms.value = rs || []
    statusRows.value = st || []
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
