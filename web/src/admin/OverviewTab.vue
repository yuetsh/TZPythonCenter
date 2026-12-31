<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="grid-stats" v-if="info">
      <div class="stat-card"><div class="num">{{ info.schools }}</div><div class="lbl">学校数</div></div>
      <div class="stat-card"><div class="num">{{ info.classes }}</div><div class="lbl">班级数</div></div>
      <div class="stat-card"><div class="num">{{ info.students }}</div><div class="lbl">学生数</div></div>
      <div class="stat-card"><div class="num">{{ info.teachers }}</div><div class="lbl">教师数</div></div>
      <div class="stat-card"><div class="num">{{ info.reported_students }}</div><div class="lbl">已上报学生</div></div>
      <div class="stat-card"><div class="num">{{ info.students - info.reported_students }}</div><div class="lbl">未上报学生</div></div>
      <div class="stat-card"><div class="num">{{ pct(info.reported_students, info.students) }}</div><div class="lbl">学生上报率</div></div>
      <div class="stat-card"><div class="num">{{ info.submissions }}</div><div class="lbl">上报记录数</div></div>
      <div class="stat-card"><div class="num">{{ info.rooms }}</div><div class="lbl">机房数</div></div>
      <div class="stat-card"><div class="num">{{ info.exams }}</div><div class="lbl">考试数</div></div>
      <div class="stat-card"><div class="num">{{ info.batches }}</div><div class="lbl">上报批次数</div></div>
      <div class="stat-card"><div class="num">{{ info.tokens }}</div><div class="lbl">已登记机房</div></div>
      <div class="stat-card"><div class="num small">{{ fmtDateTime(info.last_report_at) || '—' }}</div><div class="lbl">最近上报时间</div></div>
    </div>

    <div class="panel" v-if="info">
      <div class="panel-title-row">
        <h3>各学校学生上报情况</h3>
      </div>
      <div class="table-wrap">
        <table>
          <thead>
            <tr><th>学校</th><th>班级数</th><th>学生数</th><th>已上报</th><th>未上报</th><th>上报率</th></tr>
          </thead>
          <tbody>
            <tr v-for="s in schoolStats" :key="s.school">
              <td><b>{{ schoolLabel(s.school) }}</b></td>
              <td>{{ classCountBySchool.get(s.school) || 0 }}</td>
              <td>{{ s.students }}</td>
              <td>{{ s.reported }}</td>
              <td>{{ s.unreported }}</td>
              <td>{{ pct(s.reported, s.students) }}</td>
            </tr>
            <tr v-if="schoolStats.length === 0"><td colspan="6" class="empty">暂无名单数据</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <div>
          <h3>班级上报情况</h3>
          <div class="form-hint" style="margin-top: 2px">按学校 + 班级统计学生名单与已上报人数；点击下方明细可按班级、姓名查看个人。</div>
        </div>
        <div class="row" style="gap: 8px; align-items: center">
          <span class="badge info">{{ classGroups.length }} 个班级</span>
        </div>
      </div>
      <div class="toolbar">
        <n-select v-model:value="filterSchool" :options="schoolOptions" style="width: 240px" />
        <span class="grow"></span>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th>学校</th><th>班级</th><th>学生数</th><th>已上报</th><th>未上报</th><th>上报率</th></tr>
          </thead>
          <tbody>
            <tr v-for="c in classGroups" :key="c.key">
              <td><b>{{ schoolLabel(c.school) }}</b></td>
              <td>{{ c.className || '—' }}</td>
              <td>{{ c.students }}</td>
              <td>{{ c.reported }}</td>
              <td>{{ c.students - c.reported }}</td>
              <td>{{ pct(c.reported, c.students) }}</td>
            </tr>
            <tr v-if="classGroups.length === 0"><td colspan="6" class="empty">暂无学生名单</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <div>
          <h3>学生上报明细</h3>
          <div class="form-hint" style="margin-top: 2px">按准考证号匹配上报记录，多场次考试只标记为已上报一次。</div>
        </div>
        <div class="row" style="gap: 8px; align-items: center">
          <span class="badge info">{{ filteredStudents.length }} 人 · 已上报 {{ filteredReportedCount }}</span>
        </div>
      </div>
      <div class="toolbar">
        <n-select v-model:value="filterSchool" :options="schoolOptions" style="width: 200px" />
        <n-select v-model:value="filterClass" :options="classOptions" style="width: 160px" />
        <n-select v-model:value="filterState" :options="stateOptions" style="width: 130px" />
        <n-input v-model:value="filterQuery" placeholder="姓名 / 准考证号" clearable style="width: 200px" />
        <span class="grow"></span>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="statusRows.length === 0" class="empty">暂无学生名单</div>
      <div v-else-if="filteredStudents.length === 0" class="empty">没有符合条件的学生</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th>学校</th><th>班级</th><th>姓名</th><th>准考证号</th><th>状态</th><th>最近上报时间</th></tr>
          </thead>
          <tbody>
            <tr v-for="(r, idx) in pagedStudents" :key="idx">
              <td><b>{{ schoolLabel(r.school) }}</b></td>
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
      <div v-if="!loading && filteredStudents.length > 0" class="pagination">
        <span>共 {{ filteredStudents.length }} 人，第 {{ page }} / {{ pages }} 页</span>
        <n-button size="small" :disabled="page <= 1" @click="page--">上一页</n-button>
        <n-button size="small" :disabled="page >= pages" @click="page++">下一页</n-button>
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
            <tr><th>学校</th><th>机房</th><th>提交记录数</th><th>考试数</th><th>最近上报时间</th></tr>
          </thead>
          <tbody>
            <template v-for="g in groups" :key="g.school">
              <tr v-for="(r, idx) in g.rooms" :key="r.room_id">
                <td v-if="idx === 0" class="school-cell" :rowspan="g.rooms.length"><b>{{ g.school }}</b></td>
                <td>{{ roomName(r) || '—' }}</td>
                <td>{{ r.submission_count }}</td>
                <td>{{ r.exam_count }}</td>
                <td>{{ fmtDateTime(r.last_received_at) }}</td>
              </tr>
            </template>
            <tr v-if="groups.length === 0"><td colspan="5" class="empty">暂无上报数据</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="panel" v-if="info">
      <h3>最近上报批次</h3>
      <BatchesTable :list="info.recent_batches || []" />
    </div>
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

