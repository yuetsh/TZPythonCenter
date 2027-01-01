<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>上传{{ label }}</h3>
      <div class="form-hint" style="margin-bottom: 12px">
        上传 <b>.csv</b>、<b>.json</b> 或 <b>.xlsx</b> {{ label }}文件（单个文件 ≤ 10 MB；{{ note }}）。
        <template v-if="isTeacher">
          教师名单库全局共享，不按学校分存；上传后各校教师机可在管理台「{{ pullPath }}」中拉取，导入时按「学校」列只保留本校教师。
        </template>
        <template v-else>
          名单按学校维护，上传后该校教师机可在管理台「{{ pullPath }}」中拉取并导入本机名单。
        </template>
      </div>
      <div class="row" style="gap: 12px; flex-wrap: wrap; align-items: center">
        <n-select
          v-if="!isTeacher"
          v-model:value="uploadSchool"
          :options="uploadSchoolOptions"
          :disabled="schools.length === 0"
          placeholder="选择所属学校"
          style="width: 280px; max-width: 100%"
        />
        <n-button type="primary" :loading="uploading" :disabled="uploading || (!isTeacher && (schools.length === 0 || !uploadSchool))" @click="triggerUpload">
          {{ uploading ? '上传中…' : '上传名单' }}
        </n-button>
        <span class="muted">{{ uploadHint }}</span>
        <input ref="fileInput" type="file" accept=".csv,.json,.xlsx,text/csv,application/json,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" style="display: none" @change="onFileChange" />
      </div>
      <div v-if="!isTeacher && schools.length === 0" class="form-hint" style="margin-top: 10px">
        尚未添加学校，请先到「学校与机房」添加学校后再上传名单。
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <div>
          <h3>{{ label }}列表</h3>
          <div class="form-hint" style="margin-top: 2px">按学校、班级查看已同步的{{ isTeacher ? '教师' : '学生' }}名单；同名名单重复上传会保留多份，可在“名单文件”中管理。</div>
        </div>
        <div class="row" style="gap: 8px; align-items: center">
          <span class="badge info">{{ filteredEntries.length }} 人<template v-if="classCount > 0"> · {{ classCount }} 个班级</template></span>
          <n-button size="small" type="primary" @click="openCreate">新增{{ entryLabel }}</n-button>
          <n-button size="small" @click="openFiles">名单文件（{{ list.length }}）</n-button>
        </div>
      </div>

      <div class="toolbar">
        <n-select v-model:value="filterSchool" :options="filterSchoolOptions" style="width: 240px" />
        <n-select v-if="showClass" v-model:value="filterClass" :options="filterClassOptions" style="width: 180px" />
        <n-input v-model:value="filterQuery" placeholder="姓名 / 准考证号 / 班级" clearable style="width: 220px" />
        <span class="grow"></span>
        <template v-if="selectedIds.size > 0">
          <span class="muted">已选 {{ selectedIds.size }} 人</span>
          <n-button v-if="!allFilteredSelected" size="small" @click="selectAllFiltered">全选筛选结果（{{ filteredEntries.length }}）</n-button>
          <n-button size="small" @click="clearSelection">取消选择</n-button>
          <n-button size="small" type="error" :loading="batchDeleting" :disabled="batchDeleting" @click="removeSelected">批量删除</n-button>
        </template>
        <n-button size="small" @click="load">刷新</n-button>
      </div>

      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="list.length === 0" class="empty">{{ label }}库为空，点击上方“上传名单”添加</div>
      <div v-else-if="filteredEntries.length === 0" class="empty">没有符合条件的{{ label }}</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th style="width: 36px">
                <n-checkbox :checked="pageAllChecked" :indeterminate="pageSomeChecked" @update:checked="togglePage" />
              </th>
              <th style="width: 56px">序号</th>
              <th>学校</th>
              <th v-if="showClass">班级</th>
              <th>姓名</th>
              <th v-if="showExamNo">准考证号</th>
              <th v-if="showRoom">机房</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(e, idx) in pagedEntries" :key="e.id || idx" :class="{ selected: selectedIds.has(e.id) }">
              <td>
                <n-checkbox :checked="selectedIds.has(e.id)" @update:checked="(v) => toggleOne(e.id, !!v)" />
              </td>
              <td class="muted">{{ (page - 1) * PAGE_SIZE + idx + 1 }}</td>
              <td><b>{{ schoolLabel(e.school) }}</b></td>
              <td v-if="showClass">{{ e.class_name || '—' }}</td>
              <td>{{ e.name || '—' }}</td>
              <td v-if="showExamNo" class="mono">{{ e.exam_no || '—' }}</td>
              <td v-if="showRoom">{{ e.room_id || '—' }}</td>
              <td class="nowrap">
                <div class="actions">
                  <n-button size="small" @click="openEdit(e)">编辑</n-button>
                  <n-button size="small" type="error" secondary @click="removeEntry(e)">删除</n-button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="!loading && filteredEntries.length > 0" class="pagination">
        <span>共 {{ filteredEntries.length }} 人，第 {{ page }} / {{ pages }} 页</span>
        <n-button size="small" :disabled="page <= 1" @click="page--">上一页</n-button>
        <n-button size="small" :disabled="page >= pages" @click="page++">下一页</n-button>
      </div>
    </div>

    <n-modal v-model:show="showEntry" preset="card" :title="(editingId ? '编辑' : '新增') + entryLabel" style="max-width: 480px; width: calc(100% - 32px)">
      <div class="form-row">
        <label>学校</label>
        <div class="ctl">
          <n-select
            v-model:value="entryForm.school"
            :options="entrySchoolOptions"
            :disabled="!isTeacher && !!editingId"
            :tag="isTeacher"
            filterable
            placeholder="选择或输入学校名称"
          />
        </div>
      </div>
      <div class="form-row" v-if="!isTeacher">
        <label>班级</label>
        <div class="ctl"><n-input v-model:value="entryForm.class_name" :maxlength="60" placeholder="如：计算机1班" /></div>
      </div>
      <div class="form-row">
        <label>姓名</label>
        <div class="ctl"><n-input v-model:value="entryForm.name" :maxlength="60" placeholder="请输入姓名" /></div>
      </div>
      <div class="form-row">
        <label>准考证号</label>
        <div class="ctl">
          <n-input v-model:value="entryForm.exam_no" :maxlength="40" :placeholder="isTeacher ? '留空按学校+姓名自动生成（TA+4 位数字）' : '请输入准考证号'" />
        </div>
      </div>
      <div class="form-row" v-if="!isTeacher">
        <label>机房</label>
        <div class="ctl"><n-input v-model:value="entryForm.room_id" :maxlength="60" placeholder="选填" /></div>
      </div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 10px">
          <n-button :disabled="entrySaving" @click="showEntry = false">取消</n-button>
          <n-button type="primary" :loading="entrySaving" :disabled="entrySaving" @click="saveEntry">{{ entrySaving ? '保存中…' : '保存' }}</n-button>
        </div>
      </template>
    </n-modal>

    <n-modal v-model:show="showFiles" preset="card" :title="label + '文件'" style="max-width: 960px; width: calc(100% - 32px)">
      <div v-if="list.length === 0" class="empty">暂无{{ label }}文件</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th style="width: 56px">序号</th><th>学校</th><th>名称</th><th>文件名</th><th class="nowrap">大小</th><th class="nowrap">更新时间</th><th>操作</th></tr>
          </thead>
          <tbody>
            <tr v-for="(r, idx) in list" :key="r.id">
              <td class="muted">{{ idx + 1 }}</td>
              <td><b>{{ schoolLabel(r.school) }}</b></td>
              <td class="wrap-cell">{{ r.title }}</td>
              <td class="break">{{ r.filename }}</td>
              <td class="nowrap">{{ fmtSize(r.size) }}</td>
              <td class="nowrap">{{ fmtDateTime(r.updated_at) }}</td>
              <td class="nowrap">
                <div class="actions">
                  <n-button size="small" tag="a" :href="`/api/admin/rosters/${encodeURIComponent(r.id)}/download`">下载</n-button>
                  <n-button size="small" type="error" secondary @click="remove(r)">删除</n-button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch, onMounted } from 'vue'
