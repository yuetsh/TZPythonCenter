<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>上传试卷</h3>
      <div class="form-hint" style="margin-bottom: 12px">
        上传 <b>.json</b> 或 <b>.zip</b> 试卷文件（zip 内含 1 个 JSON 与图片，单个文件 ≤ 60 MB）。上传后，教师机可在管理台「试卷与考试 → 从数据中心拉取」中直接拉取并导入本机试卷列表。
      </div>
      <div class="row">
        <n-button type="primary" :loading="uploading" :disabled="uploading" @click="triggerUpload">
          {{ uploading ? '上传中…' : '上传试卷' }}
        </n-button>
        <span class="muted">{{ uploadHint }}</span>
        <input ref="fileInput" type="file" accept=".json,.zip,application/json,application/zip" style="display: none" @change="onFileChange" />
      </div>
    </div>

    <div class="panel">
      <div class="panel-title-row">
        <h3>试卷列表</h3>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="papers.length === 0" class="empty">试卷库为空，点击上方“上传试卷”添加</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th>标题</th><th>文件名</th><th class="nowrap">大小</th><th class="nowrap">更新时间</th><th>操作</th></tr>
          </thead>
          <tbody>
            <tr v-for="p in papers" :key="p.id">
              <td>
                <strong>{{ p.title }}</strong>
                <div class="muted mono" style="font-size: 12px">{{ p.id }}</div>
              </td>
              <td class="break">{{ p.filename }}</td>
              <td class="nowrap">{{ fmtSize(p.size) }}</td>
              <td class="nowrap">{{ fmtDateTime(p.updated_at) }}</td>
              <td class="nowrap">
                <div class="actions">
                  <n-button size="small" tag="a" :href="`/api/admin/papers/${encodeURIComponent(p.id)}/download`">下载</n-button>
                  <n-button size="small" type="error" secondary @click="remove(p)">删除</n-button>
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
import { ref, onMounted } from 'vue'
import { adminApi, fmtDateTime, fmtSize } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const papers = ref<any[]>([])
const loading = ref(false)
const uploading = ref(false)
const uploadHint = ref('')
const error = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

async function load() {
  loading.value = true
  try {
    papers.value = (await adminApi<any[]>('GET', '/api/admin/papers')) || []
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
    await adminApi('POST', '/api/admin/papers', fd)
    fb.ok('试卷已上传：' + f.name)
    uploadHint.value = ''
    await load()
  } catch (e: any) {
    fb.error(e.message || '上传失败')
  } finally {
    uploading.value = false
  }
}

async function remove(p: any) {
  if (!(await fb.confirm('删除后教师机将无法从数据中心拉取该试卷，确定删除？'))) return
  try {
    await adminApi('DELETE', '/api/admin/papers/' + encodeURIComponent(p.id))
    fb.ok('已删除')
    await load()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

onMounted(load)
</script>
