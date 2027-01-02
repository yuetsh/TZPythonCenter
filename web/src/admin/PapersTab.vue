<template>
  <div>
    <PaperEditor v-if="editorOpen" :paper-id="editingId" @saved="onSaved" @cancel="editorOpen = false" />

    <template v-else>
      <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

      <div class="panel">
        <div class="panel-title-row">
          <h3>试卷库</h3>
          <div class="actions">
            <n-button size="small" @click="load">刷新</n-button>
            <n-button size="small" :loading="uploading" :disabled="uploading" @click="triggerUpload">
              {{ uploading ? '上传中…' : '上传试卷' }}
            </n-button>
            <n-button size="small" type="primary" @click="openCreate">新建试卷</n-button>
            <input ref="fileInput" type="file" accept=".json,.zip,application/json,application/zip" style="display: none" @change="onFileChange" />
          </div>
        </div>
        <div v-if="uploadHint" class="form-hint" style="margin-bottom: 12px">当前文件：{{ uploadHint }}</div>

        <div v-if="loading" class="empty">加载中…</div>
        <div v-else-if="papers.length === 0" class="empty">试卷库为空，点击右上角“新建试卷”或“上传试卷”添加</div>
        <div v-else class="table-wrap">
          <table>
            <thead>
              <tr>
                <th style="width: 56px">序号</th><th>标题</th><th class="nowrap">状态</th><th class="nowrap">允许拉取</th><th class="nowrap">答案发布</th><th>时长</th><th>题数</th><th>总分</th><th>文件名</th><th class="nowrap">大小</th><th class="nowrap">更新时间</th><th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(p, idx) in papers" :key="p.id">
                <td class="muted">{{ idx + 1 }}</td>
                <td class="wrap-cell">
                  <strong>{{ p.title }}</strong>
                  <div class="muted mono" style="font-size: 12px">{{ p.id }}</div>
                </td>
                <td class="nowrap">
                  <span class="badge" :class="p.status === 'published' ? 'ok' : 'warn'">{{ p.status === 'published' ? '已发布' : '草稿' }}</span>
                  <div v-if="p.pulled_at" class="form-hint">已被拉取</div>
                </td>
                <td class="nowrap">
                  <n-switch :value="!!p.public" :loading="!!publicPending[p.id]" :disabled="p.status !== 'published'" size="small" @update:value="(v: boolean) => togglePublic(p, v)" />
                </td>
                <td class="nowrap">
                  <n-switch :value="!!p.answers_released" :loading="!!releasePending[p.id]" :disabled="p.status !== 'published'" size="small" @update:value="(v: boolean) => toggleReleased(p, v)" />
                </td>
                <td class="nowrap">{{ p.duration_min || 60 }} 分钟</td>
                <td>{{ p.question_count ?? '-' }}</td>
                <td>{{ p.total_score ?? '-' }}</td>
                <td class="break">{{ p.filename }}</td>
                <td class="nowrap">{{ fmtSize(p.size) }}</td>
                <td class="nowrap">{{ fmtDateTime(p.updated_at) }}</td>
                <td class="nowrap">
                  <div class="actions">
                    <n-button size="small" @click="openPreview(p)">预览</n-button>
                    <n-button v-if="p.status === 'draft'" size="small" type="primary" @click="openEdit(p)">编辑</n-button>
                    <n-button v-if="p.status === 'draft'" size="small" type="success" :loading="!!publishPending[p.id]" @click="publish(p)">发布</n-button>
                    <n-button size="small" tag="a" :href="`/api/admin/papers/${encodeURIComponent(p.id)}/download`">下载</n-button>
                    <n-button v-if="p.status !== 'published' || !p.pulled_at" size="small" type="error" secondary @click="remove(p)">删除</n-button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <n-modal v-model:show="showPreview" preset="card" :title="'试卷预览' + (previewDoc ? ' · ' + previewDoc.title : '')" style="max-width: 940px; width: calc(100% - 32px)">
        <div v-if="previewLoading" class="empty">加载中…</div>
        <div v-else-if="previewDoc" class="preview-scroll">
          <PaperPreview :paper="previewDoc" />
        </div>
        <template #footer>
          <div style="display: flex; justify-content: flex-end; gap: 10px">
            <n-button v-if="previewDoc && previewDoc.status === 'draft'" type="primary" @click="editFromPreview">编辑此试卷</n-button>
            <n-button @click="showPreview = false">关闭</n-button>
          </div>
        </template>
      </n-modal>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { adminApi, fmtDateTime, fmtSize } from '../shared/api'
