<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="grid-stats" v-if="info">
      <div class="stat-card"><div class="num">{{ info.submissions }}</div><div class="lbl">上报记录数</div></div>
      <div class="stat-card"><div class="num">{{ info.rooms }}</div><div class="lbl">机房数</div></div>
      <div class="stat-card"><div class="num">{{ info.exams }}</div><div class="lbl">考试数</div></div>
      <div class="stat-card"><div class="num">{{ info.batches }}</div><div class="lbl">上报批次数</div></div>
      <div class="stat-card"><div class="num">{{ info.tokens }}</div><div class="lbl">已登记机房</div></div>
      <div class="stat-card"><div class="num small">{{ fmtDateTime(info.last_report_at) || '—' }}</div><div class="lbl">最近上报时间</div></div>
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
import { computed, ref, onMounted } from 'vue'
import { adminApi, fmtDateTime } from '../shared/api'
import BatchesTable from './BatchesTable.vue'

const info = ref<any>(null)
const rooms = ref<any[]>([])
const error = ref('')
const loading = ref(false)

function roomName(r: any) {
  return (r && (r.room_name || r.room_id)) || ''
}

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
    const [inf, rs] = await Promise.all([adminApi<any>('GET', '/api/admin/info'), adminApi<any[]>('GET', '/api/admin/rooms')])
    info.value = inf
    rooms.value = rs || []
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
