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
        <h3>学校列表</h3>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div class="form-hint" style="margin-bottom: 12px">每个学校下直接维护机房；同一「学校 + 机房名称」视为同一个机房。</div>

      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="schools.length === 0" class="empty">尚未添加学校，请先在上方添加学校</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th>学校</th><th>机房</th><th class="nowrap">创建时间</th><th>操作</th></tr>
          </thead>
          <tbody>
            <tr v-for="sc in schools" :key="sc.name">
              <td><b>{{ sc.name }}</b></td>
              <td>
                <div class="room-list">
                  <div v-for="t in roomsOf(sc.name)" :key="t.id" class="room-item">
                    <span class="room-name">{{ tokenRoomName(t) }}</span>
                    <span class="room-meta">最近使用：{{ fmtDateTime(t.last_used_at) || '—' }} · 创建：{{ fmtDateTime(t.created_at) || '—' }}</span>
                    <n-button size="small" @click="openRoomEdit(t)">编辑</n-button>
                    <n-button size="small" type="error" secondary @click="removeRoom(t)">删除</n-button>
                  </div>
                  <div v-if="roomsOf(sc.name).length === 0" class="muted">暂无机房</div>
                </div>
                <div class="room-add">
                  <n-input v-model:value="roomInputs[sc.name]" placeholder="机房名称，如 301" @keyup.enter="addRoom(sc.name)" />
                  <n-button size="small" type="primary" @click="addRoom(sc.name)">添加机房</n-button>
                </div>
              </td>
              <td class="nowrap">{{ fmtDateTime(sc.created_at) || '—' }}</td>
              <td class="nowrap">
                <div class="actions">
                  <n-button size="small" @click="openSchoolEdit(sc.name)">编辑</n-button>
                  <n-button size="small" type="error" secondary @click="removeSchool(sc.name)">删除</n-button>
                </div>
              </td>
            </tr>
            <tr v-for="o in orphans" :key="'orphan-' + o.school">
              <td><b>{{ o.school || '未归属学校' }}</b></td>
              <td>
                <div class="room-list">
                  <div v-for="t in o.rooms" :key="t.id" class="room-item">
                    <span class="room-name">{{ tokenRoomName(t) }}</span>
                    <span class="room-meta">最近使用：{{ fmtDateTime(t.last_used_at) || '—' }} · 创建：{{ fmtDateTime(t.created_at) || '—' }}</span>
                    <n-button size="small" @click="openRoomEdit(t)">编辑</n-button>
                    <n-button size="small" type="error" secondary @click="removeRoom(t)">删除</n-button>
                  </div>
                </div>
              </td>
              <td class="nowrap">—</td>
              <td class="nowrap">—</td>
            </tr>
          </tbody>
        </table>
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
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const tokens = ref<any[]>([])
const schools = ref<any[]>([])
const roomInputs = reactive<Record<string, string>>({})
const newSchoolName = ref('')
const loading = ref(false)
const busy = ref(false)
const error = ref('')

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

function roomsOf(school: string) {
  return tokens.value.filter((t) => (t.school || '') === school)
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
  return [...map.entries()].map(([school, rooms]) => ({ school, rooms }))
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