import { adminApi, fmtDateTime, fmtSize } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const props = defineProps<{ kind: 'student' | 'teacher' }>()
const fb = useFeedback()

const ALL = '__all__'
const PAGE_SIZE = 50

const schools = ref<any[]>([])
const list = ref<any[]>([])
const entries = ref<any[]>([])
const loading = ref(false)
const uploading = ref(false)
const uploadHint = ref('')
const error = ref('')
const uploadSchool = ref<string | null>(null)
const filterSchool = ref<string>(ALL)
const filterClass = ref<string>(ALL)
const filterQuery = ref('')
const page = ref(1)
const showFiles = ref(false)
const showEntry = ref(false)
const entrySaving = ref(false)
const batchDeleting = ref(false)
const selectedIds = ref<Set<number>>(new Set())
const editingId = ref<number | null>(null)
const entryForm = reactive({ school: '', class_name: '', name: '', exam_no: '', room_id: '' })
const fileInput = ref<HTMLInputElement | null>(null)

const isTeacher = computed(() => props.kind === 'teacher')
const label = computed(() => (isTeacher.value ? '教师名单' : '学生名单'))
const pullPath = computed(() => (isTeacher.value ? '学生名单 → 拉取教师名单' : '学生名单 → 从数据中心拉取'))
const note = computed(() => (isTeacher.value ? '教师任课老师也参加考试，导入后班级为「教师」' : '名单通常不含机房信息'))

