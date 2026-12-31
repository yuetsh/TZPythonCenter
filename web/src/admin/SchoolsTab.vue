<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>添加学校</h3>
      <div class="form-hint" style="margin-bottom: 12px">
        先添加学校，再在学校列表的对应学校下直接添加机房。教师机首次登录会从数据中心拉取学校与机房列表，用于选择本机学校和机房。
      </div>
      <div class="row">
        <n-input v-model:value="newSchoolName" placeholder="如：台州市第一职业技术学校" style="width: 320px; max-width: 100%" @keyup.enter="addSchool" />
        <n-button type="primary" :loading="busy" @click="addSchool">添加学校</n-button>
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <div>
          <h3>学校列表</h3>
          <div class="form-hint" style="margin-top: 2px">每个学校下直接维护机房；同一「学校 + 机房名称」视为同一个机房。</div>
        </div>
        <div class="row" style="gap: 8px; align-items: center">
          <span class="badge info">{{ schools.length }} 所学校 · {{ tokens.length }} 个机房</span>
          <n-input v-model:value="filterText" size="small" clearable placeholder="搜索学校或机房" style="width: 200px" />
          <n-button size="small" @click="load">刷新</n-button>
        </div>
      </div>

      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="schools.length === 0" class="empty">尚未添加学校，请先在上方添加学校</div>
      <div v-else-if="filteredSchools.length === 0" class="empty">没有匹配「{{ filterText }}」的学校或机房</div>
      <div v-else class="school-grid">
        <div v-for="sc in filteredSchools" :key="sc.name" class="school-card">
          <div class="school-head">
            <div class="school-avatar">{{ sc.name.slice(0, 1) }}</div>
            <div class="school-title">
              <div class="school-name" :title="sc.name">{{ sc.name }}</div>
              <div class="school-sub">{{ roomsOf(sc.name).length }} 个机房</div>
            </div>
            <div class="school-actions">
              <n-button size="tiny" quaternary @click="openSchoolEdit(sc.name)">编辑</n-button>
              <n-button size="tiny" quaternary type="error" @click="removeSchool(sc.name)">删除</n-button>
            </div>
          </div>
          <div class="school-body">
            <div class="room-chips">
              <div v-for="t in roomsOf(sc.name)" :key="t.id" class="room-chip">
                <span class="room-chip-name">{{ tokenRoomName(t) }}</span>
                <button class="icon-btn" type="button" title="编辑机房" aria-label="编辑机房" @click="openRoomEdit(t)">
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 20h9" /><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" /></svg>
                </button>
                <button class="icon-btn danger" type="button" title="删除机房" aria-label="删除机房" @click="removeRoom(t)">
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="3 6 5 6 21 6" /><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" /></svg>
                </button>
              </div>
              <span v-if="roomsOf(sc.name).length === 0" class="muted room-empty">暂无机房</span>
            </div>
          </div>
          <div class="school-foot">
            <n-input v-model:value="roomInputs[sc.name]" size="small" placeholder="机房名称，如 301" @keyup.enter="addRoom(sc.name)" />
            <n-button size="small" type="primary" secondary @click="addRoom(sc.name)">添加机房</n-button>
          </div>
        </div>

        <div v-for="o in filteredOrphans" :key="'orphan-' + o.school" class="school-card orphan">
          <div class="school-head">
            <div class="school-avatar warn">!</div>
            <div class="school-title">
              <div class="school-name">{{ o.school || '未归属学校' }}</div>
              <div class="school-sub">未在学校列表中登记 · {{ o.rooms.length }} 个机房</div>
            </div>
          </div>
          <div class="school-body">
            <div class="room-chips">
              <div v-for="t in o.rooms" :key="t.id" class="room-chip">
                <span class="room-chip-name">{{ tokenRoomName(t) }}</span>
                <button class="icon-btn" type="button" title="编辑机房" aria-label="编辑机房" @click="openRoomEdit(t)">
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 20h9" /><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" /></svg>
                </button>
                <button class="icon-btn danger" type="button" title="删除机房" aria-label="删除机房" @click="removeRoom(t)">
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="3 6 5 6 21 6" /><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" /></svg>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <n-modal v-model:show="showSchoolEdit" preset="card" title="编辑学校" style="max-width: 520px; width: calc(100% - 32px)">
      <div class="form-row">
        <label>学校名称</label>
        <div class="ctl">
          <n-input v-model:value="editSchoolName" @keyup.enter="saveSchoolEdit" />
        </div>
      </div>
      <div class="form-hint">修改后会同步更新该校机房及历史上报数据中的学校名称。</div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 10px">
          <n-button @click="showSchoolEdit = false">取消</n-button>
          <n-button type="primary" :loading="busy" @click="saveSchoolEdit">保存</n-button>
        </div>
      </template>
    </n-modal>

    <n-modal v-model:show="showRoomEdit" preset="card" title="编辑机房" style="max-width: 520px; width: calc(100% - 32px)">
      <div class="form-row">
        <label>所属学校</label>
        <div class="ctl">
          <n-input :value="editRoomSchool" disabled />
        </div>
      </div>
      <div class="form-row">
        <label>机房名称</label>
        <div class="ctl">
          <n-input v-model:value="editRoomName" @keyup.enter="saveRoomEdit" />
        </div>
      </div>
      <div class="form-hint">修改后会同步更新该机房历史上报数据的机房名称。</div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 10px">
          <n-button @click="showRoomEdit = false">取消</n-button>
          <n-button type="primary" :loading="busy" @click="saveRoomEdit">保存</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, onMounted } from 'vue'
