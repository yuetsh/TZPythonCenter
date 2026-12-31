<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>上传{{ label }}</h3>
      <div class="form-hint" style="margin-bottom: 12px">
        上传 <b>.csv</b> 或 <b>.json</b> {{ label }}文件（单个文件 ≤ 10 MB；{{ note }}）。上传后，教师机可在管理台「{{ pullPath }}」中直接拉取并导入本机名单。
      </div>
      <div class="row">
        <n-button type="primary" :loading="uploading" :disabled="uploading" @click="triggerUpload">
          {{ uploading ? '上传中…' : '上传名单' }}
        </n-button>
        <span class="muted">{{ uploadHint }}</span>
        <input ref="fileInput" type="file" accept=".csv,.json,text/csv,application/json" style="display: none" @change="onFileChange" />
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <h3>名单列表</h3>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="list.length === 0" class="empty">{{ label }}库为空，点击上方“上传名单”添加</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th>名称</th><th>文件名</th><th class="nowrap">大小</th><th class="nowrap">更新时间</th><th>操作</th></tr>
          </thead>
          <tbody>
            <tr v-for="r in list" :key="r.id">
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

const list = ref<any[]>([])
const loading = ref(false)
const uploading = ref(false)
const uploadHint = ref('')
const error = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

const isTeacher = computed(() => props.kind === 'teacher')
const label = computed(() => (isTeacher.value ? '教师名单' : '学生名单'))
const pullPath = computed(() => (isTeacher.value ? '学生名单 → 拉取教师名单' : '学生名单 → 从数据中心拉取'))
const note = computed(() => (isTeacher.value ? '教师任课老师也参加考试，导入后班级为「教师」' : '名单通常不含机房信息'))

async function load() {
  loading.value = true
  try {
    list.value = (await adminApi<any[]>('GET', '/api/admin/rosters?kind=' + props.kind)) || []
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

function triggerUpload() {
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
    await adminApi('POST', '/api/admin/rosters', fd)
    fb.ok(label.value + '已上传：' + f.name)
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
    load()
  },
)
onMounted(load)
</script>