const uploadSchoolOptions = computed(() => schools.value.map((s) => ({ label: s.name, value: s.name })))

const entryLabel = computed(() => (isTeacher.value ? '教师' : '学生'))
const entrySchoolOptions = computed(() => {
  const names = new Set<string>()
  for (const s of schools.value) names.add(s.name)
  for (const e of entries.value) if (e.school) names.add(e.school)
  if (entryForm.school) names.add(entryForm.school)
  return [...names].sort((a, b) => a.localeCompare(b, 'zh-CN')).map((name) => ({ label: name, value: name }))
})

const filterSchoolOptions = computed(() => {
  const names = new Set<string>()
  for (const s of schools.value) names.add(s.name)
  for (const e of entries.value) if (e.school) names.add(e.school)
  const sorted = [...names].sort((a, b) => a.localeCompare(b, 'zh-CN'))
  return [{ label: '全部学校', value: ALL }, ...sorted.map((name) => ({ label: name, value: name }))]
})

const showClass = computed(() => !isTeacher.value || entries.value.some((e) => e.class_name))
const showExamNo = computed(() => !isTeacher.value || entries.value.some((e) => e.exam_no))
const showRoom = computed(() => entries.value.some((e) => e.room_id))

const bySchool = computed(() => entries.value.filter((e) => filterSchool.value === ALL || e.school === filterSchool.value))

const filterClassOptions = computed(() => {
  const names = new Set<string>()
  for (const e of bySchool.value) if (e.class_name) names.add(e.class_name)
  const sorted = [...names].sort((a, b) => a.localeCompare(b, 'zh-CN', { numeric: true }))
  return [{ label: '全部班级', value: ALL }, ...sorted.map((name) => ({ label: name, value: name }))]
})

const filteredEntries = computed(() => {
  const q = filterQuery.value.trim().toLowerCase()
  return bySchool.value
    .filter((e) => filterClass.value === ALL || e.class_name === filterClass.value)
    .filter((e) => {
      if (!q) return true
      return [e.school, e.class_name, e.name, e.exam_no, e.room_id].some((v) => String(v || '').toLowerCase().includes(q))
    })
})

const classCount = computed(() => new Set(bySchool.value.map((e) => e.class_name).filter(Boolean)).size)
const pages = computed(() => Math.max(1, Math.ceil(filteredEntries.value.length / PAGE_SIZE)))
const pagedEntries = computed(() => filteredEntries.value.slice((page.value - 1) * PAGE_SIZE, page.value * PAGE_SIZE))

const pageSelectedCount = computed(() => pagedEntries.value.filter((e) => selectedIds.value.has(e.id)).length)
const pageAllChecked = computed(() => pagedEntries.value.length > 0 && pageSelectedCount.value === pagedEntries.value.length)
const pageSomeChecked = computed(() => pageSelectedCount.value > 0 && pageSelectedCount.value < pagedEntries.value.length)
const allFilteredSelected = computed(
  () => filteredEntries.value.length > 0 && filteredEntries.value.every((e) => selectedIds.value.has(e.id)),
)

function toggleOne(id: number, checked: boolean) {
  const next = new Set(selectedIds.value)
  if (checked) next.add(id)
  else next.delete(id)
  selectedIds.value = next
}

function togglePage(checked: boolean) {
  const next = new Set(selectedIds.value)
  for (const e of pagedEntries.value) {
    if (checked) next.add(e.id)
    else next.delete(e.id)
  }
  selectedIds.value = next
}

function selectAllFiltered() {
  selectedIds.value = new Set(filteredEntries.value.map((e) => e.id))
}

function clearSelection() {
  selectedIds.value = new Set()
}

watch([filterSchool, filterClass, filterQuery], () => {
  page.value = 1
  clearSelection()
})
watch(filterSchool, () => {
  filterClass.value = ALL
})
watch(pages, (p) => {
  if (page.value > p) page.value = p
})