import { adminApi } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const tokens = ref<any[]>([])
const schools = ref<any[]>([])
const roomInputs = reactive<Record<string, string>>({})
const newSchoolName = ref('')
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const filterText = ref('')

const showSchoolEdit = ref(false)
const editSchoolOld = ref('')
const editSchoolName = ref('')

const showRoomEdit = ref(false)
const editRoomId = ref(0)
const editRoomSchool = ref('')
const editRoomName = ref('')

function tokenRoomName(t: any) {
  return t.room_name || t.room_id || t.name || '—'
}

function roomSort(a: any, b: any) {
  return tokenRoomName(a).localeCompare(tokenRoomName(b), 'zh-CN', { numeric: true })
}

function roomsOf(school: string) {
  return tokens.value.filter((t) => (t.school || '') === school).sort(roomSort)
}

const orphans = computed(() => {
  const known = new Set(schools.value.map((s) => s.name))
  const map = new Map<string, any[]>()
  for (const t of tokens.value) {
    const sch = t.school || ''
    if (known.has(sch)) continue
    if (!map.has(sch)) map.set(sch, [])
    map.get(sch)!.push(t)
  }
  return [...map.entries()].map(([school, rooms]) => ({ school, rooms: [...rooms].sort(roomSort) }))
})

const query = computed(() => filterText.value.trim().toLowerCase())

const filteredSchools = computed(() => {
  const q = query.value
  if (!q) return schools.value
  return schools.value.filter(
    (sc) => sc.name.toLowerCase().includes(q) || roomsOf(sc.name).some((t) => tokenRoomName(t).toLowerCase().includes(q)),
  )
})

const filteredOrphans = computed(() => {
  const q = query.value
  if (!q) return orphans.value
  return orphans.value.filter(
    (o) => (o.school || '').toLowerCase().includes(q) || o.rooms.some((t) => tokenRoomName(t).toLowerCase().includes(q)),
  )
})