const filterSchool = ref<string>(ALL)
const filterClass = ref<string>(ALL)
const filterState = ref<string>('all')
const filterQuery = ref('')
const page = ref(1)

const stateOptions = [
  { label: '全部状态', value: 'all' },
  { label: '已上报', value: 'reported' },
  { label: '未上报', value: 'unreported' },
]

function roomName(r: any) {
  return (r && (r.room_name || r.room_id)) || ''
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

const schoolOptions = computed(() => {
  const names = new Set<string>()
  for (const s of info.value?.school_student_stats || []) if (s.school) names.add(s.school)
  for (const r of statusRows.value) if (r.school) names.add(r.school)
  const sorted = [...names].sort((a, b) => a.localeCompare(b, 'zh-CN'))
  return [{ label: '全部学校', value: ALL }, ...sorted.map((name) => ({ label: name, value: name }))]
})

const statusBySchool = computed(() => {
  if (filterSchool.value === ALL) return statusRows.value
  return statusRows.value.filter((r) => (r.school || '') === filterSchool.value)
})

const classOptions = computed(() => {
  const names = new Set<string>()
  for (const r of statusBySchool.value) names.add(r.class_name || '')
  const sorted = [...names].sort((a, b) => a.localeCompare(b, 'zh-CN', { numeric: true }))
  return [
    { label: '全部班级', value: ALL },
    ...sorted.map((name) => ({ label: name || '未分班', value: name })),
  ]
})

const classGroups = computed(() => {
  const map = new Map<string, { key: string; school: string; className: string; students: number; reported: number }>()
  for (const r of statusBySchool.value) {
    const school = r.school || ''
    const className = r.class_name || ''
    const key = school + '\x00' + className
    let g = map.get(key)
    if (!g) {
      g = { key, school, className, students: 0, reported: 0 }
      map.set(key, g)
    }
    g.students++
    if (r.reported) g.reported++
  }
  const out = [...map.values()]
  out.sort((a, b) => {
    if (a.school !== b.school) return a.school.localeCompare(b.school, 'zh-CN')
    return a.className.localeCompare(b.className, 'zh-CN', { numeric: true })
  })
  return out
})

const filteredStudents = computed(() => {
  const q = filterQuery.value.trim().toLowerCase()
  return statusBySchool.value
    .filter((r) => filterClass.value === ALL || (r.class_name || '') === filterClass.value)
    .filter((r) => {
      if (filterState.value === 'reported') return !!r.reported
      if (filterState.value === 'unreported') return !r.reported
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

watch([filterSchool], () => {
  filterClass.value = ALL
  page.value = 1
})
watch([filterClass, filterState, filterQuery], () => {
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
