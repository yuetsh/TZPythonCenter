<template>
  <div>
    <div class="panel">
      <h3>上报地址</h3>
      <div class="form-hint" style="margin-bottom: 12px">
        在教师机管理台「AI 与上报 → 上报配置」中填写此上报地址以及学校名称、机房名称即可上报，无需上报码。
      </div>
      <div class="row">
        <n-input :value="reportUrl" readonly style="flex: 1; min-width: min(260px, 100%)" />
        <n-button type="primary" @click="copy(reportUrl)">复制地址</n-button>
      </div>
    </div>

    <div class="panel">
      <h3>修改管理员密码</h3>
      <div class="form-row">
        <label>原密码</label>
        <div class="ctl" style="max-width: 320px">
          <n-input v-model:value="pw.old" type="password" show-password-on="click" autocomplete="current-password" />
        </div>
      </div>
      <div class="form-row">
        <label>新密码</label>
        <div class="ctl" style="max-width: 320px">
          <n-input v-model:value="pw.n1" type="password" show-password-on="click" autocomplete="new-password" placeholder="至少 6 位" />
        </div>
      </div>
      <div class="form-row">
        <label>确认新密码</label>
        <div class="ctl" style="max-width: 320px">
          <n-input v-model:value="pw.n2" type="password" show-password-on="click" autocomplete="new-password" />
        </div>
      </div>
      <n-alert v-if="pwMsg" :type="pwOk ? 'success' : 'error'" :bordered="false" :show-icon="false" style="margin-bottom: 12px">{{ pwMsg }}</n-alert>
      <n-button type="primary" :disabled="busy" @click="changePw">修改密码</n-button>
    </div>

    <div class="panel">
      <h3>数据库备份</h3>
      <div class="form-hint" style="margin-bottom: 12px">将数据库完整备份到服务器数据目录下，文件名形如 backup-日期-时间.db。</div>
      <div class="row">
        <n-button :disabled="busy" @click="backup">立即备份</n-button>
        <span v-if="backupResult" class="muted">已备份到：<span class="mono">{{ backupResult }}</span></span>
      </div>
    </div>

    <div class="panel" style="border-color: #fecaca">
      <h3 style="color: var(--err)">危险操作</h3>
      <div class="form-hint" style="margin-bottom: 12px">
        删除所有上报成绩、上报批次日志、学校与机房登记信息以及试卷库、学生与教师名单库中的文件。管理员账号和服务器上的备份文件不受影响；删除后无法恢复，建议先备份。
      </div>
      <n-button type="error" @click="openClearAll">删除所有数据</n-button>
    </div>

    <div class="panel">
      <h3>关于</h3>
      <div class="form-hint">
        {{ me?.app_name || '台州市中职Python技能测试数据中心' }} v{{ me?.version || '' }}
        <br />数据上报接口：<span class="mono">POST /api/report</span>（兼容 <span class="mono">/api/v1/report</span>）
        <br />请求头：<span class="mono">Authorization: Bearer &lt;token&gt;</span>，可选 <span class="mono">X-Signature: HMAC-SHA256(token, body)</span>
        <br />同一 (机房, 场次, 准考证号) 按 revision / updated_at 幂等 upsert；旧版无场次上报按 (机房, 考试, 准考证号) 兼容。上报数据按学校、机房归类。
      </div>
    </div>

    <n-modal v-model:show="showClear" preset="card" title="删除所有数据" style="max-width: 520px; width: calc(100% - 32px)">
      <n-alert type="error" :bordered="false" style="margin-bottom: 12px">
        将永久删除全部上报成绩、上报批次日志、学校与机房登记信息以及试卷库、学生与教师名单库中的文件，管理员账号不受影响。此操作不可恢复，建议先到「数据库备份」备份。
      </n-alert>
      <div class="form-hint" style="margin-bottom: 8px">请输入「删除所有数据」以确认：</div>
      <n-input v-model:value="clearConfirm" placeholder="删除所有数据" autocomplete="off" />
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 10px">
          <n-button :disabled="clearBusy" @click="showClear = false">取消</n-button>
          <n-button type="error" :loading="clearBusy" :disabled="clearBusy || clearConfirm.trim() !== '删除所有数据'" @click="doClearAll">
            {{ clearBusy ? '删除中…' : '确认删除所有数据' }}
          </n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { adminApi } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const props = defineProps<{ me: any }>()
const emit = defineEmits<{ (e: 'password-changed'): void }>()
const fb = useFeedback()

const reportUrl = computed(() => window.location.origin + '/api/report')

const pw = reactive({ old: '', n1: '', n2: '' })
const pwMsg = ref('')
const pwOk = ref(true)
const busy = ref(false)
const backupResult = ref('')

const showClear = ref(false)
const clearConfirm = ref('')
const clearBusy = ref(false)

async function copy(text: string) {
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      ta.remove()
    }
    fb.ok('已复制到剪贴板')
  } catch (e) {
    fb.warn('复制失败，请手动选择复制')
  }
}

async function changePw() {
  pwMsg.value = ''
  if (!pw.old || !pw.n1) {
    pwMsg.value = '请填写原密码和新密码'
    pwOk.value = false
    return
  }
  if (pw.n1.length < 6) {
    pwMsg.value = '新密码至少 6 位'
    pwOk.value = false
    return
  }
  if (pw.n1 !== pw.n2) {
    pwMsg.value = '两次输入的新密码不一致'
    pwOk.value = false
    return
  }
  busy.value = true
  try {
    await adminApi('POST', '/api/admin/password', { old_password: pw.old, new_password: pw.n1 })
    pw.old = pw.n1 = pw.n2 = ''
    pwMsg.value = '密码已修改'
    pwOk.value = true
    emit('password-changed')
  } catch (e: any) {
    pwMsg.value = e.message || '修改失败'
    pwOk.value = false
  } finally {
    busy.value = false
  }
}

async function backup() {
  busy.value = true
  try {
    const r = await adminApi<any>('POST', '/api/admin/backup')
    backupResult.value = r.path
    fb.ok('备份成功')
  } catch (e: any) {
    fb.error(e.message || '备份失败')
  } finally {
    busy.value = false
  }
}

function openClearAll() {
  clearConfirm.value = ''
  showClear.value = true
}

async function doClearAll() {
  if (clearConfirm.value.trim() !== '删除所有数据') return
  clearBusy.value = true
  try {
    const r = await adminApi<any>('POST', '/api/admin/clear-data', { confirm: 'DELETE_ALL' })
    showClear.value = false
    clearConfirm.value = ''
    fb.dialog.success({
      title: '已删除所有数据',
      content: `成绩 ${r.submissions} 条、批次 ${r.batches} 条、学校 ${r.schools || 0} 所、机房 ${r.tokens} 个、试卷 ${r.papers || 0} 份、名单 ${r.rosters || 0} 份已清空。`,
      positiveText: '知道了',
    })
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  } finally {
    clearBusy.value = false
  }
}
</script>