async function load() {
  loading.value = true
  try {
    const [ts, scs] = await Promise.all([adminApi<any[]>('GET', '/api/admin/tokens'), adminApi<any[]>('GET', '/api/admin/schools')])
    tokens.value = ts || []
    schools.value = scs || []
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

async function addSchool() {
  const name = newSchoolName.value.trim()
  if (!name) {
    fb.warn('请填写学校名称')
    return
  }
  busy.value = true
  try {
    await adminApi('POST', '/api/admin/schools', { name })
    newSchoolName.value = ''
    fb.ok('已添加学校')
    await load()
  } catch (e: any) {
    fb.error(e.message || '添加失败')
  } finally {
    busy.value = false
  }
}

function openSchoolEdit(name: string) {
  editSchoolOld.value = name
  editSchoolName.value = name
  showSchoolEdit.value = true
}

async function saveSchoolEdit() {
  const newName = editSchoolName.value.trim()
  if (!newName) {
    fb.warn('请填写学校名称')
    return
  }
  busy.value = true
  try {
    await adminApi('PUT', '/api/admin/schools/' + encodeURIComponent(editSchoolOld.value), { name: newName })
    showSchoolEdit.value = false
    fb.ok('已保存')
    await load()
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  } finally {
    busy.value = false
  }
}

async function removeSchool(name: string) {
  if (!(await fb.confirm(`确定删除学校「${name}」吗？该校下还有机房或上报数据时无法删除。`))) return
  try {
    await adminApi('DELETE', '/api/admin/schools/' + encodeURIComponent(name))
    fb.ok('已删除学校')
    await load()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

async function addRoom(school: string) {
  const room = (roomInputs[school] || '').trim()
  if (!room) {
    fb.warn('请填写机房名称')
    return
  }
  try {
    await adminApi('POST', '/api/admin/tokens', { school, room_name: room })
    roomInputs[school] = ''
    fb.ok('已添加机房')
    await load()
  } catch (e: any) {
    fb.error(e.message || '添加失败')
  }
}

function openRoomEdit(t: any) {
  editRoomId.value = Number(t.id)
  editRoomSchool.value = t.school || ''
  editRoomName.value = t.room_name || t.name || ''
  showRoomEdit.value = true
}

async function saveRoomEdit() {
  const r = editRoomName.value.trim()
  if (!r) {
    fb.warn('请填写机房名称')
    return
  }
  busy.value = true
  try {
    await adminApi('PUT', `/api/admin/tokens/${editRoomId.value}`, { school: editRoomSchool.value, room_name: r })
    showRoomEdit.value = false
    fb.ok('已保存')
    await load()
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  } finally {
    busy.value = false
  }
}

async function removeRoom(t: any) {
  if (!(await fb.confirm('删除后该机房的教师机将无法上报，确定删除？'))) return
  try {
    await adminApi('DELETE', `/api/admin/tokens/${t.id}`)
    fb.ok('已删除')
    await load()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

onMounted(load)
</script>

<style scoped>
.school-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(360px, 100%), 1fr));
  gap: 14px;
}
.school-card {
  display: flex;
  flex-direction: column;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 12px;
  overflow: hidden;
  transition: box-shadow .15s, border-color .15s;
}
.school-card:hover {
  border-color: #c7d2e4;
  box-shadow: 0 6px 20px rgba(15, 23, 42, .06);
}
.school-card.orphan { border-style: dashed; }
.school-head {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 14px 14px 10px;
}
.school-avatar {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  background: #eff6ff;
  color: var(--primary);
  font-weight: 700;
  font-size: 15px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex: none;
}
.school-avatar.warn { background: #fef3c7; color: var(--warn); }
.school-title { flex: 1; min-width: 0; }
.school-name {
  font-weight: 700;
  font-size: 15px;
  line-height: 1.35;
  word-break: break-all;
}
.school-sub { color: var(--muted); font-size: 12px; margin-top: 2px; }
.school-actions { display: flex; gap: 2px; flex: none; margin: -2px -4px 0 0; }
.school-body { flex: 1; padding: 0 14px 12px; }
.room-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.room-empty { font-size: 13px; }
.room-chip {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 3px 4px 3px 10px;
  background: #f8fafc;
  border: 1px solid var(--line);
  border-radius: 8px;
  font-size: 13px;
  line-height: 1.4;
  transition: background .12s, border-color .12s;
}
.room-chip:hover { background: #fff; border-color: #bfdbfe; }
.room-chip-name { font-weight: 600; margin-right: 2px; }
.icon-btn {
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: #64748b;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background .12s, color .12s;
}
.icon-btn:hover { background: #e2e8f0; color: var(--primary); }
.icon-btn.danger:hover { background: #fee2e2; color: var(--err); }
.school-foot {
  display: flex;
  gap: 8px;
  padding: 10px 14px;
  background: #f8fafc;
  border-top: 1px solid var(--line);
}
.school-foot .n-input { flex: 1; min-width: 0; }
@media (max-width: 900px) {
  .school-grid { grid-template-columns: 1fr; }
}
</style>