import { useFeedback } from '../shared/feedback'
import PaperEditor from './PaperEditor.vue'
import PaperPreview from './PaperPreview.vue'

const fb = useFeedback()

const papers = ref<any[]>([])
const publicPending = ref<Record<string, boolean>>({})
const releasePending = ref<Record<string, boolean>>({})
const publishPending = ref<Record<string, boolean>>({})
const loading = ref(false)
const uploading = ref(false)
const uploadHint = ref('')
const error = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

const editorOpen = ref(false)
const editingId = ref('')

const showPreview = ref(false)
const previewLoading = ref(false)
const previewDoc = ref<any>(null)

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
    const p = await adminApi<any>('POST', '/api/admin/papers', fd)
    fb.ok(`试卷已上传为草稿：「${p.title}」，共 ${p.question_count} 题，总分 ${p.total_score} 分`)
    uploadHint.value = ''
    await load()
  } catch (e: any) {
    fb.error(e.message || '上传失败')
  } finally {
    uploading.value = false
  }
}

function openCreate() {
  editingId.value = ''
  editorOpen.value = true
  window.scrollTo(0, 0)
}

function openEdit(p: any) {
  editingId.value = p.id
  editorOpen.value = true
  window.scrollTo(0, 0)
}

async function onSaved(doc: any) {
  editorOpen.value = false
  await load()
  fb.ok(`草稿已保存：「${doc.title}」，共 ${doc.question_count} 题，总分 ${doc.total_score} 分`)
}

async function openPreview(p: any) {
  previewDoc.value = null
  showPreview.value = true
  previewLoading.value = true
  try {
    previewDoc.value = await adminApi<any>('GET', `/api/admin/papers/${encodeURIComponent(p.id)}`)
  } catch (e: any) {
    showPreview.value = false
    fb.error(e.message || '加载试卷失败')
  } finally {
    previewLoading.value = false
  }
}

function editFromPreview() {
  if (!previewDoc.value) return
  const id = previewDoc.value.id
  showPreview.value = false
  editingId.value = id
  editorOpen.value = true
  window.scrollTo(0, 0)
}

async function publish(p: any) {
  if (publishPending.value[p.id]) return
  if (!(await fb.confirm('发布后试卷内容将被锁定，不能编辑；在教师机拉取前仍可删除。确定发布？', '确认发布？'))) return
  publishPending.value[p.id] = true
  try {
    await adminApi('POST', `/api/admin/papers/${encodeURIComponent(p.id)}/publish`, {})
    fb.ok(`已发布「${p.title}」，默认允许教师机拉取`)
    await load()
  } catch (e: any) {
    fb.error(e.message || '发布失败')
  } finally {
    publishPending.value[p.id] = false
  }
}

async function togglePublic(p: any, value: boolean) {
  if (publicPending.value[p.id]) return
  publicPending.value[p.id] = true
  const prev = p.public
  p.public = value
  try {
    await adminApi('PUT', `/api/admin/papers/${encodeURIComponent(p.id)}/public`, { public: value })
    fb.ok(value ? `已允许拉取「${p.title}」` : `已关闭拉取「${p.title}」`)
  } catch (e: any) {
    p.public = prev
    fb.error(e.message || '操作失败')
  } finally {
    publicPending.value[p.id] = false
  }
}

async function toggleReleased(p: any, value: boolean) {
  if (releasePending.value[p.id]) return
  if (value && !(await fb.confirm('发布后，各机房可获取本试卷的答案和隐藏用例。请确认所有相关场次均已收卷。', '确认发布答案？'))) return
  releasePending.value[p.id] = true
  const prev = p.answers_released
  p.answers_released = value
  try {
    await adminApi('PUT', `/api/admin/papers/${encodeURIComponent(p.id)}/answers-release`, { released: value })
    fb.ok(value ? `已发布「${p.title}」的标准答案` : `已撤回「${p.title}」的标准答案`)
  } catch (e: any) {
    p.answers_released = prev
    fb.error(e.message || '操作失败')
  } finally {
    releasePending.value[p.id] = false
  }
}

async function remove(p: any) {
  if (!(await fb.confirm(p.status === 'draft' ? '确定删除这份草稿试卷？' : '该试卷尚未被教师机拉取，确定删除？删除后不可恢复。'))) return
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

<style scoped>
.preview-scroll { max-height: 68vh; overflow-y: auto; padding-right: 4px; }
</style>