async function load() {
  loading.value = true
  try {
    const [rosterList, schoolList, entryList] = await Promise.all([
      adminApi<any[]>('GET', '/api/admin/rosters?kind=' + props.kind),
      adminApi<any[]>('GET', '/api/admin/schools'),
      adminApi<any[]>('GET', '/api/admin/roster-entries?kind=' + props.kind),
    ])
    list.value = rosterList || []
    schools.value = schoolList || []
    entries.value = entryList || []
    // 移除已不存在的记录（例如被删除或名单文件被删后），避免误删残留选择
    const existing = new Set(entries.value.map((e) => e.id))
    const kept = [...selectedIds.value].filter((id) => existing.has(id))
    if (kept.length !== selectedIds.value.size) selectedIds.value = new Set(kept)
    if (!uploadSchool.value || !schools.value.some((s) => s.name === uploadSchool.value)) {
      uploadSchool.value = schools.value.length ? schools.value[0].name : null
    }
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

function schoolLabel(school: string) {
  if (school) return school
  return isTeacher.value ? '全部学校' : '未归属学校'
}

function openFiles() {
  showFiles.value = true
}

function openCreate() {
  editingId.value = null
  entryForm.school = !isTeacher.value ? (filterSchool.value !== ALL ? filterSchool.value : uploadSchool.value || '') : ''
  entryForm.class_name = ''
  entryForm.name = ''
  entryForm.exam_no = ''
  entryForm.room_id = ''
  showEntry.value = true
}

function openEdit(e: any) {
  editingId.value = e.id
  entryForm.school = e.school || ''
  entryForm.class_name = e.class_name || ''
  entryForm.name = e.name || ''
  entryForm.exam_no = e.exam_no || ''
  entryForm.room_id = e.room_id || ''
  showEntry.value = true
}

async function saveEntry() {
  if (entrySaving.value) return
  const school = (entryForm.school || '').trim()
  const name = (entryForm.name || '').trim()
  const examNo = (entryForm.exam_no || '').trim()
  if (!school) return fb.error('请填写学校名称')
  if (!name) return fb.error('请填写姓名')
  if (!isTeacher.value && !examNo) return fb.error('请填写准考证号')
  entrySaving.value = true
  try {
    const body = {
      kind: props.kind,
      school,
      class_name: (entryForm.class_name || '').trim(),
      name,
      exam_no: examNo,
      room_id: (entryForm.room_id || '').trim(),
    }
    if (editingId.value) {
      await adminApi('PUT', '/api/admin/roster-entries/' + editingId.value, body)
      fb.ok(`${entryLabel.value}已更新，名单文件已同步`)
    } else {
      await adminApi('POST', '/api/admin/roster-entries', body)
      fb.ok(`${entryLabel.value}已新增，名单文件已同步`)
    }
    showEntry.value = false
    await load()
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  } finally {
    entrySaving.value = false
  }
}

async function removeEntry(e: any) {
  if (!(await fb.confirm(`确定删除${entryLabel.value}「${e.name || e.exam_no}」吗？删除后会同步更新名单文件。`))) return
  try {
    await adminApi('DELETE', '/api/admin/roster-entries/' + e.id)
    fb.ok('已删除，名单文件已同步')
    await load()
  } catch (err: any) {
    fb.error(err.message || '删除失败')
  }
}

async function removeSelected() {
  const ids = [...selectedIds.value]
  if (ids.length === 0 || batchDeleting.value) return
  if (!(await fb.confirm(`确定删除选中的 ${ids.length} 名${entryLabel.value}吗？删除后会同步更新名单文件。`))) return
  batchDeleting.value = true
  try {
    const res = await adminApi<{ deleted?: number }>('POST', '/api/admin/roster-entries/batch-delete', { ids })
    fb.ok(`已删除 ${res?.deleted ?? ids.length} 条记录，名单文件已同步`)
    clearSelection()
    await load()
  } catch (err: any) {
    fb.error(err.message || '批量删除失败')
  } finally {
    batchDeleting.value = false
  }
}

function triggerUpload() {
  if (!isTeacher.value && (schools.value.length === 0 || !uploadSchool.value)) {
    fb.error('请先选择所属学校')
    return
  }
  if (fileInput.value) fileInput.value.value = ''
  fileInput.value?.click()
}

async function onFileChange(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files && input.files[0]
  if (!f) return
  uploading.value = true
  uploadHint.value = f.name
  try {
    const fd = new FormData()
    fd.append('file', f, f.name)
    fd.append('kind', props.kind)
    if (!isTeacher.value) {
      fd.append('school', uploadSchool.value || '')
    }
    await adminApi('POST', '/api/admin/rosters', fd)
    if (isTeacher.value) {
      fb.ok(`${label.value}已上传：${f.name}`)
    } else {
      fb.ok(`${label.value}已上传到「${uploadSchool.value}」：${f.name}`)
    }
    uploadHint.value = ''
    await load()
  } catch (e: any) {
    fb.error(e.message || '上传失败')
  } finally {
    uploading.value = false
  }
}

async function remove(r: any) {
  if (!(await fb.confirm('删除后教师机将无法从数据中心拉取该名单，确定删除？'))) return
  try {
    await adminApi('DELETE', '/api/admin/rosters/' + encodeURIComponent(r.id))
    fb.ok('已删除')
    await load()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

watch(
  () => props.kind,
  () => {
    uploadHint.value = ''
    filterSchool.value = ALL
    filterClass.value = ALL
    filterQuery.value = ''
    page.value = 1
    showFiles.value = false
    clearSelection()
    load()
  },
)
onMounted(load)
</script>
