<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>上传{{ label }}</h3>
      <div class="form-hint" style="margin-bottom: 12px">
        上传 <b>.csv</b> 或 <b>.json</b> {{ label }}文件（单个文件 ≤ 10 MB；{{ note }}）。名单按学校维护，上传后该校教师机可在管理台「{{ pullPath }}」中拉取并导入本机名单。
        <template v-if="isTeacher">
          教师名单通常是一张覆盖全部学校的表，可勾选“上传到全部学校”，由系统为每所学校各存一份，教师机导入时按「学校」列只保留本校教师。
        </template>
      </div>
      <div class="row" style="gap: 12px; flex-wrap: wrap; align-items: center">
        <n-select
          v-model:value="uploadSchool"
          :options="uploadSchoolOptions"
          :disabled="allSchools || schools.length === 0"
          placeholder="选择所属学校"
          style="width: 280px; max-width: 100%"
        />
        <n-checkbox v-if="isTeacher" v-model:checked="allSchools" :disabled="schools.length === 0">
          上传到全部学校（{{ schools.length }} 所）
        </n-checkbox>
        <n-button type="primary" :loading="uploading" :disabled="uploading || schools.length === 0 || (!allSchools && !uploadSchool)" @click="triggerUpload">
          {{ uploading ? '上传中…' : '上传名单' }}
        </n-button>
        <span class="muted">{{ uploadHint }}</span>
        <input ref="fileInput" type="file" accept=".csv,.json,text/csv,application/json" style="display: none" @change="onFileChange" />
      </div>
      <div v-if="schools.length === 0" class="form-hint" style="margin-top: 10px">
        尚未添加学校，请先到「学校与机房」添加学校后再上传名单。
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <h3>名单列表</h3>
        <div class="row" style="gap: 8px; align-items: center">
          <n-select v-model:value="filterSchool" :options="filterSchoolOptions" style="width: 260px" />
          <n-button size="small" @click="load">刷新</n-button>
        </div>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="list.length === 0" class="empty">{{ label }}库为空，点击上方“上传名单”添加</div>
      <div v-else-if="filteredList.length === 0" class="empty">该校暂无{{ label }}</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th>学校</th><th>名称</th><th>文件名</th><th class="nowrap">大小</th><th class="nowrap">更新时间</th><th>操作</th></tr>
          </thead>
          <tbody>
            <tr v-for="r in filteredList" :key="r.id">
              <td><b>{{ r.school || '未归属学校' }}</b></td>
              <td>
                <strong>{{ r.title }}</strong>
                <div class="muted mono" style="font-size: 12px">{{ r.id }}</div>
              </td>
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
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, onMounted } from 'vue'
import { adminApi, fmtDateTime, fmtSize } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const props = defineProps<{ kind: 'student' | 'teacher' }>()
const fb = useFeedback()

const ALL = '__all__'
const UNASSIGNED = '__unassigned__'

const schools = ref<any[]>([])
const list = ref<any[]>([])
const loading = ref(false)
const uploading = ref(false)
const uploadHint = ref('')
const error = ref('')
const uploadSchool = ref<string | null>(null)
const allSchools = ref(false)
const filterSchool = ref<string>(ALL)
const fileInput = ref<HTMLInputElement | null>(null)

const isTeacher = computed(() => props.kind === 'teacher')
const label = computed(() => (isTeacher.value ? '教师名单' : '学生名单'))
const pullPath = computed(() => (isTeacher.value ? '学生名单 → 拉取教师名单' : '学生名单 → 从数据中心拉取'))
const note = computed(() => (isTeacher.value ? '教师任课老师也参加考试，导入后班级为「教师」' : '名单通常不含机房信息'))

const uploadSchoolOptions = computed(() => schools.value.map((s) => ({ label: s.name, value: s.name })))

const filterSchoolOptions = computed(() => [
  { label: '全部学校', value: ALL },
  ...schools.value.map((s) => ({ label: s.name, value: s.name })),
  { label: '未归属学校', value: UNASSIGNED },
])

const filteredList = computed(() => {
  const f = filterSchool.value
  const rows = list.value.filter((r) => {
    if (f === ALL) return true
    if (f === UNASSIGNED) return !r.school
    return r.school === f
  })
  return [...rows].sort((a, b) => {
    const sa = a.school || ''
    const sb = b.school || ''
    if (sa !== sb) {
      if (!sa) return 1
      if (!sb) return -1
      return sa.localeCompare(sb, 'zh-CN')
    }
    return String(b.updated_at || '').localeCompare(String(a.updated_at || ''))
  })
})

async function load() {
  loading.value = true
  try {
    const [rosterList, schoolList] = await Promise.all([
      adminApi<any[]>('GET', '/api/admin/rosters?kind=' + props.kind),
      adminApi<any[]>('GET', '/api/admin/schools'),
    ])
    list.value = rosterList || []
    schools.value = schoolList || []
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

function triggerUpload() {
  if (schools.value.length === 0) return
  if (!allSchools.value && !uploadSchool.value) {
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
    if (allSchools.value) {
      fd.append('all_schools', '1')
    } else {
      fd.append('school', uploadSchool.value || '')
    }
    await adminApi('POST', '/api/admin/rosters', fd)
    if (allSchools.value) {
      fb.ok(`${label.value}已上传到全部 ${schools.value.length} 所学校：${f.name}`)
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
    allSchools.value = false
    filterSchool.value = ALL
    load()
  },
)
onMounted(load)
</script>
